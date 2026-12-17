package ai

import "github.com/swarup/medicine_tracker/backend/internal/model"

// Section identifies which backend section executes AI extraction & brand lookup.
type Section string

const (
	SectionAPI Section = "api"
	SectionACP Section = "acp"
)

// APIProviderID identifies a Section 1 cloud/HTTP API provider.
type APIProviderID string

const (
	APIOpenAI       APIProviderID = "openai"
	APIAnthropic    APIProviderID = "anthropic"
	APIGemini       APIProviderID = "gemini"
	APIXAI          APIProviderID = "xai"
	APIMetaMuse     APIProviderID = "meta_muse"
	APIOpenRouter   APIProviderID = "openrouter"
	APIOpenAICompat APIProviderID = "openai_compat"
)

// ACPProviderID identifies a Section 2 local CLI / ACP binding.
type ACPProviderID string

const (
	ACPCodex       ACPProviderID = "codex"
	ACPClaudeCode  ACPProviderID = "claude_code"
	ACPGrok        ACPProviderID = "grok"
	ACPAntigravity ACPProviderID = "antigravity"
	ACPOpenCode    ACPProviderID = "opencode"
)

// BindingMode selects the wire protocol for a local CLI provider.
type BindingMode string

const (
	ModeCodexAppServer   BindingMode = "codex_app_server"
	ModeCodexExec        BindingMode = "codex_exec"
	ModeACP              BindingMode = "acp"
	ModeClaudeStreamJSON BindingMode = "claude_stream_json"
)

// APIProviderMeta describes defaults and UI metadata for a Section 1 provider.
type APIProviderMeta struct {
	ID              APIProviderID `json:"id"`
	Label           string        `json:"label"`
	Description     string        `json:"description"`
	DefaultBaseURL  string        `json:"default_base_url"`
	DefaultModel    string        `json:"default_model"`
	SuggestedModels []string      `json:"suggested_models"`
	RequiresBaseURL bool          `json:"requires_base_url"`
	KeyOptional     bool          `json:"key_optional"`
	SupportsPDF     bool          `json:"supports_pdf"`
}

// ACPBindingModeOption describes a selectable protocol mode for a Section 2 CLI.
type ACPBindingModeOption struct {
	ID             BindingMode `json:"id"`
	Label          string      `json:"label"`
	DefaultCommand string      `json:"default_command"`
	DefaultArgs    []string    `json:"default_args"`
}

// ACPProviderMeta describes defaults and probe rules for a Section 2 CLI binding.
type ACPProviderMeta struct {
	ID                ACPProviderID          `json:"id"`
	Label             string                 `json:"label"`
	Description       string                 `json:"description"`
	DefaultMode       BindingMode            `json:"default_mode"`
	Modes             []ACPBindingModeOption `json:"modes"`
	DefaultForceImage bool                   `json:"default_force_image"`
}

