package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/swarup/medicine_tracker/backend/internal/media"
)

func (s *Service) invokeAPIMultimodal(
	ctx context.Context,
	cfg APIProviderConfig,
	effort string,
	bundle *media.NormalizedBundle,
	prompt string,
) (string, error) {
	switch cfg.ID {
	case APIAnthropic:
		return s.invokeAnthropic(ctx, cfg, bundle, prompt)
	case APIGemini:
		return s.invokeGemini(ctx, cfg, bundle, prompt)
	case APIOpenAI, APIXAI, APIMetaMuse, APIOpenRouter, APIOpenAICompat:
		return s.invokeOpenAICompatible(ctx, cfg, effort, bundle, prompt)
	default:
		return "", fmt.Errorf("unsupported API provider %q", cfg.ID)
	}
}

func (s *Service) invokeOpenAICompatible(
	ctx context.Context,
	cfg APIProviderConfig,
	effort string,
	bundle *media.NormalizedBundle,
	prompt string,
) (string, error) {
	meta := findAPIMeta(cfg.ID)
	supportsPDF := meta != nil && meta.SupportsPDF

	if strings.TrimSpace(cfg.BaseURL) == "" {
		return "", fmt.Errorf("base_url is required for %s", cfg.ID)
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return "", fmt.Errorf("model is required for %s", cfg.ID)
	}
	if meta != nil && !meta.KeyOptional && strings.TrimSpace(cfg.APIKey) == "" {
		return "", fmt.Errorf("API key is required for %s", cfg.ID)
	}

	contentParts := make([]any, 0, 4)
	contentParts = append(contentParts, map[string]any{
		"type": "text",
		"text": prompt,
	})

	if bundle != nil {
		var imgs []media.MediaItem
		switch {
		case supportsPDF && len(bundle.NativePDFs) > 0 && len(bundle.Images) == 0:
			// Send native PDF file blocks when uploading raw PDF directly without rasterized pages.
			for _, pdf := range bundle.NativePDFs {
				contentParts = append(contentParts, map[string]any{
					"type": "file",
					"file": map[string]any{
						"filename":  pdf.Name,
						"file_data": "data:application/pdf;base64," + base64.StdEncoding.EncodeToString(pdf.Data),
					},
				})
			}
		case len(bundle.Images) > 0 || len(bundle.NativePDFs) > 0 || len(bundle.NativeHEIFs) > 0:
			var err error
			imgs, err = media.RasterizePDFsIfNeeded(ctx, bundle)
			if err != nil {
				return "", err
			}
		}
		for _, img := range imgs {
			dataURL := "data:" + img.MIMEType + ";base64," + base64.StdEncoding.EncodeToString(img.Data)
			contentParts = append(contentParts, map[string]any{
				"type": "image_url",
				"image_url": map[string]any{
					"url":    dataURL,
					"detail": "high",
				},
			})
		}
	}

	buildBody := func(includeExtras bool) map[string]any {
		var userContent any = contentParts
		if len(contentParts) == 1 {
			userContent = prompt
		}
		body := map[string]any{
			"model":       cfg.Model,
			"temperature": 0.1,
			"messages": []map[string]any{
				{"role": "system", "content": "You are a clinical pharmacology OCR assistant. Output strict JSON only."},
				{"role": "user", "content": userContent},
			},
		}
		if includeExtras {
			body["response_format"] = map[string]string{"type": "json_object"}
			if effort != "" {
				body["reasoning_effort"] = effort
			}
		}
		return body
	}

	endpoint := strings.TrimRight(cfg.BaseURL, "/") + "/chat/completions"
	headers := map[string]string{"Content-Type": "application/json"}
	if cfg.APIKey != "" {
		headers["Authorization"] = "Bearer " + cfg.APIKey
	}
	if cfg.ID == APIOpenRouter {
		headers["HTTP-Referer"] = "https://github.com/swarupsengupta2007/medicine_tracker"
		headers["X-Title"] = "Medicine Tracker"
	}

	rawResp, status, err := s.doJSONRequest(ctx, endpoint, headers, buildBody(true))
	if err != nil && status == http.StatusBadRequest {
		// Retry without optional reasoning_effort/response_format for endpoints that reject extra parameters.
		rawResp, _, err = s.doJSONRequest(ctx, endpoint, headers, buildBody(false))
	}
	if err != nil {
		return "", err
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content any `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(rawResp, &parsed); err != nil {
		return "", fmt.Errorf("decode %s response: %w", cfg.ID, err)
	}
	if len(parsed.Choices) == 0 {
		return "", fmt.Errorf("%s returned no choices", cfg.ID)
	}
	return flattenContentValue(parsed.Choices[0].Message.Content), nil
}

func (s *Service) invokeAnthropic(
	ctx context.Context,
	cfg APIProviderConfig,
	bundle *media.NormalizedBundle,
	prompt string,
) (string, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return "", fmt.Errorf("Anthropic API key is required")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return "", fmt.Errorf("Anthropic model is required")
	}

	blocks := make([]any, 0, 4)
	if bundle != nil {
		for _, pdf := range bundle.NativePDFs {
			if len(bundle.Images) == 0 {
				blocks = append(blocks, map[string]any{
					"type": "document",
					"source": map[string]any{
						"type":       "base64",
						"media_type": "application/pdf",
						"data":       base64.StdEncoding.EncodeToString(pdf.Data),
					},
				})
			}
		}
		for _, img := range bundle.Images {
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
	blocks = append(blocks, map[string]any{"type": "text", "text": prompt})

	base := strings.TrimRight(cfg.BaseURL, "/")
	if base == "" {
		base = "https://api.anthropic.com"
	}
	endpoint := base + "/v1/messages"
	if strings.HasSuffix(base, "/v1") {
		endpoint = base + "/messages"
	}

	body := map[string]any{
		"model":       cfg.Model,
		"max_tokens":  1500,
		"temperature": 0.1,
		"system":      "You are a clinical pharmacology OCR assistant. Respond with strict JSON only.",
		"messages": []map[string]any{
			{"role": "user", "content": blocks},
		},
	}
	headers := map[string]string{
		"Content-Type":      "application/json",
		"x-api-key":         cfg.APIKey,
		"anthropic-version": "2023-06-01",
	}

	rawResp, _, err := s.doJSONRequest(ctx, endpoint, headers, body)
	if err != nil {
		return "", err
	}

	var parsed struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(rawResp, &parsed); err != nil {
		return "", fmt.Errorf("decode Anthropic response: %w", err)
	}
	var sb strings.Builder
	for _, block := range parsed.Content {
		if block.Type == "text" {
			sb.WriteString(block.Text)
		}
	}
	return sb.String(), nil
}

func (s *Service) invokeGemini(
	ctx context.Context,
	cfg APIProviderConfig,
	bundle *media.NormalizedBundle,
	prompt string,
) (string, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return "", fmt.Errorf("Google Gemini API key is required")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return "", fmt.Errorf("Google Gemini model is required")
	}

	parts := make([]any, 0, 5)
	if bundle != nil {
		for _, img := range bundle.Images {
			parts = append(parts, map[string]any{
				"inlineData": map[string]any{
					"mimeType": img.MIMEType,
					"data":     base64.StdEncoding.EncodeToString(img.Data),
				},
			})
		}
		for _, heif := range bundle.NativeHEIFs {
			parts = append(parts, map[string]any{
				"inlineData": map[string]any{
					"mimeType": heif.MIMEType,
					"data":     base64.StdEncoding.EncodeToString(heif.Data),
				},
			})
		}
		if len(bundle.Images) == 0 {
			for _, pdf := range bundle.NativePDFs {
				parts = append(parts, map[string]any{
					"inlineData": map[string]any{
						"mimeType": "application/pdf",
						"data":     base64.StdEncoding.EncodeToString(pdf.Data),
					},
				})
			}
		}
	}
	parts = append(parts, map[string]any{"text": prompt})

	base := strings.TrimRight(cfg.BaseURL, "/")
	if base == "" {
		base = "https://generativelanguage.googleapis.com"
	}
	modelName := strings.TrimPrefix(cfg.Model, "models/")
	endpoint := fmt.Sprintf("%s/v1beta/models/%s:generateContent", base, modelName)

	buildBody := func(jsonMime bool) map[string]any {
		genCfg := map[string]any{"temperature": 0.1}
		if jsonMime {
			genCfg["responseMimeType"] = "application/json"
		}
		return map[string]any{
			"contents": []map[string]any{
				{"role": "user", "parts": parts},
			},
			"generationConfig": genCfg,
		}
	}

	headers := map[string]string{
		"Content-Type":   "application/json",
		"x-goog-api-key": cfg.APIKey,
	}

	rawResp, status, err := s.doJSONRequest(ctx, endpoint, headers, buildBody(true))
	if err != nil && status == http.StatusBadRequest {
		// Gemma models hosted on AI Studio reject responseMimeType=application/json with HTTP 400.
		rawResp, _, err = s.doJSONRequest(ctx, endpoint, headers, buildBody(false))
	}
	if err != nil {
		return "", err
	}

	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(rawResp, &parsed); err != nil {
		return "", fmt.Errorf("decode Gemini response: %w", err)
	}
	if len(parsed.Candidates) == 0 {
		return "", fmt.Errorf("Gemini returned no candidates")
	}
	var sb strings.Builder
	for _, p := range parsed.Candidates[0].Content.Parts {
		sb.WriteString(p.Text)
	}
	return sb.String(), nil
}

func (s *Service) doJSONRequest(
	ctx context.Context,
	endpoint string,
	headers map[string]string,
	payload any,
) ([]byte, int, error) {
	rawReq, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(rawReq))
	if err != nil {
		return nil, 0, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	res, err := s.httpClient.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("HTTP request failed: %w", err)
	}
	defer res.Body.Close()

	bodyBytes, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return nil, res.StatusCode, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		msg := strings.TrimSpace(string(bodyBytes))
		if len(msg) > 400 {
			msg = msg[:400] + "..."
		}
		return bodyBytes, res.StatusCode, fmt.Errorf("provider returned HTTP %d: %s", res.StatusCode, msg)
	}
	return bodyBytes, res.StatusCode, nil
}

func flattenContentValue(v any) string {
	switch c := v.(type) {
	case string:
		return c
	case []any:
		var sb strings.Builder
		for _, item := range c {
			if m, ok := item.(map[string]any); ok {
				if txt, ok := m["text"].(string); ok {
					sb.WriteString(txt)
				}
			}
		}
		return sb.String()
	}
	return ""
}
