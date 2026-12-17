import type {
  PublicKeyCredentialCreationOptionsJSON,
  PublicKeyCredentialRequestOptionsJSON,
} from '@simplewebauthn/browser';
import type {
  ActivityEntry,
  AISection,
  AISettingsPayload,
  AISettingsUpdate,
  AITestOutcome,
  Category,
  CategoryGroup,
  DashboardResponse,
  ImageExtractionResult,
  IngredientInput,
  InviteSummary,
  Location,
  LookupResponse,
  LookupSuggestion,
  NotificationChannel,
  PasskeyInfo,
  ProbeModelsRequest,
  Role,
  User,
} from '../types/api';

class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const isFormData = init?.body instanceof FormData;
  const headers: HeadersInit = isFormData
    ? { ...(init?.headers ?? {}) }
    : { 'Content-Type': 'application/json', ...(init?.headers ?? {}) };

  const res = await fetch(`/api/v1${path}`, {
    credentials: 'include',
    ...init,
    headers,
  });

  if (!res.ok) {
    let msg = `HTTP ${res.status}`;
    try {
      const errBody = (await res.json()) as { error?: string };
      if (errBody.error) msg = errBody.error;
    } catch {
      // ignore non-JSON error bodies
    }
    throw new ApiError(res.status, msg);
  }
  return (await res.json()) as T;
}

