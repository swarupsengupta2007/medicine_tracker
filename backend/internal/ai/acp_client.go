package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/swarup/medicine_tracker/backend/internal/media"
)

const maxStderrTailBytes = 32 * 1024

type rpcErrorShape struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcErrorShape) Error() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("RPC error %d: %s", e.Code, e.Message)
}

type rpcEnvelope struct {
	JSONRPC string          `json:"jsonrpc,omitempty"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcErrorShape  `json:"error,omitempty"`
}

type rpcResultMsg struct {
	result json.RawMessage
	err    error
}

type rpcPeer struct {
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	writeMu  sync.Mutex
	nextID   atomic.Int64
	pendMu   sync.Mutex
	pending  map[string]chan rpcResultMsg
	onNotif  func(method string, params json.RawMessage)
	onReq    func(method string, params json.RawMessage) (any, *rpcErrorShape)
	doneCh   chan struct{}
	closeErr error
	stderr   stderrTailBuffer
}

type stderrTailBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *stderrTailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Write(p)
	if b.buf.Len() > maxStderrTailBytes {
		excess := b.buf.Len() - maxStderrTailBytes
		b.buf.Next(excess)
	}
	return len(p), nil
}

func (b *stderrTailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(b.buf.String())
}

func startRPCPeer(
	ctx context.Context,
	command string,
	args []string,
	cwd string,
	extraEnv map[string]string,
	onNotif func(method string, params json.RawMessage),
	onReq func(method string, params json.RawMessage) (any, *rpcErrorShape),
) (*rpcPeer, error) {
	resolved := resolveExecutable(command)
	if resolved == "" {
		return nil, fmt.Errorf("CLI executable %q not found on server PATH", command)
	}

	cmd := exec.Command(resolved, args...)
	cmd.Dir = cwd
	configureSubprocessGroup(cmd)
	if len(extraEnv) > 0 {
		cmd.Env = mergeEnvVars(os.Environ(), extraEnv)
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("stdout pipe: %w", err)
	}

	peer := &rpcPeer{
		cmd:     cmd,
		stdin:   stdin,
		pending: make(map[string]chan rpcResultMsg),
		onNotif: onNotif,
		onReq:   onReq,
		doneCh:  make(chan struct{}),
	}
	cmd.Stderr = &peer.stderr

	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("spawn %s: %w", command, err)
	}

	go func() {
		select {
		case <-ctx.Done():
			killSubprocessGroup(cmd)
		case <-peer.doneCh:
		}
	}()

	go peer.readLoop(stdout)
	return peer, nil
}

func (p *rpcPeer) readLoop(stdout io.ReadCloser) {
	defer func() {
		_ = stdout.Close()
		waitErr := p.cmd.Wait()
		p.pendMu.Lock()
		for k, ch := range p.pending {
			msg := waitErr
			if msg == nil {
				msg = errors.New("agent process closed before answering request")
			}
			ch <- rpcResultMsg{err: p.decorateErr(msg)}
			delete(p.pending, k)
		}
		p.pendMu.Unlock()
		p.closeErr = waitErr
		close(p.doneCh)
	}()

	reader := bufio.NewReaderSize(stdout, 64*1024)
	for {
		line, err := reader.ReadString('\n')
		trimmed := strings.TrimSpace(line)
		if trimmed != "" && strings.HasPrefix(trimmed, "{") {
			p.handleLine([]byte(trimmed))
		}
		if err != nil {
			return
		}
	}
}

func (p *rpcPeer) handleLine(raw []byte) {
	var msg rpcEnvelope
	if err := json.Unmarshal(raw, &msg); err != nil {
		return
	}

	hasID := len(bytes.TrimSpace(msg.ID)) > 0 && string(bytes.TrimSpace(msg.ID)) != "null"
	// Incoming server request (has both id and method).
	if hasID && msg.Method != "" {
		var result any
		var rpcErr *rpcErrorShape
		if p.onReq != nil {
			result, rpcErr = p.onReq(msg.Method, msg.Params)
		} else {
			rpcErr = &rpcErrorShape{Code: -32601, Message: "Unsupported method"}
		}
		_ = p.sendResponse(msg.ID, result, rpcErr)
		return
	}

	// Response to one of our outgoing requests.
	if hasID {
		key := canonicalIDKey(msg.ID)
		p.pendMu.Lock()
		ch, ok := p.pending[key]
		if ok {
			delete(p.pending, key)
		}
		p.pendMu.Unlock()
		if ok {
			if msg.Error != nil {
				ch <- rpcResultMsg{err: msg.Error}
			} else {
				ch <- rpcResultMsg{result: msg.Result}
			}
		}
		return
	}

	// Notification (method without id).
	if msg.Method != "" && p.onNotif != nil {
		p.onNotif(msg.Method, msg.Params)
	}
}

func (p *rpcPeer) request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	id := p.nextID.Add(1)
	idKey := fmt.Sprintf("%d", id)
	ch := make(chan rpcResultMsg, 1)

	p.pendMu.Lock()
	select {
	case <-p.doneCh:
		p.pendMu.Unlock()
		return nil, p.decorateErr(errors.New("agent process has already exited"))
	default:
		p.pending[idKey] = ch
		p.pendMu.Unlock()
	}

	req := map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
	}
	if params != nil {
		req["params"] = params
	}
	if err := p.writeJSONLine(req); err != nil {
		p.pendMu.Lock()
		delete(p.pending, idKey)
		p.pendMu.Unlock()
		return nil, err
	}

	select {
	case res := <-ch:
		return res.result, res.err
	case <-ctx.Done():
		p.pendMu.Lock()
		delete(p.pending, idKey)
		p.pendMu.Unlock()
		return nil, p.decorateErr(ctx.Err())
	}
}

func (p *rpcPeer) notify(method string, params any) error {
	msg := map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
	}
	if params != nil {
		msg["params"] = params
	}
	return p.writeJSONLine(msg)
}

func (p *rpcPeer) sendResponse(rawID json.RawMessage, result any, rpcErr *rpcErrorShape) error {
	resp := map[string]any{
		"jsonrpc": "2.0",
		"id":      json.RawMessage(rawID),
	}
	if rpcErr != nil {
		resp["error"] = rpcErr
	} else {
		if result == nil {
			result = map[string]any{}
		}
		resp["result"] = result
	}
	return p.writeJSONLine(resp)
}

func (p *rpcPeer) writeJSONLine(payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	_, err = p.stdin.Write(append(raw, '\n'))
	return err
}

func (p *rpcPeer) Close() {
	_ = p.stdin.Close()
	select {
	case <-p.doneCh:
	case <-time.After(300 * time.Millisecond):
		killSubprocessGroup(p.cmd)
		select {
		case <-p.doneCh:
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (p *rpcPeer) decorateErr(err error) error {
	if err == nil {
		return nil
	}
	tail := p.stderr.String()
	if tail == "" {
		return err
	}
	if len(tail) > 500 {
		tail = tail[len(tail)-500:]
	}
	return fmt.Errorf("%w (stderr: %s)", err, tail)
}

func canonicalIDKey(raw json.RawMessage) string {
	var num int64
	if err := json.Unmarshal(raw, &num); err == nil {
		return fmt.Sprintf("%d", num)
	}
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		return str
	}
	return strings.TrimSpace(string(raw))
}

// acpInitResponse captures standard ACP initialize capabilities and agent metadata.
type acpInitResponse struct {
	ProtocolVersion   int `json:"protocolVersion"`
	AgentCapabilities struct {
		PromptCapabilities struct {
			Image bool `json:"image"`
		} `json:"promptCapabilities"`
	} `json:"agentCapabilities"`
	AgentInfo struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"agentInfo"`
}

