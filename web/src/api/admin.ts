const BASE_URL = '/api/v1';

export interface Provider {
  id: string;
  name: string;
  type: string;
  endpoint_url: string;
  is_enabled: boolean;
  created_at: string;
}

export interface AdminUser {
  id: string;
  email: string;
  display_name: string;
  status: string;
  created_at: string;
  last_login_at: string | null;
}

export interface AuditEvent {
  timestamp: string;
  actor_id: string;
  actor_type: string;
  action: string;
  resource_type: string;
  resource_id: string;
  detail: Record<string, unknown>;
  trace_id: string;
}

export interface ProviderModel {
  id: string;
  provider_id: string;
  model_id: string;
  display_name: string;
  is_enabled: boolean;
  max_context_tokens?: number;
  cost_per_input_token?: number;
  cost_per_output_token?: number;
  created_at: string;
}

export interface UpdateProviderRequest {
  name: string;
  endpoint_url: string;
  auth_method: string;
  config?: Record<string, unknown>;
  credentials?: Record<string, string>;
}

export interface UpdateModelRequest {
  display_name: string;
  max_context_tokens?: number;
  is_enabled: boolean;
  cost_per_input_token?: string;
  cost_per_output_token?: string;
}

async function adminRequest<T>(path: string, options?: RequestInit): Promise<T> {
  const resp = await fetch(`${BASE_URL}/admin${path}`, {
    ...options,
    credentials: 'include',
    headers: { 'Content-Type': 'application/json', ...options?.headers },
  });
  if (!resp.ok) {
    const err = await resp.json().catch(() => ({ error: { message: resp.statusText } }));
    throw new Error(err.error?.message || resp.statusText);
  }
  return resp.json();
}

export interface CreateProviderFullRequest {
  name: string;
  type: string;
  endpoint_url?: string;
  auth_method?: string;
  credentials: Record<string, string>;
  default_max_context_tokens: number;
  models: { model_id: string; display_name: string; is_enabled: boolean; max_context_tokens?: number; cost_per_input_token?: string; cost_per_output_token?: string }[];
}

export interface TestProviderResponse {
  success: boolean;
  models?: { id: string; name: string }[];
  error?: string;
}

export const adminApi = {
  listProviders: () =>
    adminRequest<{ providers: Provider[] | null }>('/providers').then(r => r.providers ?? []),

  createProvider: (data: Partial<Provider>) =>
    adminRequest<Provider>('/providers', { method: 'POST', body: JSON.stringify(data) }),

  updateProvider: (id: string, data: Partial<Provider>) =>
    adminRequest<Provider>(`/providers/${id}`, { method: 'PUT', body: JSON.stringify(data) }),

  updateProviderFull: (id: string, data: UpdateProviderRequest) =>
    adminRequest<Provider>(`/providers/${id}`, { method: 'PUT', body: JSON.stringify(data) }),

  createProviderFull: (data: CreateProviderFullRequest) =>
    adminRequest<Provider>('/providers', { method: 'POST', body: JSON.stringify(data) }),

  testProvider: (type: string, credentials: Record<string, string>) =>
    adminRequest<TestProviderResponse>('/providers/test', {
      method: 'POST',
      body: JSON.stringify({ type, credentials }),
    }),

  refreshModels: (id: string) =>
    adminRequest<{ added: number; total_models: number }>(`/providers/${id}/refresh`, { method: 'POST' }),

  setProviderEnabled: (id: string, enabled: boolean) =>
    adminRequest<{ enabled: boolean }>(`/providers/${id}/enabled`, {
      method: 'PUT',
      body: JSON.stringify({ enabled }),
    }),

  deleteProvider: (id: string) =>
    fetch(`${BASE_URL}/admin/providers/${id}`, { method: 'DELETE', credentials: 'include' }),

  listProviderModels: (id: string) =>
    adminRequest<{ models: ProviderModel[] | null }>(`/providers/${id}/models`).then(r => r.models ?? []),

  updateModel: (providerId: string, modelId: string, data: UpdateModelRequest) =>
    adminRequest<{ status: string }>(`/providers/${providerId}/models/${modelId}`, {
      method: 'PUT',
      body: JSON.stringify(data),
    }),

  listUsers: () =>
    adminRequest<{ users: AdminUser[] | null }>('/users').then(r => r.users ?? []),

  updateUserStatus: (id: string, action: 'suspend' | 'activate') =>
    fetch(`${BASE_URL}/admin/users/${id}/${action}`, { method: 'POST', credentials: 'include' }),

  deleteUser: (id: string) =>
    fetch(`${BASE_URL}/admin/users/${id}`, { method: 'DELETE', credentials: 'include' }),

  queryAudit: (params?: Record<string, string>) => {
    const query = params ? '?' + new URLSearchParams(params).toString() : '';
    return adminRequest<{ events: AuditEvent[] | null }>(`/audit${query}`).then(r => r.events ?? []);
  },
};

// Moderation API
export function listFlags(status: string = 'pending') {
  return adminRequest<{ flags: any[] }>(`/moderation?status=${status}`);
}

export function resolveFlag(id: string, status: string, note?: string) {
  return adminRequest(`/moderation/${id}`, {
    method: 'PATCH',
    body: JSON.stringify({ status, note }),
  });
}