// APIProviderCatalog lists all 7 Section 1 providers in canonical display order.
var APIProviderCatalog = []APIProviderMeta{
	{
		ID:              APIOpenAI,
		Label:           "OpenAI",
		Description:     "OpenAI Platform API (/v1/chat/completions) with native image + PDF support.",
		DefaultBaseURL:  "https://api.openai.com/v1",
		DefaultModel:    "gpt-5.4-nano",
		SuggestedModels: []string{"gpt-5.4-nano", "gpt-6-luna", "gpt-5-mini", "gpt-4.1-mini"},
		SupportsPDF:     true,
	},
	{
		ID:              APIAnthropic,
		Label:           "Anthropic",
		Description:     "Anthropic Messages API (/v1/messages) with native image + PDF document blocks.",
		DefaultBaseURL:  "https://api.anthropic.com",
		DefaultModel:    "claude-haiku-4-5-20251001",
		SuggestedModels: []string{"claude-haiku-4-5-20251001", "claude-haiku-5.5", "claude-sonnet-4-6"},
		SupportsPDF:     true,
	},
	{
		ID:              APIGemini,
		Label:           "Google Gemini",
		Description:     "Google AI Studio / Gemini API (:generateContent) with free tier + native image/HEIC/PDF.",
		DefaultBaseURL:  "https://generativelanguage.googleapis.com",
		DefaultModel:    "gemini-2.5-flash-lite",
		SuggestedModels: []string{"gemini-2.5-flash-lite", "gemini-3.1-flash-lite", "gemma-4-31b-it", "gemma-4-26b-a4b-it", "gemini-3-flash-preview"},
		SupportsPDF:     true,
	},
	{
		ID:              APIXAI,
		Label:           "xAI",
		Description:     "xAI Grok API (https://api.x.ai/v1) for multimodal image extraction.",
		DefaultBaseURL:  "https://api.x.ai/v1",
		DefaultModel:    "grok-2-vision-latest",
		SuggestedModels: []string{"grok-2-vision-latest", "grok-4"},
	},
	{
		ID:              APIMetaMuse,
		Label:           "Meta AI Muse",
		Description:     "Meta Model API (https://api.meta.ai/v1) for Muse Spark / Ember multimodal vision.",
		DefaultBaseURL:  "https://api.meta.ai/v1",
		DefaultModel:    "muse-spark-1.3",
		SuggestedModels: []string{"muse-spark-1.3", "muse-ember-1.1"},
	},
	{
		ID:              APIOpenRouter,
		Label:           "OpenRouter",
		Description:     "Unified router for Qwen-VL, DeepSeek-VL, Gemma 4, Gemini, Claude, and GPT models.",
		DefaultBaseURL:  "https://openrouter.ai/api/v1",
		DefaultModel:    "qwen/qwen3.5-flash-02-23",
		SuggestedModels: []string{"qwen/qwen3.5-flash-02-23", "qwen/qwen3.5-35b-a3b", "qwen/qwen3.7-flash", "deepseek/deepseek-v4.1-flash-1017", "google/gemma-4-26b-a4b-it:free", "google/gemma-4-31b-it:free", "meta-llama/llama-4-scout"},
		SupportsPDF:     true,
	},
	{
		ID:              APIOpenAICompat,
		Label:           "OpenAI-Compatible Endpoint",
		Description:     "Custom Base URL + optional API key (Ollama, vLLM, LM Studio, Fireworks, Groq).",
		DefaultBaseURL:  "",
		DefaultModel:    "",
		SuggestedModels: []string{},
		RequiresBaseURL: true,
		KeyOptional:     true,
	},
}

// ACPProviderCatalog lists all 5 Section 2 CLI/ACP bindings inspired by pingdotgg/t3code.
var ACPProviderCatalog = []ACPProviderMeta{
	{
		ID:          ACPCodex,
		Label:       "Codex CLI",
		Description: "t3-code style stdio JSON-RPC binding via `codex app-server` (thread/start + turn/start localImage) or `codex-acp` / `codex exec`.",
		DefaultMode: ModeCodexAppServer,
		Modes: []ACPBindingModeOption{
			{ID: ModeCodexAppServer, Label: "Codex App-Server (t3-code stdio JSON-RPC)", DefaultCommand: "codex", DefaultArgs: []string{"app-server", "-c", "thread_unload_delay_secs=0"}},
			{ID: ModeACP, Label: "ACP Adapter (codex-acp stdio)", DefaultCommand: "codex-acp", DefaultArgs: nil},
			{ID: ModeCodexExec, Label: "Codex Exec (--image + --output-schema)", DefaultCommand: "codex", DefaultArgs: nil},
		},
	},
	{
		ID:          ACPClaudeCode,
		Label:       "Claude Code",
		Description: "Runs local `claude` CLI via `@agentclientprotocol/claude-agent-acp` (ACP) or native `--input-format stream-json`.",
		DefaultMode: ModeClaudeStreamJSON,
		Modes: []ACPBindingModeOption{
			{ID: ModeClaudeStreamJSON, Label: "Claude Headless Stream-JSON (t3-code native)", DefaultCommand: "claude", DefaultArgs: nil},
			{ID: ModeACP, Label: "ACP Adapter (claude-agent-acp stdio)", DefaultCommand: "claude-agent-acp", DefaultArgs: nil},
		},
	},
	{
		ID:                ACPGrok,
		Label:             "Grok Build",
		Description:       "Runs `grok agent stdio` (or `fx acp`) over ACP JSON-RPC with vision image block override enabled.",
		DefaultMode:       ModeACP,
		DefaultForceImage: true,
		Modes: []ACPBindingModeOption{
			{ID: ModeACP, Label: "ACP stdio (grok agent stdio)", DefaultCommand: "grok", DefaultArgs: []string{"agent", "stdio"}},
		},
	},
	{
		ID:          ACPAntigravity,
		Label:       "Antigravity CLI",
		Description: "Runs `agy acp` over ACP JSON-RPC stdio in isolated read-only mode.",
		DefaultMode: ModeACP,
		Modes: []ACPBindingModeOption{
			{ID: ModeACP, Label: "ACP stdio (agy acp)", DefaultCommand: "agy", DefaultArgs: []string{"acp"}},
		},
	},
	{
		ID:          ACPOpenCode,
		Label:       "OpenCode",
		Description: "Runs `opencode acp` natively over ACP JSON-RPC stdio.",
		DefaultMode: ModeACP,
		Modes: []ACPBindingModeOption{
			{ID: ModeACP, Label: "ACP stdio (opencode acp)", DefaultCommand: "opencode", DefaultArgs: []string{"acp"}},
		},
	},
}

