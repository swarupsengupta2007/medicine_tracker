package ai

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/swarup/medicine_tracker/backend/internal/config"
	"github.com/swarup/medicine_tracker/backend/internal/media"
)

// TestOutcome describes a live backend connectivity or CLI initialization check result.
type TestOutcome struct {
	OK        bool    `json:"ok"`
	Section   Section `json:"section"`
	Provider  string  `json:"provider"`
	Model     string  `json:"model,omitempty"`
	Detail    string  `json:"detail"`
	LatencyMs int64   `json:"latency_ms"`
}

// Service executes medicine image/PDF extraction and brand lookups across Section 1 (API) & Section 2 (ACP CLIs).
type Service struct {
	store      *ConfigStore
	httpClient *http.Client
}

// NewService constructs a unified AI service backed by ConfigStore.
func NewService(db *sql.DB, cfg config.Config) *Service {
	return &Service{
		store:      NewConfigStore(db, cfg),
		httpClient: &http.Client{Timeout: 120 * time.Second},
	}
}

// Settings returns sanitized Admin configuration for UI rendering.
func (s *Service) Settings(ctx context.Context) (SettingsPayload, error) {
	return s.store.View(ctx)
}

// UpdateSettings validates and stores partial Admin AI configuration updates.
func (s *Service) UpdateSettings(ctx context.Context, upd SettingsUpdate) (SettingsPayload, error) {
	return s.store.Update(ctx, upd)
}

// UpdateLegacySettings handles flat legacy {llm_base_url, llm_api_key, llm_model} writes.
func (s *Service) UpdateLegacySettings(ctx context.Context, raw map[string]string) error {
	return s.store.UpdateLegacyCompat(ctx, raw)
}

// IsReady reports whether the currently selected AI backend is ready to execute lookups/extraction.
func (s *Service) IsReady(ctx context.Context) bool {
	cfg, err := s.store.Load(ctx)
	if err != nil {
		return false
	}
	return IsConfigured(cfg)
}

