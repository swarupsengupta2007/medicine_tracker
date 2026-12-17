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
