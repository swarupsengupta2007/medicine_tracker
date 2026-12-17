package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/swarup/medicine_tracker/backend/internal/config"
	"github.com/swarup/medicine_tracker/backend/internal/db"
	"github.com/swarup/medicine_tracker/backend/internal/media"
)

func samplePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	img.Set(10, 10, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	return buf.Bytes()
}

func TestParseExtractionJSONAndExpiryNormalization(t *testing.T) {
	raw := "Sure! Here is the extracted JSON:\n```json\n" + `{
		"brand_name": "Augmentin 625 Duo",
		"manufacturer": "GSK",
		"dosage_form": "Tablet",
		"default_unit": "tablets",
		"pack_size": "10 tabs",
		"suggested_category": "Antibiotics",
		"expiry": "EXP AUG 27",
		"batch_number": "A123B",
		"barcode": "8901234567890",
		"ingredients": [
			{"name": "Amoxycillin", "strength": "500 mg"},
			{"name": "Clavulanic Acid", "strength": "125 mg"}
		],
		"confidence": "HIGH"
	}` + "\n```\nLet me know if you need more."

	res, err := ParseExtractionJSON(raw)
	if err != nil {
		t.Fatalf("ParseExtractionJSON: %v", err)
	}
	if res.BrandName != "Augmentin 625 Duo" {
		t.Fatalf("unexpected brand_name: %q", res.BrandName)
	}
	if res.Expiry != "08/2027" {
		t.Fatalf("expected normalized expiry 08/2027, got %q", res.Expiry)
	}
	if res.PackSize != 10 {
		t.Fatalf("expected pack_size 10, got %v", res.PackSize)
	}
	if res.BatchNumber != "A123B" || res.Confidence != "high" {
		t.Fatalf("unexpected batch/confidence: %+v", res)
	}
	if res.CanonicalKey == "" || len(res.Ingredients) != 2 {
		t.Fatalf("expected 2 canonicalized ingredients, got %+v", res)
	}
}

func TestConfigStoreMasksSecretsAndSupportsBothSections(t *testing.T) {
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer conn.Close()

	store := NewConfigStore(conn, config.Load())

	sec := SectionAPI
	prov := APIAnthropic
	enabled := true
	key := "sk-ant-api03-secret-987654"
	mdl := "claude-haiku-4-5-20251001"
	view, err := store.Update(context.Background(), SettingsUpdate{
		ActiveSection:     &sec,
		ActiveAPIProvider: &prov,
		APIProviders: map[APIProviderID]APIProviderUpdate{
			APIAnthropic: {Enabled: &enabled, APIKey: &key, Model: &mdl},
		},
		ACPProviders: map[ACPProviderID]ACPProviderConfig{
			ACPGrok: {
				ID:               ACPGrok,
				Enabled:          true,
				BindingMode:      ModeACP,
				Command:          "grok",
				Args:             []string{"agent", "stdio"},
				ForceImageBlocks: true,
			},
		},
	})
	if err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	if !view.Ready || view.ActiveAPIProvider != APIAnthropic {
		t.Fatalf("expected Anthropic active & ready, got %+v", view)
	}
	ant := view.APIProviders[APIAnthropic]
	if ant.APIKey != "" {
		t.Fatalf("APIKey leaked in View(): %q", ant.APIKey)
	}
	if !ant.HasAPIKey || !strings.Contains(ant.APIKeyHint, "7654") {
		t.Fatalf("expected masked hint ending 7654, got %+v", ant)
	}

	// Clearing key turns off readiness for non-key-optional provider.
	cleared, err := store.Update(context.Background(), SettingsUpdate{
		APIProviders: map[APIProviderID]APIProviderUpdate{
			APIAnthropic: {ClearAPIKey: true},
		},
	})
	if err != nil {
		t.Fatalf("ClearAPIKey update failed: %v", err)
	}
	if cleared.Ready || cleared.APIProviders[APIAnthropic].HasAPIKey {
		t.Fatalf("expected Anthropic unready after key clear: %+v", cleared.APIProviders[APIAnthropic])
	}
}