func makeIsolatedRealTempDir(prefix string) (string, func(), error) {
	rawDir, err := os.MkdirTemp("", prefix)
	if err != nil {
		return "", nil, err
	}
	// Resolve symlinks (e.g. Arch Linux /tmp or macOS /var) so Codex/ACP path checks match cleanly.
	realDir, err := filepath.EvalSymlinks(rawDir)
	if err != nil {
		realDir = rawDir
	}
	cleanup := func() { _ = os.RemoveAll(rawDir) }
	return realDir, cleanup, nil
}

func materializeTempImages(dir string, images []media.MediaItem) ([]string, error) {
	paths := make([]string, 0, len(images))
	for i, img := range images {
		ext := ".jpg"
		if img.MIMEType == "image/png" {
			ext = ".png"
		}
		p := filepath.Join(dir, fmt.Sprintf("pack_%d%s", i+1, ext))
		if err := os.WriteFile(p, img.Data, 0o600); err != nil {
			return nil, err
		}
		paths = append(paths, p)
	}
	return paths, nil
}

// probeACPInitialize verifies an ACP binary starts cleanly and answers `initialize`.
func probeACPInitialize(ctx context.Context, cfg ACPProviderConfig) (acpInitResponse, error) {
	cwd, cleanup, err := makeIsolatedRealTempDir("medtracker-acp-probe-")
	if err != nil {
		return acpInitResponse{}, err
	}
	defer cleanup()

	var initResp acpInitResponse
	peer, err := startRPCPeer(ctx, cfg.Command, cfg.Args, cwd, acpEnvMap(cfg), nil, rejectAllACPRequests)
	if err != nil {
		return initResp, err
	}
	defer peer.Close()

	raw, err := peer.request(ctx, "initialize", acpInitializeParams())
	if err != nil {
		return initResp, err
	}
	if err := json.Unmarshal(raw, &initResp); err != nil {
		return initResp, fmt.Errorf("decode ACP initialize response: %w", err)
	}
	return initResp, nil
}

