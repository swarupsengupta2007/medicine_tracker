package ai

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/swarup/medicine_tracker/backend/internal/config"
)

const (
	settingsKeyAIConfig     = "ai_config"
	settingsKeyPrefix       = "ai_api_key_"
	settingsKeyProbedPrefix = "ai_probed_models_"
)

// DefaultStoredConfig builds initial defaults for all 7 API providers and 5 ACP CLI bindings.
func DefaultStoredConfig(cfg config.Config) StoredConfig {
	apiMap := make(map[APIProviderID]APIProviderConfig, len(APIProviderCatalog))
	for _, meta := range APIProviderCatalog {
		apiMap[meta.ID] = APIProviderConfig{
			ID:      meta.ID,
			BaseURL: meta.DefaultBaseURL,
			Model:   meta.DefaultModel,
		}
	}

	acpMap := make(map[ACPProviderID]ACPProviderConfig, len(ACPProviderCatalog))
	for _, meta := range ACPProviderCatalog {
		var cmd string
		var args []string
		for _, m := range meta.Modes {
			if m.ID == meta.DefaultMode {
				cmd = m.DefaultCommand
				args = append([]string(nil), m.DefaultArgs...)
				break
			}
		}
		acpMap[meta.ID] = ACPProviderConfig{
			ID:               meta.ID,
			BindingMode:      meta.DefaultMode,
			Command:          cmd,
			Args:             args,
			ForceImageBlocks: meta.DefaultForceImage,
		}
	}

	activeAPI := APIOpenRouter
	// Honor legacy env config when set so existing self-hosted deployments keep working seamlessly.
	if strings.TrimSpace(cfg.LLMBaseURL) != "" || strings.TrimSpace(cfg.LLMModel) != "" || strings.TrimSpace(cfg.LLMAPIKey) != "" {
		c := apiMap[APIOpenAICompat]
		c.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.LLMBaseURL), "/")
		c.Model = strings.TrimSpace(cfg.LLMModel)
		c.APIKey = strings.TrimSpace(cfg.LLMAPIKey)
		c.Enabled = c.BaseURL != "" && c.Model != ""
		c.HasAPIKey = c.APIKey != ""
		c.APIKeyHint = maskSecret(c.APIKey)
		apiMap[APIOpenAICompat] = c
		activeAPI = APIOpenAICompat
	}

	return StoredConfig{
		ActiveSection:     SectionAPI,
		ActiveAPIProvider: activeAPI,
		ActiveACPProvider: ACPCodex,
		ReasoningEffort:   "low",
		TimeoutSeconds:    90,
		APIProviders:      apiMap,
		ACPProviders:      acpMap,
	}
}

// ConfigStore persists and loads Section 1 & Section 2 backend settings using SQLite system_settings.
type ConfigStore struct {
	db  *sql.DB
	cfg config.Config
}

// NewConfigStore creates a config manager backed by SQLite and startup env vars.
func NewConfigStore(db *sql.DB, cfg config.Config) *ConfigStore {
	return &ConfigStore{db: db, cfg: cfg}
}