// ExtractFromMedia runs structured medicine OCR/extraction on normalized images/PDFs.
func (s *Service) ExtractFromMedia(
	ctx context.Context,
	files []media.InputFile,
	categories []string,
) (ExtractionResult, error) {
	bundle, err := media.NormalizeForAI(files, media.NormalizeOptions{MaxEdgePx: media.DefaultMaxEdgePx})
	if err != nil {
		return ExtractionResult{}, err
	}

	cfg, err := s.store.Load(ctx)
	if err != nil {
		return ExtractionResult{}, err
	}
	if !IsConfigured(cfg) {
		return ExtractionResult{}, errors.New("AI vision/extraction backend is not configured or disabled in Admin Settings")
	}

	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	if timeout < 10*time.Second {
		timeout = 90 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	prompt := BuildImageExtractionPrompt(categories)
	rawText, section, providerName, modelName, err := s.dispatch(runCtx, cfg, bundle, prompt)
	if err != nil {
		return ExtractionResult{}, err
	}

	parsed, err := ParseExtractionJSON(rawText)
	if err != nil {
		return ExtractionResult{}, err
	}
	if err := ValidateExtraction(parsed); err != nil {
		return ExtractionResult{}, err
	}
	parsed.Section = section
	parsed.Provider = providerName
	if modelName != "" {
		parsed.Model = modelName
	}
	return parsed, nil
}

// LookupBrandText resolves a medicine brand query using whichever backend section & provider is active.
func (s *Service) LookupBrandText(
	ctx context.Context,
	brandQuery string,
	categories []string,
) (ExtractionResult, error) {
	cfg, err := s.store.Load(ctx)
	if err != nil {
		return ExtractionResult{}, err
	}
	if !IsConfigured(cfg) {
		return ExtractionResult{}, errors.New("AI backend is not configured or disabled in Admin Settings")
	}

	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	if timeout < 10*time.Second {
		timeout = 60 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	prompt := BuildTextLookupPrompt(brandQuery, categories)
	rawText, section, providerName, modelName, err := s.dispatch(runCtx, cfg, nil, prompt)
	if err != nil {
		return ExtractionResult{}, err
	}

	parsed, err := ParseExtractionJSON(rawText)
	if err != nil {
		return ExtractionResult{}, err
	}
	if parsed.BrandName == "" {
		parsed.BrandName = strings.TrimSpace(brandQuery)
	}
	parsed.Section = section
	parsed.Provider = providerName
	if modelName != "" {
		parsed.Model = modelName
	}
	return parsed, nil
}

func (s *Service) dispatch(
	ctx context.Context,
	cfg StoredConfig,
	bundle *media.NormalizedBundle,
	prompt string,
) (rawText string, section Section, providerName string, modelName string, err error) {
	if cfg.ActiveSection == SectionACP {
		acpCfg := cfg.ACPProviders[cfg.ActiveACPProvider]
		if !acpCfg.Enabled {
			return "", SectionACP, string(acpCfg.ID), acpCfg.Model, fmt.Errorf("CLI/ACP binding %s is disabled", acpCfg.ID)
		}
		rawText, err = s.dispatchACP(ctx, acpCfg, cfg.ReasoningEffort, bundle, prompt)
		return rawText, SectionACP, string(acpCfg.ID), acpCfg.Model, err
	}

	apiCfg := cfg.APIProviders[cfg.ActiveAPIProvider]
	if !apiCfg.Enabled {
		return "", SectionAPI, string(apiCfg.ID), apiCfg.Model, fmt.Errorf("API provider %s is disabled", apiCfg.ID)
	}
	rawText, err = s.invokeAPIMultimodal(ctx, apiCfg, cfg.ReasoningEffort, bundle, prompt)
	return rawText, SectionAPI, string(apiCfg.ID), apiCfg.Model, err
}

func (s *Service) dispatchACP(
	ctx context.Context,
	acpCfg ACPProviderConfig,
	effort string,
	bundle *media.NormalizedBundle,
	prompt string,
) (string, error) {
	if acpCfg.ID == ACPClaudeCode && acpCfg.BindingMode == ModeClaudeStreamJSON {
		return runClaudeStreamJSONBinding(ctx, acpCfg, bundle, prompt)
	}

	var imgs []media.MediaItem
	if bundle != nil {
		var err error
		imgs, err = media.RasterizePDFsIfNeeded(ctx, bundle)
		if err != nil {
			return "", err
		}
	}

	switch acpCfg.BindingMode {
	case ModeCodexAppServer:
		return runCodexAppServerBinding(ctx, acpCfg, effort, imgs, prompt)
	case ModeCodexExec:
		return runCodexExecBinding(ctx, acpCfg, effort, imgs, prompt)
	case ModeACP, "":
		return runACPBinding(ctx, acpCfg, imgs, prompt)
	default:
		return "", fmt.Errorf("unsupported binding mode %q for %s", acpCfg.BindingMode, acpCfg.ID)
	}
}

// TestBackend validates either an API provider (with a minimal JSON ping) or an ACP/Codex CLI (`initialize` probe).
func (s *Service) TestBackend(
	ctx context.Context,
	section Section,
	providerID string,
) TestOutcome {
	start := time.Now()
	cfg, err := s.store.Load(ctx)
	if err != nil {
		return TestOutcome{OK: false, Section: section, Provider: providerID, Detail: err.Error()}
	}
	if section == "" {
		section = cfg.ActiveSection
	}

	testCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	if section == SectionACP {
		id := ACPProviderID(providerID)
		if id == "" {
			id = cfg.ActiveACPProvider
		}
		acpCfg, ok := cfg.ACPProviders[id]
		if !ok {
			return TestOutcome{OK: false, Section: SectionACP, Provider: providerID, Detail: "unknown ACP provider"}
		}

		var detail string
		var probeErr error
		switch acpCfg.BindingMode {
		case ModeCodexAppServer:
			detail, probeErr = probeCodexAppServer(testCtx, acpCfg)
		case ModeACP, "":
			initResp, err := probeACPInitialize(testCtx, acpCfg)
			probeErr = err
			if err == nil {
				agentLabel := strings.TrimSpace(initResp.AgentInfo.Name + " " + initResp.AgentInfo.Version)
				if agentLabel == "" {
					agentLabel = acpCfg.Command
				}
				detail = fmt.Sprintf(
					"ACP v%d handshake OK: %s (promptCapabilities.image=%v)",
					initResp.ProtocolVersion,
					agentLabel,
					initResp.AgentCapabilities.PromptCapabilities.Image,
				)
			}
		case ModeCodexExec, ModeClaudeStreamJSON:
			resolved := resolveExecutable(acpCfg.Command)
			if resolved == "" {
				probeErr = fmt.Errorf("CLI executable %q not found on PATH", acpCfg.Command)
			} else {
				ver := readQuickVersion(resolved)
				detail = fmt.Sprintf("Executable verified at %s (%s)", resolved, ver)
			}
		}

		return TestOutcome{
			OK:        probeErr == nil,
			Section:   SectionACP,
			Provider:  string(id),
			Model:     acpCfg.Model,
			Detail:    errOrDetail(probeErr, detail),
			LatencyMs: time.Since(start).Milliseconds(),
		}
	}

	id := APIProviderID(providerID)
	if id == "" {
		id = cfg.ActiveAPIProvider
	}
	apiCfg, ok := cfg.APIProviders[id]
	if !ok {
		return TestOutcome{OK: false, Section: SectionAPI, Provider: providerID, Detail: "unknown API provider"}
	}
	raw, callErr := s.invokeAPIMultimodal(testCtx, apiCfg, "none", nil, `Return strictly valid JSON: {"ok":true}`)
	detail := fmt.Sprintf("Connected to %s (%s)", apiCfg.BaseURL, apiCfg.Model)
	if callErr == nil && strings.TrimSpace(raw) != "" {
		preview := strings.TrimSpace(raw)
		if len(preview) > 80 {
			preview = preview[:80] + "..."
		}
		detail += " -> " + preview
	}
	return TestOutcome{
		OK:        callErr == nil,
		Section:   SectionAPI,
		Provider:  string(id),
		Model:     apiCfg.Model,
		Detail:    errOrDetail(callErr, detail),
		LatencyMs: time.Since(start).Milliseconds(),
	}
}

func errOrDetail(err error, detail string) string {
	if err != nil {
		return err.Error()
	}
	return detail
}
