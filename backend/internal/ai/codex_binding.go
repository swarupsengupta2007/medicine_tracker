package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/swarup/medicine_tracker/backend/internal/media"
)

// probeCodexAppServer verifies `codex app-server` answers JSON-RPC initialize + initialized cleanly.
func probeCodexAppServer(ctx context.Context, cfg ACPProviderConfig) (string, error) {
	cwd, cleanup, err := makeIsolatedRealTempDir("medtracker-codex-probe-")
	if err != nil {
		return "", err
	}
	defer cleanup()

	args := codexAppServerArgs(cfg.Args)
	peer, err := startRPCPeer(ctx, cfg.Command, args, cwd, acpEnvMap(cfg), nil, rejectAllCodexRequests)
	if err != nil {
		return "", err
	}
	defer peer.Close()

	rawInit, err := peer.request(ctx, "initialize", codexInitializeParams())
	if err != nil {
		return "", fmt.Errorf("codex initialize failed: %w", err)
	}
	var initResp struct {
		UserAgent string `json:"userAgent"`
	}
	_ = json.Unmarshal(rawInit, &initResp)
	_ = peer.notify("initialized", nil)
	if initResp.UserAgent == "" {
		return "codex app-server ready", nil
	}
	return initResp.UserAgent, nil
}

// runCodexAppServerBinding drives `codex app-server` over stdio JSON-RPC (inspired by t3code's CodexAdapter).
func runCodexAppServerBinding(
	ctx context.Context,
	cfg ACPProviderConfig,
	effort string,
	images []media.MediaItem,
	prompt string,
) (string, error) {
	cwd, cleanup, err := makeIsolatedRealTempDir("medtracker-codex-app-")
	if err != nil {
		return "", err
	}
	defer cleanup()

	imagePaths, err := materializeTempImages(cwd, images)
	if err != nil {
		return "", err
	}

	var mu sync.Mutex
	var deltaBuf strings.Builder
	var finalMsg string
	var targetThreadID string
	turnDoneCh := make(chan error, 1)
	var doneOnce sync.Once
	signalDone := func(e error) {
		doneOnce.Do(func() { turnDoneCh <- e })
	}

	onNotif := func(method string, params json.RawMessage) {
		switch method {
		case "item/agentMessage/delta":
			var d struct {
				ThreadID string `json:"threadId"`
				Delta    string `json:"delta"`
			}
			if err := json.Unmarshal(params, &d); err == nil {
				mu.Lock()
				match := targetThreadID == "" || d.ThreadID == targetThreadID
				if match {
					deltaBuf.WriteString(d.Delta)
				}
				mu.Unlock()
			}
		case "item/completed":
			var ic struct {
				ThreadID string `json:"threadId"`
				Item     struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"item"`
			}
			if err := json.Unmarshal(params, &ic); err == nil && ic.Item.Type == "agentMessage" && ic.Item.Text != "" {
				mu.Lock()
				if targetThreadID == "" || ic.ThreadID == targetThreadID {
					finalMsg = ic.Item.Text
				}
				mu.Unlock()
			}
		case "turn/completed":
			var tc struct {
				ThreadID string `json:"threadId"`
				Turn     struct {
					Status string `json:"status"`
					Error  *struct {
						Message string `json:"message"`
					} `json:"error"`
					Items []struct {
						Type string `json:"type"`
						Text string `json:"text"`
					} `json:"items"`
				} `json:"turn"`
			}
			if err := json.Unmarshal(params, &tc); err == nil {
				mu.Lock()
				match := targetThreadID == "" || tc.ThreadID == targetThreadID
				if match {
					for _, item := range tc.Turn.Items {
						if item.Type == "agentMessage" && item.Text != "" {
							finalMsg = item.Text
						}
					}
				}
				mu.Unlock()
				if !match {
					return
				}
				if tc.Turn.Status == "failed" {
					msg := "Codex turn failed"
					if tc.Turn.Error != nil && tc.Turn.Error.Message != "" {
						msg = tc.Turn.Error.Message
					}
					signalDone(errors.New(msg))
					return
				}
				signalDone(nil)
			}
		}
	}

	args := codexAppServerArgs(cfg.Args)
	peer, err := startRPCPeer(ctx, cfg.Command, args, cwd, acpEnvMap(cfg), onNotif, rejectAllCodexRequests)
	if err != nil {
		return "", err
	}
	defer peer.Close()

	// 1. initialize -> initialized handshake (required before thread/start)
	if _, err := peer.request(ctx, "initialize", codexInitializeParams()); err != nil {
		return "", fmt.Errorf("codex initialize failed: %w", err)
	}
	if err := peer.notify("initialized", nil); err != nil {
		return "", fmt.Errorf("codex initialized notification failed: %w", err)
	}

	// 2. thread/start (ephemeral read-only sandbox inside isolated empty dir)
	threadParams := map[string]any{
		"cwd":            cwd,
		"approvalPolicy": "never",
		"sandbox":        "read-only",
		"ephemeral":      true,
	}
	if strings.TrimSpace(cfg.Model) != "" {
		threadParams["model"] = strings.TrimSpace(cfg.Model)
	}
	rawThread, err := peer.request(ctx, "thread/start", threadParams)
	if err != nil {
		return "", fmt.Errorf("codex thread/start failed: %w", err)
	}
	var threadResp struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(rawThread, &threadResp); err != nil || threadResp.Thread.ID == "" {
		return "", fmt.Errorf("codex thread/start returned invalid thread.id: %s", string(rawThread))
	}
	mu.Lock()
	targetThreadID = threadResp.Thread.ID
	mu.Unlock()

	// 3. turn/start with `localImage` blocks + strict `outputSchema`
	userInput := make([]map[string]any, 0, len(imagePaths)+1)
	userInput = append(userInput, map[string]any{
		"type": "text",
		"text": "Use only the attached image(s)/instructions. Return strict JSON matching outputSchema without invoking commands or tools.\n\n" + prompt,
	})
	for _, imgPath := range imagePaths {
		userInput = append(userInput, map[string]any{
			"type":   "localImage",
			"path":   imgPath,
			"detail": "high",
		})
	}
	turnParams := map[string]any{
		"threadId":     threadResp.Thread.ID,
		"input":        userInput,
		"outputSchema": MedicineExtractionJSONSchema(),
	}
	if effort != "" && effort != "none" {
		turnParams["effort"] = effort
	} else {
		turnParams["effort"] = "low"
	}
	if _, err := peer.request(ctx, "turn/start", turnParams); err != nil {
		return "", fmt.Errorf("codex turn/start failed: %w", err)
	}

	select {
	case turnErr := <-turnDoneCh:
		if turnErr != nil {
			return "", turnErr
		}
	case <-peer.doneCh:
		return "", peer.decorateErr(errors.New("codex app-server exited before turn completed"))
	case <-ctx.Done():
		return "", peer.decorateErr(ctx.Err())
	}

	mu.Lock()
	out := strings.TrimSpace(finalMsg)
	if out == "" {
		out = strings.TrimSpace(deltaBuf.String())
	}
	mu.Unlock()
	if out == "" {
		return "", errors.New("codex app-server completed turn with empty message")
	}
	return out, nil
}

// runCodexExecBinding mirrors t3code's CodexTextGeneration fallback using `codex exec --image ... --output-schema`.
func runCodexExecBinding(
	ctx context.Context,
	cfg ACPProviderConfig,
	effort string,
	images []media.MediaItem,
	prompt string,
) (string, error) {
	resolved := resolveExecutable(cfg.Command)
	if resolved == "" {
		return "", fmt.Errorf("codex executable %q not found on server PATH", cfg.Command)
	}
	cwd, cleanup, err := makeIsolatedRealTempDir("medtracker-codex-exec-")
	if err != nil {
		return "", err
	}
	defer cleanup()

	imagePaths, err := materializeTempImages(cwd, images)
	if err != nil {
		return "", err
	}

	schemaPath := filepath.Join(cwd, "schema.json")
	schemaBytes, _ := json.Marshal(MedicineExtractionJSONSchema())
	if err := os.WriteFile(schemaPath, schemaBytes, 0o600); err != nil {
		return "", err
	}
	outputPath := filepath.Join(cwd, "output.json")

	args := []string{
		"exec",
		"--ephemeral",
		"--skip-git-repo-check",
		"-s", "read-only",
		"--config", "features.connectors=false",
		"--config", "features.plugins=false",
		"--output-schema", schemaPath,
		"--output-last-message", outputPath,
	}
	if strings.TrimSpace(cfg.Model) != "" {
		args = append(args, "--model", strings.TrimSpace(cfg.Model))
	}
	eff := effort
	if eff == "" || eff == "none" {
		eff = "low"
	}
	args = append(args, "--config", fmt.Sprintf("model_reasoning_effort=%q", eff))
	for _, imgPath := range imagePaths {
		args = append(args, "--image", imgPath)
	}
	args = append(args, "-")

	cmd := exec.CommandContext(ctx, resolved, args...)
	cmd.Dir = cwd
	configureSubprocessGroup(cmd)
	if env := acpEnvMap(cfg); len(env) > 0 {
		cmd.Env = append(os.Environ(), "CODEX_HOME="+env["CODEX_HOME"])
	}
	cmd.Stdin = strings.NewReader(prompt)
	var stderr stderrTailBuffer
	cmd.Stderr = &stderr

	if out, err := cmd.Output(); err != nil {
		tail := stderr.String()
		if tail == "" {
			tail = strings.TrimSpace(string(out))
		}
		return "", fmt.Errorf("codex exec failed: %w (%s)", err, tail)
	}

	rawOut, err := os.ReadFile(outputPath)
	if err != nil {
		return "", fmt.Errorf("read codex exec output: %w", err)
	}
	return string(rawOut), nil
}

// runClaudeStreamJSONBinding mirrors t3code's ClaudeTextGeneration using `claude -p --input-format stream-json`.
func runClaudeStreamJSONBinding(
	ctx context.Context,
	cfg ACPProviderConfig,
	bundle *media.NormalizedBundle,
	prompt string,
) (string, error) {
	resolved := resolveExecutable(cfg.Command)
	if resolved == "" {
		return "", fmt.Errorf("claude executable %q not found on server PATH", cfg.Command)
	}
	cwd, cleanup, err := makeIsolatedRealTempDir("medtracker-claude-")
	if err != nil {
		return "", err
	}
	defer cleanup()

	blocks := make([]any, 0, 5)
	if bundle != nil {
		if len(bundle.NativePDFs) > 0 && len(bundle.Images) == 0 {
			for _, pdf := range bundle.NativePDFs {
				blocks = append(blocks, map[string]any{
					"type": "document",
					"source": map[string]any{
						"type":       "base64",
						"media_type": "application/pdf",
						"data":       base64.StdEncoding.EncodeToString(pdf.Data),
					},
				})
			}
		} else {
			imgs, err := media.RasterizePDFsIfNeeded(ctx, bundle)
			if err != nil {
				return "", err
			}
			for _, img := range imgs {
				blocks = append(blocks, map[string]any{
					"type": "image",
					"source": map[string]any{
						"type":       "base64",
						"media_type": img.MIMEType,
						"data":       base64.StdEncoding.EncodeToString(img.Data),
					},
				})
			}
		}
	}
	blocks = append(blocks, map[string]any{"type": "text", "text": prompt})

	schemaBytes, _ := json.Marshal(MedicineExtractionJSONSchema())

	runOnce := func(withNoPersist bool) (string, string, error) {
		args := []string{
			"-p",
			"--input-format", "stream-json",
			"--output-format", "stream-json",
			"--verbose",
			"--json-schema", string(schemaBytes),
			"--tools", "",
			"--disable-slash-commands",
			"--strict-mcp-config",
			"--permission-mode", "dontAsk",
		}
		if withNoPersist {
			args = append(args, "--no-session-persistence")
		}
		if strings.TrimSpace(cfg.Model) != "" {
			args = append(args, "--model", strings.TrimSpace(cfg.Model))
		}
		args = append(args, cfg.Args...)

		stdinLine, _ := json.Marshal(map[string]any{
			"type": "user",
			"message": map[string]any{
				"role":    "user",
				"content": blocks,
			},
		})

		cmd := exec.CommandContext(ctx, resolved, args...)
		cmd.Dir = cwd
		configureSubprocessGroup(cmd)
		cmd.Stdin = bytes.NewReader(append(stdinLine, '\n'))
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		runErr := cmd.Run()
		return stdout.String(), stderr.String(), runErr
	}

	stdout, stderr, runErr := runOnce(true)
	if runErr != nil && strings.Contains(stderr, "--no-session-persistence") {
		stdout, stderr, runErr = runOnce(false)
	}
	if runErr != nil {
		return "", fmt.Errorf("claude CLI failed: %w (%s)", runErr, strings.TrimSpace(stderr))
	}

	// Parse stream-json NDJSON result envelope (t3code pattern: look for trailing result event).
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		var env struct {
			Type             string          `json:"type"`
			IsError          bool            `json:"is_error"`
			StructuredOutput json.RawMessage `json:"structured_output"`
			Result           string          `json:"result"`
		}
		if err := json.Unmarshal([]byte(line), &env); err == nil && env.Type == "result" {
			if env.IsError {
				return "", fmt.Errorf("claude CLI error: %s", env.Result)
			}
			if len(env.StructuredOutput) > 0 && string(env.StructuredOutput) != "null" {
				return string(env.StructuredOutput), nil
			}
			if strings.TrimSpace(env.Result) != "" {
				return env.Result, nil
			}
		}
	}
	if strings.TrimSpace(stdout) != "" {
		return stdout, nil
	}
	return "", errors.New("claude CLI exited with empty output")
}

func codexAppServerArgs(extra []string) []string {
	hasSub := false
	for _, a := range extra {
		if a == "app-server" {
			hasSub = true
			break
		}
	}
	if hasSub {
		return append([]string(nil), extra...)
	}
	out := []string{"app-server", "-c", "thread_unload_delay_secs=0"}
	return append(out, extra...)
}

func codexInitializeParams() map[string]any {
	return map[string]any{
		"clientInfo": map[string]any{
			"name":    "medicine-tracker",
			"title":   "Medicine Tracker",
			"version": "1.0.0",
		},
		"capabilities": map[string]any{
			"experimentalApi": false,
		},
	}
}

func rejectAllCodexRequests(method string, _ json.RawMessage) (any, *rpcErrorShape) {
	switch method {
	case "item/commandExecution/requestApproval", "item/fileChange/requestApproval", "execCommandApproval", "applyPatchApproval":
		return map[string]any{"decision": "cancel"}, nil
	case "item/tool/requestUserInput":
		return map[string]any{"answers": map[string]any{}}, nil
	default:
		return nil, &rpcErrorShape{
			Code:    -32601,
			Message: "Approvals and external tools are disabled in medicine extraction.",
		}
	}
}
