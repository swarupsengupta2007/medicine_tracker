export type Role = 'admin' | 'member' | 'viewer';

export interface User {
  id: number;
  username: string;
  display_name: string;
  role: Role;
  is_active: boolean;
  created_at: string;
}

export interface PasskeyInfo {
  id: number;
  label: string;
  created_at: string;
  last_used_at?: string;
}

export interface InviteSummary {
  id: number;
  role: Role;
  expires_at: string;
  used_at?: string;
  created_at: string;
  used_by?: string;
}

export interface Category {
  id: number;
  name: string;
  slug: string;
  icon: string;
  color: string;
  sort_order: number;
}

export interface Location {
  id: number;
  name: string;
  description: string;
}

export interface IngredientInput {
  name: string;
  strength: string;
}

export interface BatchView {
  id: number;
  product_id: number;
  brand_name: string;
  dosage_form: string;
  barcode?: string;
  location_id: number;
  location_name: string;
  sub_note?: string;
  batch_number?: string;
  expiry_ym: string;
  expiry_display: string;
  expiry_state: 'expired' | 'critical' | 'soon' | 'ok';
  quantity: number;
  initial_quantity: number;
  unit: string;
  status: 'active' | 'archived' | 'disposed';
  is_earliest_fefo: boolean;
  created_at: string;
}

export interface CompositionGroup {
  id: number;
  category_id: number;
  category_name?: string;
  canonical_key: string;
  display_name: string;
  dosage_form: string;
  low_stock_threshold?: number;
  low_stock_unit?: string;
  notes?: string;
  total_quantity: number;
  is_low_stock: boolean;
  batches: BatchView[];
}

export interface CategoryGroup {
  category: Category;
  groups: CompositionGroup[];
}

export interface LookupSuggestion {
  source: 'household' | 'catalog' | 'llm';
  product_id?: number;
  brand_name: string;
  dosage_form?: string;
  default_unit?: string;
  suggested_category?: string;
  composition_raw?: string;
  ingredients: IngredientInput[];
  canonical_key?: string;
  display_name?: string;
  barcode?: string;
}

export interface LookupResponse {
  query: string;
  gs1: {
    raw: string;
    barcode?: string;
    expiry_ym?: string;
    batch_number?: string;
    is_gs1: boolean;
  };
  suggestions: LookupSuggestion[];
  llm_ready: boolean;
}

export interface DashboardResponse {
  summary: {
    total_active_batches: number;
    expired_count: number;
    expiring_soon_count: number;
    low_stock_count: number;
  };
  expiring_batches: Array<{
    id: number;
    brand_name: string;
    composition: string;
    category_name: string;
    location_name: string;
    sub_note?: string;
    expiry_ym: string;
    expiry_display: string;
    expiry_state: string;
    quantity: number;
    unit: string;
  }>;
  low_stock_groups: Array<{
    group_id: number;
    display_name: string;
    category_name: string;
    threshold: number;
    total_quantity: number;
    unit: string;
  }>;
}

export interface NotificationChannel {
  id: number;
  channel_type: string;
  label: string;
  target_url: string;
  digest_frequency: 'daily' | 'weekly' | 'disabled';
  lead_days_csv: string;
  notify_low_stock: boolean;
  is_enabled: boolean;
}

export interface ActivityEntry {
  id: number;
  action: 'add' | 'consume' | 'restock' | 'edit' | 'dispose';
  delta_quantity: number;
  details: string;
  created_at: string;
  user_name: string;
  brand_name: string;
}

export type AISection = 'api' | 'acp';

export type APIProviderID =
  | 'openai'
  | 'anthropic'
  | 'gemini'
  | 'xai'
  | 'meta_muse'
  | 'openrouter'
  | 'openai_compat';

export type ACPProviderID =
  | 'codex'
  | 'claude_code'
  | 'grok'
  | 'antigravity'
  | 'opencode';