// APIProviderConfig holds user-editable settings for one Section 1 API key provider.
type APIProviderConfig struct {
	ID         APIProviderID `json:"id"`
	Enabled    bool          `json:"enabled"`
	BaseURL    string        `json:"base_url"`
	Model      string        `json:"model"`
	APIKey     string        `json:"api_key,omitempty"`      // write-only / internal
	HasAPIKey  bool          `json:"has_api_key"`            // read-safe indicator
	APIKeyHint string        `json:"api_key_hint,omitempty"` // masked hint like sk-...1234
}

// ACPProviderConfig holds user-editable settings for one Section 2 local CLI / ACP binding.
type ACPProviderConfig struct {
	ID               ACPProviderID `json:"id"`
	Enabled          bool          `json:"enabled"`
	BindingMode      BindingMode   `json:"binding_mode"`
	Command          string        `json:"command"`
	Args             []string      `json:"args"`
	Model            string        `json:"model"`
	EnvHome          string        `json:"env_home,omitempty"`
	ForceImageBlocks bool          `json:"force_image_blocks"`
}

// LocalCLIProbe reports whether a local CLI command is executable on this server.
type LocalCLIProbe struct {
	ID           ACPProviderID `json:"id"`
	Command      string        `json:"command"`
	Installed    bool          `json:"installed"`
	ResolvedPath string        `json:"resolved_path,omitempty"`
	Version      string        `json:"version,omitempty"`
}

// ProbedModel represents a model dynamically discovered from a local CLI runtime (e.g. `codex app-server`).
type ProbedModel struct {
	ID                     string   `json:"id"`
	DisplayName            string   `json:"display_name"`
	Description            string   `json:"description,omitempty"`
	IsDefault              bool     `json:"is_default,omitempty"`
	Hidden                 bool     `json:"hidden,omitempty"`
	SupportsImage          bool     `json:"supports_image"`
	InputModalities        []string `json:"input_modalities,omitempty"`
	DefaultReasoningEffort string   `json:"default_reasoning_effort,omitempty"`
	SupportedEfforts       []string `json:"supported_efforts,omitempty"`
	UpgradeModel           string   `json:"upgrade_model,omitempty"`
}

// ProbedModelCatalog caches discovered models and auth metadata for a CLI provider.
type ProbedModelCatalog struct {
	Provider    ACPProviderID `json:"provider"`
	ProbedAt    string        `json:"probed_at,omitempty"`
	AccountInfo string        `json:"account_info,omitempty"`
	UserAgent   string        `json:"user_agent,omitempty"`
	Models      []ProbedModel `json:"models"`
}