func TestSection1CloudAPIProvidersWireProtocols(t *testing.T) {
	pngBytes := samplePNG(t)
	pdfBytes := []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\ntrailer\n<<>>\n%%EOF")

	// 1. OpenAI-compatible (OpenAI, xAI, Meta AI Muse, OpenRouter, custom compat)
	var seenAuth, seenTitle string
	var seenHasFileBlock bool
	oaiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		seenTitle = r.Header.Get("X-Title")
		raw, _ := io.ReadAll(r.Body)
		if bytes.Contains(raw, []byte(`"type":"file"`)) {
			seenHasFileBlock = true
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"brand_name\":\"Dolo 650\",\"dosage_form\":\"Tablet\",\"default_unit\":\"tablets\",\"pack_size\":15,\"suggested_category\":\"Pain & Fever\",\"expiry\":\"09/2027\",\"batch_number\":\"DL9\",\"barcode\":\"\",\"ingredients\":[{\"name\":\"Paracetamol\",\"strength\":\"650mg\"}],\"notes\":\"\",\"confidence\":\"high\"}"}}]}`))
	}))
	defer oaiSrv.Close()

	// 2. Anthropic Messages API
	var seenAntKey, seenAntDoc string
	antSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAntKey = r.Header.Get("x-api-key")
		raw, _ := io.ReadAll(r.Body)
		seenAntDoc = string(raw)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"{\"brand_name\":\"Pan-D\",\"dosage_form\":\"Capsule\",\"default_unit\":\"capsules\",\"pack_size\":15,\"suggested_category\":\"Stomach & Digestion\",\"expiry\":\"11/2027\",\"batch_number\":\"PD4\",\"barcode\":\"\",\"ingredients\":[{\"name\":\"Pantoprazole\",\"strength\":\"40mg\"}],\"notes\":\"\",\"confidence\":\"high\"}"}]}`))
	}))
	defer antSrv.Close()

	// 3. Gemini API with fallback when Gemma-style JSON mode returns HTTP 400 first
	var geminiCalls int
	gemSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		geminiCalls++
		raw, _ := io.ReadAll(r.Body)
		if geminiCalls == 1 && bytes.Contains(raw, []byte("responseMimeType")) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"JSON mode is not enabled for this model"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"{\"brand_name\":\"Azithral 500\",\"dosage_form\":\"Tablet\",\"default_unit\":\"tablets\",\"pack_size\":5,\"suggested_category\":\"Antibiotics\",\"expiry\":\"04/2028\",\"batch_number\":\"AZ5\",\"barcode\":\"\",\"ingredients\":[{\"name\":\"Azithromycin\",\"strength\":\"500mg\"}],\"notes\":\"\",\"confidence\":\"high\"}"}]}}]}`))
	}))
	defer gemSrv.Close()

	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer conn.Close()
	svc := NewService(conn, config.Load())

	// Exercise OpenRouter with native PDF
	sec := SectionAPI
	or := APIOpenRouter
	en := true
	orKey := "or-test-key"
	orBase := oaiSrv.URL
	orMdl := "qwen/qwen3.5-flash-02-23"
	_, err = svc.UpdateSettings(context.Background(), SettingsUpdate{
		ActiveSection:     &sec,
		ActiveAPIProvider: &or,
		APIProviders: map[APIProviderID]APIProviderUpdate{
			APIOpenRouter: {Enabled: &en, BaseURL: &orBase, APIKey: &orKey, Model: &orMdl},
		},
	})
	if err != nil {
		t.Fatalf("UpdateSettings OpenRouter: %v", err)
	}
	res, err := svc.ExtractFromMedia(context.Background(), []media.InputFile{
		{Name: "rx.pdf", Data: pdfBytes},
	}, []string{"Pain & Fever"})
	if err != nil {
		t.Fatalf("ExtractFromMedia OpenRouter PDF: %v", err)
	}
	if seenAuth != "Bearer or-test-key" || seenTitle != "Medicine Tracker" || !seenHasFileBlock || res.BrandName != "Dolo 650" {
		t.Fatalf("unexpected OpenRouter request/response: auth=%q title=%q fileBlock=%v res=%+v", seenAuth, seenTitle, seenHasFileBlock, res)
	}

	// Exercise Anthropic with image + PDF
	ant := APIAnthropic
	antKey := "ant-secret"
	antBase := antSrv.URL
	antMdl := "claude-haiku-4-5-20251001"
	_, _ = svc.UpdateSettings(context.Background(), SettingsUpdate{
		ActiveAPIProvider: &ant,
		APIProviders: map[APIProviderID]APIProviderUpdate{
			APIAnthropic: {Enabled: &en, BaseURL: &antBase, APIKey: &antKey, Model: &antMdl},
		},
	})
	res, err = svc.ExtractFromMedia(context.Background(), []media.InputFile{
		{Name: "pack.png", Data: pngBytes},
	}, []string{"Stomach & Digestion"})
	if err != nil {
		t.Fatalf("ExtractFromMedia Anthropic: %v", err)
	}
	if seenAntKey != "ant-secret" || !strings.Contains(seenAntDoc, `"type":"image"`) || res.BrandName != "Pan-D" {
		t.Fatalf("unexpected Anthropic result: key=%q res=%+v", seenAntKey, res)
	}

	// Exercise Gemini including JSON-mode 400 fallback
	gem := APIGemini
	gemKey := "gem-secret"
	gemBase := gemSrv.URL
	gemMdl := "gemma-4-31b-it"
	_, _ = svc.UpdateSettings(context.Background(), SettingsUpdate{
		ActiveAPIProvider: &gem,
		APIProviders: map[APIProviderID]APIProviderUpdate{
			APIGemini: {Enabled: &en, BaseURL: &gemBase, APIKey: &gemKey, Model: &gemMdl},
		},
	})
	res, err = svc.ExtractFromMedia(context.Background(), []media.InputFile{
		{Name: "strip.png", Data: pngBytes},
	}, []string{"Antibiotics"})
	if err != nil {
		t.Fatalf("ExtractFromMedia Gemini fallback: %v", err)
	}
	if geminiCalls != 2 || res.BrandName != "Azithral 500" {
		t.Fatalf("expected 2 Gemini calls (400 fallback) and Azithral 500, got calls=%d res=%+v", geminiCalls, res)
	}
}

func TestSection2ACPAndCodexStdioBindings(t *testing.T) {
	conn, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer conn.Close()
	svc := NewService(conn, config.Load())
	pngBytes := samplePNG(t)

	testExe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}

	sec := SectionACP
	// 1. Test Grok-style ACP child process reporting promptCapabilities.image=false with ForceImageBlocks=true
	grok := ACPGrok
	_, err = svc.UpdateSettings(context.Background(), SettingsUpdate{
		ActiveSection:     &sec,
		ActiveACPProvider: &grok,
		ACPProviders: map[ACPProviderID]ACPProviderConfig{
			ACPGrok: {
				ID:               ACPGrok,
				Enabled:          true,
				BindingMode:      ModeACP,
				Command:          testExe,
				Args:             []string{"-test.run=TestHelperStdioAgent", "--", "acp-grok"},
				ForceImageBlocks: true,
			},
		},
	})
	if err != nil {
		t.Fatalf("UpdateSettings ACP Grok: %v", err)
	}
	probe := svc.TestBackend(context.Background(), SectionACP, string(ACPGrok))
	if !probe.OK || !strings.Contains(probe.Detail, "mock-grok-acp") {
		t.Fatalf("expected ACP probe pass, got %+v", probe)
	}
	ext, err := svc.ExtractFromMedia(context.Background(), []media.InputFile{
		{Name: "grok_pack.png", Data: pngBytes},
	}, []string{"Pain & Fever"})
	if err != nil {
		t.Fatalf("ExtractFromMedia ACP Grok: %v", err)
	}
	if ext.BrandName != "Crocin Advance" || ext.Expiry != "12/2027" {
		t.Fatalf("unexpected ACP Grok extraction: %+v", ext)
	}

	// 2. Test Codex App-Server stdio JSON-RPC binding (initialize -> initialized -> thread/start -> turn/start localImage)
	codexID := ACPCodex
	_, err = svc.UpdateSettings(context.Background(), SettingsUpdate{
		ActiveSection:     &sec,
		ActiveACPProvider: &codexID,
		ACPProviders: map[ACPProviderID]ACPProviderConfig{
			ACPCodex: {
				ID:          ACPCodex,
				Enabled:     true,
				BindingMode: ModeCodexAppServer,
				Command:     testExe,
				Args:        []string{"-test.run=TestHelperStdioAgent", "--", "app-server"},
			},
		},
	})
	if err != nil {
		t.Fatalf("UpdateSettings Codex: %v", err)
	}
	codexExt, err := svc.ExtractFromMedia(context.Background(), []media.InputFile{
		{Name: "codex_pack.png", Data: pngBytes},
	}, []string{"Stomach & Digestion"})
	if err != nil {
		t.Fatalf("ExtractFromMedia Codex app-server: %v", err)
	}
	if codexExt.BrandName != "Gelusil MPS" || codexExt.BatchNumber != "GM77" {
		t.Fatalf("unexpected Codex extraction: %+v", codexExt)
	}
}

// TestHelperStdioAgent acts as a real child-process JSON-RPC agent over stdin/stdout during go test.
func TestHelperStdioAgent(t *testing.T) {
	mode := ""
	for i, arg := range os.Args {
		if arg == "--" && i+1 < len(os.Args) {
			mode = os.Args[i+1]
			break
		}
	}
	if mode == "" {
		return
	}

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	sawInitialized := false

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			continue
		}

		if mode == "acp-grok" {
			switch req.Method {
			case "initialize":
				writeLine(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result": map[string]any{
						"protocolVersion": 1,
						"agentCapabilities": map[string]any{
							"promptCapabilities": map[string]any{"image": false},
						},
						"agentInfo": map[string]any{"name": "mock-grok-acp", "version": "1.0.0"},
					},
				})
			case "session/new":
				writeLine(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result":  map[string]any{"sessionId": "sess_mock_1"},
				})
			case "session/prompt":
				var p struct {
					Prompt []struct {
						Type string `json:"type"`
						Data string `json:"data"`
					} `json:"prompt"`
				}
				_ = json.Unmarshal(req.Params, &p)
				hasImg := false
				for _, b := range p.Prompt {
					if b.Type == "image" && len(b.Data) > 10 {
						hasImg = true
					}
				}
				if !hasImg {
					writeLine(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"error":   map[string]any{"code": -32602, "message": "missing image content block"},
					})
					continue
				}
				// Verify client cancels permission requests safely during extraction.
				writeLine(map[string]any{
					"jsonrpc": "2.0",
					"id":      999,
					"method":  "session/request_permission",
					"params":  map[string]any{"sessionId": "sess_mock_1"},
				})
				writeLine(map[string]any{
					"jsonrpc": "2.0",
					"method":  "session/update",
					"params": map[string]any{
						"sessionId": "sess_mock_1",
						"update": map[string]any{
							"sessionUpdate": "agent_message_chunk",
							"content": map[string]any{
								"type": "text",
								"text": `{"brand_name":"Crocin Advance","dosage_form":"Tablet","default_unit":"tablets","pack_size":20,"suggested_category":"Pain & Fever","expiry":"12/2027","batch_number":"CA1","barcode":"","ingredients":[{"name":"Paracetamol","strength":"500mg"}],"notes":"","confidence":"high"}`,
							},
						},
					},
				})
				writeLine(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result":  map[string]any{"stopReason": "end_turn"},
				})
			}
			continue
		}

		if mode == "app-server" {
			switch req.Method {
			case "initialize":
				writeLine(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result":  map[string]any{"userAgent": "codex-mock/0.177"},
				})
			case "initialized":
				sawInitialized = true
			case "thread/start":
				if !sawInitialized {
					writeLine(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"error":   map[string]any{"code": -32600, "message": "not initialized"},
					})
					continue
				}
				writeLine(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result":  map[string]any{"thread": map[string]any{"id": "thr_mock_1"}},
				})
			case "turn/start":
				var tp struct {
					ThreadID     string          `json:"threadId"`
					OutputSchema json.RawMessage `json:"outputSchema"`
					Input        []struct {
						Type string `json:"type"`
						Path string `json:"path"`
					} `json:"input"`
				}
				_ = json.Unmarshal(req.Params, &tp)
				localOK := false
				for _, in := range tp.Input {
					if in.Type == "localImage" && in.Path != "" {
						if st, statErr := os.Stat(in.Path); statErr == nil && st.Size() > 0 {
							localOK = true
						}
					}
				}
				if !localOK || len(tp.OutputSchema) == 0 {
					writeLine(map[string]any{
						"jsonrpc": "2.0",
						"id":      req.ID,
						"error":   map[string]any{"code": -32602, "message": "missing readable localImage or outputSchema"},
					})
					continue
				}
				writeLine(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result":  map[string]any{"turn": map[string]any{"id": "turn_mock_1"}},
				})
				writeLine(map[string]any{
					"jsonrpc": "2.0",
					"method":  "item/completed",
					"params": map[string]any{
						"threadId": tp.ThreadID,
						"item": map[string]any{
							"type": "agentMessage",
							"text": `{"brand_name":"Gelusil MPS","dosage_form":"Tablet","default_unit":"tablets","pack_size":15,"suggested_category":"Stomach & Digestion","expiry":"05/2028","batch_number":"GM77","barcode":"","ingredients":[{"name":"Aluminium Hydroxide","strength":"250mg"}],"notes":"","confidence":"high"}`,
						},
					},
				})
				writeLine(map[string]any{
					"jsonrpc": "2.0",
					"method":  "turn/completed",
					"params": map[string]any{
						"threadId": tp.ThreadID,
						"turn":     map[string]any{"id": "turn_mock_1", "status": "completed"},
					},
				})
			}
		}
	}
	os.Exit(0)
}

func writeLine(v any) {
	b, _ := json.Marshal(v)
	_, _ = fmt.Fprintln(os.Stdout, string(b))
}