export type BindingMode =
  | 'codex_app_server'
  | 'codex_exec'
  | 'acp'
  | 'claude_stream_json';

export interface APIProviderMeta {
  id: APIProviderID;
  label: string;
  description: string;
  default_base_url: string;
  default_model: string;
  suggested_models: string[];
  requires_base_url: boolean;
  key_optional: boolean;
  supports_pdf: boolean;
}

export interface ACPBindingModeOption {
  id: BindingMode;
  label: string;
  default_command: string;
  default_args: string[];
}

export interface ACPProviderMeta {
  id: ACPProviderID;
  label: string;
  description: string;
  default_mode: BindingMode;
  modes: ACPBindingModeOption[];
  default_force_image: boolean;
}

export interface APIProviderConfig {
  id: APIProviderID;
  enabled: boolean;
  base_url: string;
  model: string;
  has_api_key: boolean;
  api_key_hint?: string;
}

export interface ACPProviderConfig {
  id: ACPProviderID;
  enabled: boolean;
  binding_mode: BindingMode;
  command: string;
  args: string[];
  model: string;
  env_home?: string;
  force_image_blocks: boolean;
}

export interface LocalCLIProbe {
  id: ACPProviderID;
  command: string;
  installed: boolean;
  resolved_path?: string;
  version?: string;
}

export interface ProbedModel {
  id: string;
  display_name: string;
  description?: string;
  is_default?: boolean;
  hidden?: boolean;
  supports_image: boolean;
  input_modalities?: string[];
  default_reasoning_effort?: string;
  supported_efforts?: string[];
  upgrade_model?: string;
}

export interface ProbedModelCatalog {
  provider: ACPProviderID;
  probed_at?: string;
  account_info?: string;
  user_agent?: string;
  models: ProbedModel[];
}

export interface ProbeModelsRequest {
  section: AISection;
  provider: string;
  binding_mode?: BindingMode;
  command?: string;
  args?: string[];
  env_home?: string;
}

export interface AISettingsPayload {
  active_section: AISection;
  active_api_provider: APIProviderID;
  active_acp_provider: ACPProviderID;
  reasoning_effort: string;
  timeout_seconds: number;
  api_providers: Record<APIProviderID, APIProviderConfig>;
  acp_providers: Record<ACPProviderID, ACPProviderConfig>;
  legacy_compatible: boolean;
  ready: boolean;
  api_catalog: APIProviderMeta[];
  acp_catalog: ACPProviderMeta[];
  cli_probes: LocalCLIProbe[];
  probed_catalogs?: Partial<Record<ACPProviderID, ProbedModelCatalog>>;
}

export interface APIProviderUpdate {
  enabled?: boolean;
  base_url?: string;
  model?: string;
  api_key?: string;
  clear_api_key?: boolean;
}

export interface AISettingsUpdate {
  active_section?: AISection;
  active_api_provider?: APIProviderID;
  active_acp_provider?: ACPProviderID;
  reasoning_effort?: string;
  timeout_seconds?: number;
  api_providers?: Partial<Record<APIProviderID, APIProviderUpdate>>;
  acp_providers?: Partial<Record<ACPProviderID, ACPProviderConfig>>;
}

export interface AITestOutcome {
  ok: boolean;
  section: AISection;
  provider: string;
  model?: string;
  detail: string;
  latency_ms: number;
  account_info?: string;
  probed_at?: string;
  user_agent?: string;
  models?: ProbedModel[];
}

export interface ImageExtractionResult {
  section: AISection;
  provider: string;
  model?: string;
  brand_name: string;
  manufacturer?: string;
  dosage_form?: string;
  default_unit?: string;
  pack_size?: number;
  remaining_quantity?: number | null;
  suggested_category?: string;
  expiry?: string;
  batch_number?: string;
  barcode?: string;
  ingredients: IngredientInput[];
  notes?: string;
  confidence?: string;
  canonical_key?: string;
  display_name?: string;
  catalog_matched?: boolean;
}