// runACPBinding executes a prompt with optional rasterized images via standard ACP JSON-RPC over stdio.
func runACPBinding(
	ctx context.Context,
	cfg ACPProviderConfig,
	images []media.MediaItem,
	prompt string,
) (string, error) {
	cwd, cleanup, err := makeIsolatedRealTempDir("medtracker-acp-")
	if err != nil {
		return "", err
	}
	defer cleanup()

	var imagePaths []string
	if len(images) > 0 {
		imagePaths, err = materializeTempImages(cwd, images)
		if err != nil {
			return "", err
		}
	}

	var mu sync.Mutex
	var chunkBuf strings.Builder
	var activeSessionID string

	onNotif := func(method string, params json.RawMessage) {
		if method != "session/update" {
			return
		}
		var env struct {
			SessionID string          `json:"sessionId"`
			Update    json.RawMessage `json:"update"`
		}
		if err := json.Unmarshal(params, &env); err != nil || len(env.Update) == 0 {
			return
		}
		mu.Lock()
		sid := activeSessionID
		mu.Unlock()
		if sid != "" && env.SessionID != "" && env.SessionID != sid {
			return
		}
		if txt := extractACPChunkText(env.Update); txt != "" {
			mu.Lock()
			chunkBuf.WriteString(txt)
			mu.Unlock()
		}
	}

	peer, err := startRPCPeer(ctx, cfg.Command, cfg.Args, cwd, acpEnvMap(cfg), onNotif, rejectAllACPRequests)
	if err != nil {
		return "", err
	}
	defer peer.Close()

	// 1. initialize
	rawInit, err := peer.request(ctx, "initialize", acpInitializeParams())
	if err != nil {
		return "", fmt.Errorf("ACP initialize failed: %w", err)
	}
	var initResp acpInitResponse
	_ = json.Unmarshal(rawInit, &initResp)

	if len(images) > 0 && !initResp.AgentCapabilities.PromptCapabilities.Image && !cfg.ForceImageBlocks {
		return "", fmt.Errorf(
			"ACP agent %q reported promptCapabilities.image=false; enable 'Force ACP Image Blocks' in Settings if this CLI accepts image blocks anyway (e.g. Grok Build)",
			cfg.Command,
		)
	}

	// 2. session/new
	rawNew, err := peer.request(ctx, "session/new", map[string]any{
		"cwd":        cwd,
		"mcpServers": []any{},
	})
	if err != nil {
		return "", fmt.Errorf("ACP session/new failed: %w", err)
	}
	var newResp struct {
		SessionID     string `json:"sessionId"`
		ConfigOptions []struct {
			ID string `json:"id"`
		} `json:"configOptions"`
		Modes *struct {
			AvailableModes []struct {
				ID string `json:"id"`
			} `json:"availableModes"`
		} `json:"modes"`
	}
	if err := json.Unmarshal(rawNew, &newResp); err != nil || newResp.SessionID == "" {
		return "", fmt.Errorf("ACP session/new returned invalid sessionId: %s", string(rawNew))
	}
	mu.Lock()
	activeSessionID = newResp.SessionID
	mu.Unlock()

	// 3. Enforce read-only / ask mode when supported (never auto-approve writes).
	if newResp.Modes != nil {
		for _, m := range newResp.Modes.AvailableModes {
			if m.ID == "default" || m.ID == "ask" {
				_, _ = peer.request(ctx, "session/set_mode", map[string]any{
					"sessionId": newResp.SessionID,
					"modeId":    m.ID,
				})
				break
			}
		}
	}

	// 4. Optional model override via session/set_config_option or session/set_model.
	if strings.TrimSpace(cfg.Model) != "" {
		hasModelConfig := false
		for _, opt := range newResp.ConfigOptions {
			if opt.ID == "model" {
				hasModelConfig = true
				break
			}
		}
		if hasModelConfig {
			if _, mErr := peer.request(ctx, "session/set_config_option", map[string]any{
				"sessionId": newResp.SessionID,
				"configId":  "model",
				"value":     cfg.Model,
			}); mErr != nil {
				_, _ = peer.request(ctx, "session/set_model", map[string]any{
					"sessionId": newResp.SessionID,
					"modelId":   cfg.Model,
				})
			}
		} else {
			_, _ = peer.request(ctx, "session/set_model", map[string]any{
				"sessionId": newResp.SessionID,
				"modelId":   cfg.Model,
			})
		}
	}

	// 5. Build content blocks: inline base64 image blocks (plus file:// URI hint) followed by text prompt.
	blocks := make([]map[string]any, 0, len(images)+1)
	for i, img := range images {
		block := map[string]any{
			"type":     "image",
			"mimeType": img.MIMEType,
			"data":     base64.StdEncoding.EncodeToString(img.Data),
		}
		if i < len(imagePaths) {
			u := url.URL{Scheme: "file", Path: imagePaths[i]}
			block["uri"] = u.String()
		}
		blocks = append(blocks, block)
	}
	blocks = append(blocks, map[string]any{
		"type": "text",
		"text": "Use only the attached image(s) and instructions below. Do not use tools, read workspace files, write files, or run commands.\n\n" + prompt,
	})

	// 6. Send session/prompt.
	rawPromptResp, err := peer.request(ctx, "session/prompt", map[string]any{
		"sessionId": newResp.SessionID,
		"prompt":    blocks,
	})
	if err != nil {
		return "", fmt.Errorf("ACP session/prompt failed: %w", err)
	}

	// Give any trailing session/update notifications a tiny moment to flush cleanly.
	time.Sleep(40 * time.Millisecond)

	mu.Lock()
	accumulated := strings.TrimSpace(chunkBuf.String())
	mu.Unlock()
	if accumulated != "" {
		return accumulated, nil
	}

	// Some ACP wrappers include final message text in the session/prompt result directly.
	var promptRes struct {
		Text    string `json:"text"`
		Message string `json:"message"`
		Content string `json:"content"`
	}
	_ = json.Unmarshal(rawPromptResp, &promptRes)
	for _, fallback := range []string{promptRes.Text, promptRes.Message, promptRes.Content} {
		if strings.TrimSpace(fallback) != "" {
			return fallback, nil
		}
	}
	return "", errors.New("ACP agent completed prompt without returning message text")
}