// Load returns the resolved internal configuration including secrets (for server-side execution only).
func (s *ConfigStore) Load(ctx context.Context) (StoredConfig, error) {
	out := DefaultStoredConfig(s.cfg)

	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM system_settings`)
	if err != nil {
		return out, err
	}
	defer rows.Close()

	kv := make(map[string]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err == nil {
			kv[k] = v
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}

	// Merge structured ai_config JSON if previously persisted.
	if rawJSON := strings.TrimSpace(kv[settingsKeyAIConfig]); rawJSON != "" {
		var saved StoredConfig
		if err := json.Unmarshal([]byte(rawJSON), &saved); err == nil {
			if saved.ActiveSection == SectionAPI || saved.ActiveSection == SectionACP {
				out.ActiveSection = saved.ActiveSection
			}
			if _, ok := out.APIProviders[saved.ActiveAPIProvider]; ok {
				out.ActiveAPIProvider = saved.ActiveAPIProvider
			}
			if _, ok := out.ACPProviders[saved.ActiveACPProvider]; ok {
				out.ActiveACPProvider = saved.ActiveACPProvider
			}
			if saved.ReasoningEffort != "" {
				out.ReasoningEffort = saved.ReasoningEffort
			}
			if saved.TimeoutSeconds >= 10 && saved.TimeoutSeconds <= 600 {
				out.TimeoutSeconds = saved.TimeoutSeconds
			}
			for id, p := range saved.APIProviders {
				def, exists := out.APIProviders[id]
				if !exists {
					continue
				}
				def.Enabled = p.Enabled
				if strings.TrimSpace(p.BaseURL) != "" || id == APIOpenAICompat {
					def.BaseURL = strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
				}
				if strings.TrimSpace(p.Model) != "" || id == APIOpenAICompat {
					def.Model = strings.TrimSpace(p.Model)
				}
				out.APIProviders[id] = def
			}
			for id, p := range saved.ACPProviders {
				def, exists := out.ACPProviders[id]
				if !exists {
					continue
				}
				def.Enabled = p.Enabled
				if p.BindingMode != "" {
					def.BindingMode = p.BindingMode
				}
				if strings.TrimSpace(p.Command) != "" {
					def.Command = strings.TrimSpace(p.Command)
				}
				if p.Args != nil {
					def.Args = p.Args
				}
				def.Model = strings.TrimSpace(p.Model)
				def.EnvHome = strings.TrimSpace(p.EnvHome)
				def.ForceImageBlocks = p.ForceImageBlocks
				out.ACPProviders[id] = def
			}
		}
	} else {
		// Backward-compatibility migration for installations with legacy llm_* settings only.
		compat := out.APIProviders[APIOpenAICompat]
		if v := strings.TrimSpace(kv["llm_base_url"]); v != "" {
			compat.BaseURL = strings.TrimRight(v, "/")
		}
		if v := strings.TrimSpace(kv["llm_model"]); v != "" {
			compat.Model = v
		}
		if compat.BaseURL != "" && compat.Model != "" {
			compat.Enabled = true
			out.ActiveAPIProvider = APIOpenAICompat
			out.ActiveSection = SectionAPI
		}
		out.APIProviders[APIOpenAICompat] = compat
	}

	// Overlay secret keys from system_settings (falling back to legacy llm_api_key / env).
	for id, p := range out.APIProviders {
		secretKey := settingsKeyPrefix + string(id)
		if val, ok := kv[secretKey]; ok {
			p.APIKey = strings.TrimSpace(val)
		} else if id == APIOpenAICompat && strings.TrimSpace(kv["llm_api_key"]) != "" {
			p.APIKey = strings.TrimSpace(kv["llm_api_key"])
		}
		p.HasAPIKey = p.APIKey != ""
		p.APIKeyHint = maskSecret(p.APIKey)
		out.APIProviders[id] = p
	}

	return out, nil
}

// View returns sanitized settings safe to send to Admin UI plus provider catalogs and CLI probes.
func (s *ConfigStore) View(ctx context.Context) (SettingsPayload, error) {
	cfg, err := s.Load(ctx)
	if err != nil {
		return SettingsPayload{}, err
	}
	sanitized := cfg
	sanitized.APIProviders = make(map[APIProviderID]APIProviderConfig, len(cfg.APIProviders))
	for id, p := range cfg.APIProviders {
		p.APIKey = "" // never send plaintext API keys over HTTP GET
		sanitized.APIProviders[id] = p
	}

	compat := cfg.APIProviders[APIOpenAICompat]
	probed, _ := s.LoadProbedCatalogs(ctx)
	return SettingsPayload{
		StoredConfig:     sanitized,
		LegacyCompatible: compat.BaseURL != "" && compat.Model != "",
		Ready:            IsConfigured(cfg),
		APICatalog:       APIProviderCatalog,
		ACPCatalog:       ACPProviderCatalog,
		CLIProbes:        ProbeLocalCLIs(cfg.ACPProviders),
		ProbedCatalogs:   probed,
	}, nil
}

// Update validates and saves partial configuration updates into system_settings.
func (s *ConfigStore) Update(ctx context.Context, upd SettingsUpdate) (SettingsPayload, error) {
	cur, err := s.Load(ctx)
	if err != nil {
		return SettingsPayload{}, err
	}

	if upd.ActiveSection != nil {
		if *upd.ActiveSection != SectionAPI && *upd.ActiveSection != SectionACP {
			return SettingsPayload{}, errValidation("active_section must be api or acp")
		}
		cur.ActiveSection = *upd.ActiveSection
	}
	if upd.ActiveAPIProvider != nil {
		if _, ok := cur.APIProviders[*upd.ActiveAPIProvider]; !ok {
			return SettingsPayload{}, errValidation("unknown active_api_provider")
		}
		cur.ActiveAPIProvider = *upd.ActiveAPIProvider
	}
	if upd.ActiveACPProvider != nil {
		if _, ok := cur.ACPProviders[*upd.ActiveACPProvider]; !ok {
			return SettingsPayload{}, errValidation("unknown active_acp_provider")
		}
		cur.ActiveACPProvider = *upd.ActiveACPProvider
	}
	if upd.ReasoningEffort != nil {
		eff := strings.ToLower(strings.TrimSpace(*upd.ReasoningEffort))
		switch eff {
		case "", "none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra", "persistent":
			cur.ReasoningEffort = eff
		default:
			return SettingsPayload{}, errValidation("reasoning_effort must be none, minimal, low, medium, high, xhigh, max, ultra, or persistent")
		}
	}
	if upd.TimeoutSeconds != nil {
		if *upd.TimeoutSeconds < 10 || *upd.TimeoutSeconds > 600 {
			return SettingsPayload{}, errValidation("timeout_seconds must be between 10 and 600")
		}
		cur.TimeoutSeconds = *upd.TimeoutSeconds
	}

	now := time.Now().UTC().Format(time.RFC3339)

	for id, patch := range upd.APIProviders {
		entry, ok := cur.APIProviders[id]
		if !ok {
			continue
		}
		if patch.Enabled != nil {
			entry.Enabled = *patch.Enabled
		}
		if patch.BaseURL != nil {
			bu := strings.TrimRight(strings.TrimSpace(*patch.BaseURL), "/")
			if bu != "" {
				parsed, pErr := url.Parse(bu)
				if pErr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
					return SettingsPayload{}, errValidation("base_url for " + string(id) + " must be a valid http:// or https:// URL")
				}
			}
			entry.BaseURL = bu
		}
		if patch.Model != nil {
			entry.Model = strings.TrimSpace(*patch.Model)
		}
		if patch.ClearAPIKey {
			entry.APIKey = ""
			if err := s.upsertSetting(ctx, settingsKeyPrefix+string(id), "", now); err != nil {
				return SettingsPayload{}, err
			}
			if id == APIOpenAICompat {
				_ = s.upsertSetting(ctx, "llm_api_key", "", now)
			}
		} else if patch.APIKey != nil && strings.TrimSpace(*patch.APIKey) != "" {
			val := strings.TrimSpace(*patch.APIKey)
			entry.APIKey = val
			if err := s.upsertSetting(ctx, settingsKeyPrefix+string(id), val, now); err != nil {
				return SettingsPayload{}, err
			}
			if id == APIOpenAICompat {
				_ = s.upsertSetting(ctx, "llm_api_key", val, now)
			}
		}
		entry.HasAPIKey = entry.APIKey != ""
		entry.APIKeyHint = maskSecret(entry.APIKey)
		cur.APIProviders[id] = entry
	}

	for id, patch := range upd.ACPProviders {
		entry, ok := cur.ACPProviders[id]
		if !ok {
			continue
		}
		entry.Enabled = patch.Enabled
		if patch.BindingMode != "" {
			entry.BindingMode = patch.BindingMode
		}
		if strings.TrimSpace(patch.Command) != "" {
			entry.Command = strings.TrimSpace(patch.Command)
		}
		if patch.Args != nil {
			cleanedArgs := make([]string, 0, len(patch.Args))
			for _, a := range patch.Args {
				if trimmed := strings.TrimSpace(a); trimmed != "" {
					cleanedArgs = append(cleanedArgs, trimmed)
				}
			}
			entry.Args = cleanedArgs
		}
		entry.Model = strings.TrimSpace(patch.Model)
		entry.EnvHome = strings.TrimSpace(patch.EnvHome)
		entry.ForceImageBlocks = patch.ForceImageBlocks
		cur.ACPProviders[id] = entry
	}

	// Keep legacy keys synced with openai_compat for zero-downtime compatibility.
	if compat, ok := cur.APIProviders[APIOpenAICompat]; ok {
		_ = s.upsertSetting(ctx, "llm_base_url", compat.BaseURL, now)
		_ = s.upsertSetting(ctx, "llm_model", compat.Model, now)
	}

	// Strip API keys before serializing ai_config JSON blob so secrets stay isolated in ai_api_key_*.
	forPersist := cur
	forPersist.APIProviders = make(map[APIProviderID]APIProviderConfig, len(cur.APIProviders))
	for id, p := range cur.APIProviders {
		p.APIKey = ""
		p.APIKeyHint = ""
		forPersist.APIProviders[id] = p
	}
	rawJSON, err := json.Marshal(forPersist)
	if err != nil {
		return SettingsPayload{}, err
	}
	if err := s.upsertSetting(ctx, settingsKeyAIConfig, string(rawJSON), now); err != nil {
		return SettingsPayload{}, err
	}

	return s.View(ctx)
}

// UpdateLegacyCompat applies flat legacy {llm_base_url, llm_api_key, llm_model} updates cleanly.
func (s *ConfigStore) UpdateLegacyCompat(ctx context.Context, raw map[string]string) error {
	compatPatch := APIProviderUpdate{}
	if v, ok := raw["llm_base_url"]; ok {
		compatPatch.BaseURL = &v
	}
	if v, ok := raw["llm_model"]; ok {
		compatPatch.Model = &v
	}
	if v, ok := raw["llm_api_key"]; ok && strings.TrimSpace(v) != "" {
		compatPatch.APIKey = &v
	}
	enabled := true
	compatPatch.Enabled = &enabled
	section := SectionAPI
	provider := APIOpenAICompat
	_, err := s.Update(ctx, SettingsUpdate{
		ActiveSection:     &section,
		ActiveAPIProvider: &provider,
		APIProviders:      map[APIProviderID]APIProviderUpdate{APIOpenAICompat: compatPatch},
	})
	return err
}

// SaveProbedCatalog persists the latest non-secret dynamically probed model catalog for one CLI provider.
func (s *ConfigStore) SaveProbedCatalog(ctx context.Context, cat ProbedModelCatalog) error {
	if cat.Provider == "" {
		return nil
	}
	raw, err := json.Marshal(cat)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	return s.upsertSetting(ctx, settingsKeyProbedPrefix+string(cat.Provider), string(raw), now)
}

// LoadProbedCatalogs returns previously cached model catalogs keyed by ACP provider ID.
func (s *ConfigStore) LoadProbedCatalogs(ctx context.Context) (map[ACPProviderID]ProbedModelCatalog, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT key, value FROM system_settings WHERE key LIKE ?`, settingsKeyProbedPrefix+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[ACPProviderID]ProbedModelCatalog)
	for rows.Next() {
		var k, v string
		if scanErr := rows.Scan(&k, &v); scanErr != nil {
			continue
		}
		var cat ProbedModelCatalog
		if jsonErr := json.Unmarshal([]byte(v), &cat); jsonErr != nil || cat.Provider == "" {
			continue
		}
		out[cat.Provider] = cat
	}
	return out, rows.Err()
}