// ProbeModelsRequest configures an on-demand model catalog probe for a CLI backend.
type ProbeModelsRequest struct {
	Section     Section     `json:"section"`
	Provider    string      `json:"provider"`
	BindingMode BindingMode `json:"binding_mode,omitempty"`
	Command     string      `json:"command,omitempty"`
	Args        []string    `json:"args,omitempty"`
	EnvHome     *string     `json:"env_home,omitempty"`
}

// StoredConfig holds the full AI configuration persisted across system_settings.
type StoredConfig struct {
	ActiveSection     Section                             `json:"active_section"`
	ActiveAPIProvider APIProviderID                       `json:"active_api_provider"`
	ActiveACPProvider ACPProviderID                       `json:"active_acp_provider"`
	ReasoningEffort   string                              `json:"reasoning_effort"`
	TimeoutSeconds    int                                 `json:"timeout_seconds"`
	APIProviders      map[APIProviderID]APIProviderConfig `json:"api_providers"`
	ACPProviders      map[ACPProviderID]ACPProviderConfig `json:"acp_providers"`
}

// SettingsPayload is returned to the Admin Settings page (with secrets masked and catalogs attached).
type SettingsPayload struct {
	StoredConfig
	LegacyCompatible bool                                 `json:"legacy_compatible"`
	Ready            bool                                 `json:"ready"`
	APICatalog       []APIProviderMeta                    `json:"api_catalog"`
	ACPCatalog       []ACPProviderMeta                    `json:"acp_catalog"`
	CLIProbes        []LocalCLIProbe                      `json:"cli_probes"`
	ProbedCatalogs   map[ACPProviderID]ProbedModelCatalog `json:"probed_catalogs,omitempty"`
}

// SettingsUpdate carries partial updates from the Admin Settings UI.
type SettingsUpdate struct {
	ActiveSection     *Section                            `json:"active_section,omitempty"`
	ActiveAPIProvider *APIProviderID                      `json:"active_api_provider,omitempty"`
	ActiveACPProvider *ACPProviderID                      `json:"active_acp_provider,omitempty"`
	ReasoningEffort   *string                             `json:"reasoning_effort,omitempty"`
	TimeoutSeconds    *int                                `json:"timeout_seconds,omitempty"`
	APIProviders      map[APIProviderID]APIProviderUpdate `json:"api_providers,omitempty"`
	ACPProviders      map[ACPProviderID]ACPProviderConfig `json:"acp_providers,omitempty"`
}

// APIProviderUpdate updates one API provider without accidentally clobbering existing keys.
type APIProviderUpdate struct {
	Enabled     *bool   `json:"enabled,omitempty"`
	BaseURL     *string `json:"base_url,omitempty"`
	Model       *string `json:"model,omitempty"`
	APIKey      *string `json:"api_key,omitempty"`       // non-empty sets new key
	ClearAPIKey bool    `json:"clear_api_key,omitempty"` // true deletes stored key
}

// ExtractionResult holds structured medicine pack/prescription metadata returned to AddMedicinePage.
type ExtractionResult struct {
	Section           Section                 `json:"section"`
	Provider          string                  `json:"provider"`
	Model             string                  `json:"model,omitempty"`
	BrandName         string                  `json:"brand_name"`
	Manufacturer      string                  `json:"manufacturer,omitempty"`
	DosageForm        string                  `json:"dosage_form,omitempty"`
	DefaultUnit       string                  `json:"default_unit,omitempty"`
	PackSize          float64                 `json:"pack_size,omitempty"`
	RemainingQuantity *float64                `json:"remaining_quantity,omitempty"`
	SuggestedCategory string                  `json:"suggested_category,omitempty"`
	Expiry            string                  `json:"expiry,omitempty"`
	BatchNumber       string                  `json:"batch_number,omitempty"`
	Barcode           string                  `json:"barcode,omitempty"`
	Ingredients       []model.IngredientInput `json:"ingredients"`
	Notes             string                  `json:"notes,omitempty"`
	Confidence        string                  `json:"confidence,omitempty"`
	CanonicalKey      string                  `json:"canonical_key,omitempty"`
	DisplayName       string                  `json:"display_name,omitempty"`
	CatalogMatched    bool                    `json:"catalog_matched,omitempty"`
}