export const api = {
  setupStatus: () => request<{ needs_setup: boolean }>('/setup/status'),
  setup: (body: { username: string; display_name: string; password: string }) =>
    request<User>('/setup', { method: 'POST', body: JSON.stringify(body) }),
  login: (body: { username: string; password: string }) =>
    request<User>('/auth/login', { method: 'POST', body: JSON.stringify(body) }),
  logout: () => request<{ ok: boolean }>('/auth/logout', { method: 'POST' }),
  me: () => request<User>('/auth/me'),

  // Passkeys (WebAuthn)
  myPasskeys: () => request<{ passkeys: PasskeyInfo[] }>('/me/passkeys'),
  deletePasskey: (id: number) => request<{ ok: boolean }>(`/me/passkeys/${id}`, { method: 'DELETE' }),
  passkeyRegisterBegin: () =>
    request<PublicKeyCredentialCreationOptionsJSON>('/auth/passkeys/register/begin', { method: 'POST' }),
  passkeyRegisterFinish: (label: string, body: unknown) =>
    request<PasskeyInfo>(`/auth/passkeys/register/finish?label=${encodeURIComponent(label)}`, {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  passkeyLoginBegin: (username?: string) =>
    request<PublicKeyCredentialRequestOptionsJSON>('/auth/passkeys/login/begin', {
      method: 'POST',
      body: JSON.stringify({ username: username ?? '' }),
    }),
  passkeyLoginFinish: (body: unknown) =>
    request<User>('/auth/passkeys/login/finish', {
      method: 'POST',
      body: JSON.stringify(body),
    }),

  // Users & Invites
  users: () => request<{ users: User[] }>('/users'),
  createUser: (body: { username: string; display_name: string; password: string; role: Role }) =>
    request<User>('/users', { method: 'POST', body: JSON.stringify(body) }),
  updateUser: (
    id: number,
    body: { role?: Role; is_active?: boolean; display_name?: string; password?: string },
  ) => request<{ ok: boolean }>(`/users/${id}`, { method: 'PATCH', body: JSON.stringify(body) }),
  invites: () => request<{ invites: InviteSummary[] }>('/invites'),
  createInvite: (body: { role: Role; expires_hours?: number }) =>
    request<{ id: number; token: string; role: Role; expires_at: string }>('/invites', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  checkInvite: (token: string) =>
    request<{ valid: boolean; role: Role; expires_at: string }>(`/invites/${encodeURIComponent(token)}`),
  acceptInvite: (body: { token: string; username: string; display_name: string; password: string }) =>
    request<User>('/invites/accept', { method: 'POST', body: JSON.stringify(body) }),

  dashboard: () => request<DashboardResponse>('/dashboard'),
  inventory: (params?: { q?: string; category_id?: number; location_id?: number; status?: string }) => {
    const qs = new URLSearchParams();
    if (params?.q) qs.set('q', params.q);
    if (params?.category_id) qs.set('category_id', String(params.category_id));
    if (params?.location_id) qs.set('location_id', String(params.location_id));
    if (params?.status) qs.set('status', params.status);
    const suffix = qs.toString() ? `?${qs.toString()}` : '';
    return request<{ categories: CategoryGroup[] }>(`/inventory${suffix}`);
  },
  categories: () => request<{ categories: Category[] }>('/categories'),
  createCategory: (body: { name: string; color?: string; icon?: string; sort_order?: number }) =>
    request<Category>('/categories', { method: 'POST', body: JSON.stringify(body) }),
  updateCategory: (
    id: number,
    body: { name?: string; color?: string; icon?: string; sort_order?: number },
  ) => request<{ ok: boolean }>(`/categories/${id}`, { method: 'PATCH', body: JSON.stringify(body) }),
  deleteCategory: (id: number) =>
    request<{ ok: boolean }>(`/categories/${id}`, { method: 'DELETE' }),
  locations: () => request<{ locations: Location[] }>('/locations'),
  createLocation: (body: { name: string; description?: string }) =>
    request<Location>('/locations', { method: 'POST', body: JSON.stringify(body) }),
  updateLocation: (id: number, body: { name?: string; description?: string }) =>
    request<{ ok: boolean }>(`/locations/${id}`, { method: 'PATCH', body: JSON.stringify(body) }),
  deleteLocation: (id: number) =>
    request<{ ok: boolean }>(`/locations/${id}`, { method: 'DELETE' }),
  mergeLocations: (from_location_id: number, to_location_id: number) =>
    request<{ ok: boolean }>('/locations/merge', {
      method: 'POST',
      body: JSON.stringify({ from_location_id, to_location_id }),
    }),

  lookup: (q: string, barcode = '') => {
    const qs = new URLSearchParams();
    if (q) qs.set('q', q);
    if (barcode) qs.set('barcode', barcode);
    return request<LookupResponse>(`/lookup?${qs.toString()}`);
  },
  lookupLLM: (query: string) =>
    request<LookupSuggestion>('/lookup/llm', { method: 'POST', body: JSON.stringify({ query }) }),
  lookupImage: (formData: FormData) =>
    request<ImageExtractionResult>('/lookup/image', { method: 'POST', body: formData }),

  createBatch: (body: {
    brand_name: string;
    ingredients: IngredientInput[];
    category_id: number;
    dosage_form: string;
    barcode?: string;
    location_id: number;
    sub_note?: string;
    batch_number?: string;
    expiry: string;
    quantity: number;
    unit: string;
    low_stock_threshold?: number;
    source?: string;
  }) => request<{ batch_id: number }>('/batches', { method: 'POST', body: JSON.stringify(body) }),

  updateBatch: (
    id: number,
    body: {
      location_id?: number;
      sub_note?: string;
      expiry?: string;
      quantity?: number;
      unit?: string;
    },
  ) => request<{ batch_id: number; ok: boolean }>(`/batches/${id}`, { method: 'PATCH', body: JSON.stringify(body) }),

  consumeBatch: (id: number, amount = 1) =>
    request<{ batch_id: number; quantity: number; status: string }>(`/batches/${id}/consume`, {
      method: 'POST',
      body: JSON.stringify({ amount }),
    }),

  restockBatch: (
    id: number,
    body: { expiry: string; quantity?: number; location_id?: number; sub_note?: string },
  ) =>
    request<{ batch_id: number }>(`/batches/${id}/restock`, {
      method: 'POST',
      body: JSON.stringify(body),
    }),

  disposeBatch: (id: number) =>
    request<{ batch_id: number; status: string }>(`/batches/${id}/dispose`, { method: 'POST' }),

  updateGroup: (
    id: number,
    body: {
      category_id?: number;
      low_stock_threshold?: number;
      clear_low_stock?: boolean;
      low_stock_unit?: string;
      notes?: string;
    },
  ) => request<{ ok: boolean }>(`/groups/${id}`, { method: 'PATCH', body: JSON.stringify(body) }),

  activity: () => request<{ activity: ActivityEntry[] }>('/activity'),

  myNotifications: () => request<{ channels: NotificationChannel[] }>('/me/notifications'),
  createNotification: (body: {
    channel_type: string;
    label: string;
    target_url: string;
    digest_frequency: string;
    lead_days_csv: string;
    notify_low_stock: boolean;
  }) => request<{ id: number }>('/me/notifications', { method: 'POST', body: JSON.stringify(body) }),
  updateNotification: (
    id: number,
    body: {
      label?: string;
      target_url?: string;
      digest_frequency?: 'daily' | 'weekly' | 'disabled';
      lead_days_csv?: string;
      notify_low_stock?: boolean;
      is_enabled?: boolean;
    },
  ) =>
    request<{ ok: boolean }>(`/me/notifications/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(body),
    }),
  deleteNotification: (id: number) =>
    request<{ ok: boolean }>(`/me/notifications/${id}`, { method: 'DELETE' }),
  testNotification: (id: number) =>
    request<{ ok: boolean }>(`/me/notifications/${id}/test`, { method: 'POST' }),

  catalogStats: () => request<{ count: number }>('/admin/catalog/stats'),
  importCatalogCSV: (formData: FormData) =>
    request<{ imported: number; skipped: number }>('/admin/catalog/import', {
      method: 'POST',
      body: formData,
    }),
  mergeExportCatalogCSV: async (file?: File | null, overrides?: Record<string, string>) => {
    const fd = new FormData();
    if (file) fd.append('file', file);
    if (overrides) {
      for (const [k, v] of Object.entries(overrides)) {
        if (v.trim()) fd.append(k, v.trim());
      }
    }
    const res = await fetch('/api/v1/admin/catalog/export', {
      method: 'POST',
      credentials: 'include',
      body: fd,
    });
    if (!res.ok) {
      let msg = `HTTP ${res.status}`;
      try {
        const errBody = (await res.json()) as { error?: string };
        if (errBody.error) msg = errBody.error;
      } catch {
        // ignore non-JSON error
      }
      throw new ApiError(res.status, msg);
    }
    const blob = await res.blob();
    const total = Number(res.headers.get('X-Export-Total') ?? '0');
    const appended = Number(res.headers.get('X-Export-Appended') ?? '0');
    const disposition = res.headers.get('Content-Disposition') ?? '';
    const match = disposition.match(/filename="([^"]+)"/);
    const filename = match?.[1] ?? (file ? `merged-${file.name}` : 'medtracker-catalog.csv');
    return { blob, filename, total, appended };
  },
  clearCatalog: () => request<{ ok: boolean }>('/admin/catalog', { method: 'DELETE' }),

  adminSettings: () => request<Record<string, string>>('/admin/settings'),
  updateAdminSettings: (body: Record<string, string>) =>
    request<{ ok: boolean }>('/admin/settings', { method: 'PATCH', body: JSON.stringify(body) }),
  aiSettings: () => request<AISettingsPayload>('/admin/ai/settings'),
  updateAISettings: (body: AISettingsUpdate) =>
    request<AISettingsPayload>('/admin/ai/settings', { method: 'PATCH', body: JSON.stringify(body) }),
  testAIProvider: (section: AISection, provider: string) =>
    request<AITestOutcome>('/admin/ai/test', {
      method: 'POST',
      body: JSON.stringify({ section, provider }),
    }),
  probeAIModels: (body: ProbeModelsRequest) =>
    request<AITestOutcome>('/admin/ai/models', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
};