func (s *ConfigStore) upsertSetting(ctx context.Context, key, value, now string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO system_settings (key, value, updated_at)
		VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at
	`, key, value, now)
	return err
}

// IsConfigured reports whether the currently selected section+provider is ready to handle requests.
func IsConfigured(cfg StoredConfig) bool {
	if cfg.ActiveSection == SectionACP {
		p, ok := cfg.ACPProviders[cfg.ActiveACPProvider]
		return ok && p.Enabled && strings.TrimSpace(p.Command) != ""
	}
	p, ok := cfg.APIProviders[cfg.ActiveAPIProvider]
	if !ok || !p.Enabled || strings.TrimSpace(p.Model) == "" || strings.TrimSpace(p.BaseURL) == "" {
		return false
	}
	meta := findAPIMeta(cfg.ActiveAPIProvider)
	if meta != nil && !meta.KeyOptional && strings.TrimSpace(p.APIKey) == "" {
		return false
	}
	return true
}

func findAPIMeta(id APIProviderID) *APIProviderMeta {
	for i := range APIProviderCatalog {
		if APIProviderCatalog[i].ID == id {
			return &APIProviderCatalog[i]
		}
	}
	return nil
}

// ProbeLocalCLIs checks PATH and ~/.local/bin for each Section 2 CLI command without executing prompts.
func ProbeLocalCLIs(configs map[ACPProviderID]ACPProviderConfig) []LocalCLIProbe {
	out := make([]LocalCLIProbe, 0, len(ACPProviderCatalog))
	for _, meta := range ACPProviderCatalog {
		cmdName := ""
		if cfg, ok := configs[meta.ID]; ok && strings.TrimSpace(cfg.Command) != "" {
			cmdName = strings.TrimSpace(cfg.Command)
		} else if len(meta.Modes) > 0 {
			cmdName = meta.Modes[0].DefaultCommand
		}
		probe := LocalCLIProbe{ID: meta.ID, Command: cmdName}
		if resolved := resolveExecutable(cmdName); resolved != "" {
			probe.Installed = true
			probe.ResolvedPath = resolved
			probe.Version = readQuickVersion(resolved)
		}
		out = append(out, probe)
	}
	return out
}

func resolveExecutable(command string) string {
	command = strings.TrimSpace(command)
	if command == "" {
		return ""
	}
	if p, err := exec.LookPath(command); err == nil {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	for _, dir := range []string{filepath.Join(home, ".local", "bin"), filepath.Join(home, "bin")} {
		cand := filepath.Join(dir, filepath.Base(command))
		if info, statErr := os.Stat(cand); statErr == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return cand
		}
	}
	return ""
}

func readQuickVersion(binPath string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, binPath, "--version").CombinedOutput()
	if err != nil {
		return ""
	}
	line := strings.Split(strings.TrimSpace(string(out)), "\n")[0]
	if len(line) > 64 {
		line = line[:64]
	}
	return strings.TrimSpace(line)
}

func maskSecret(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if len(s) <= 8 {
		return "••••••••"
	}
	return s[:4] + "••••" + s[len(s)-4:]
}

// ValidationError marks invalid user-submitted configuration settings (HTTP 400).
type ValidationError struct {
	msg string
}

func (e ValidationError) Error() string { return e.msg }

func errValidation(msg string) error { return ValidationError{msg: msg} }