func acpInitializeParams() map[string]any {
	return map[string]any{
		"protocolVersion": 1,
		"clientCapabilities": map[string]any{
			"fs": map[string]any{
				"readTextFile":  false,
				"writeTextFile": false,
			},
			"terminal": false,
		},
		"clientInfo": map[string]any{
			"name":    "medicine-tracker",
			"title":   "Medicine Tracker",
			"version": "1.0.0",
		},
	}
}

func mergeEnvVars(base []string, overrides map[string]string) []string {
	if len(overrides) == 0 {
		return base
	}
	out := make([]string, 0, len(base)+len(overrides))
	for _, entry := range base {
		k, _, ok := strings.Cut(entry, "=")
		if ok {
			if val, overridden := overrides[k]; overridden && strings.TrimSpace(val) != "" {
				continue
			}
		}
		out = append(out, entry)
	}
	for k, v := range overrides {
		if strings.TrimSpace(v) != "" {
			out = append(out, k+"="+v)
		}
	}
	return out
}

func acpEnvMap(cfg ACPProviderConfig) map[string]string {
	if cfg.ID == ACPCodex {
		return codexEnvMap(cfg)
	}
	return nil
}

// rejectAllACPRequests enforces sandboxed text/vision-only extraction, matching t3code's AntigravityTextGeneration.
func rejectAllACPRequests(method string, _ json.RawMessage) (any, *rpcErrorShape) {
	switch method {
	case "session/request_permission":
		return map[string]any{
			"outcome": map[string]any{"outcome": "cancelled"},
		}, nil
	case "elicitation/create":
		return map[string]any{"action": "decline"}, nil
	default:
		return nil, &rpcErrorShape{
			Code:    -32601,
			Message: "Tools and filesystem access are disabled during medicine extraction.",
		}
	}
}

func extractACPChunkText(rawUpdate json.RawMessage) string {
	var upd struct {
		SessionUpdate string          `json:"sessionUpdate"`
		Type          string          `json:"type"`
		Content       json.RawMessage `json:"content"`
		Text          string          `json:"text"`
	}
	if err := json.Unmarshal(rawUpdate, &upd); err != nil {
		return ""
	}
	kind := upd.SessionUpdate
	if kind == "" {
		kind = upd.Type
	}
	if kind != "agent_message_chunk" && kind != "agent_message" {
		return ""
	}
	if len(upd.Content) > 0 {
		var str string
		if err := json.Unmarshal(upd.Content, &str); err == nil {
			return str
		}
		var obj struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if err := json.Unmarshal(upd.Content, &obj); err == nil && (obj.Type == "" || obj.Type == "text") {
			return obj.Text
		}
	}
	return upd.Text
}
