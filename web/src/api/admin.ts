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

export const adminApi = {
  listProviders: () =>
    adminRequest<{ providers: Provider[] | null }>('/providers').then(r => r.providers ?? []),

  createProvider: (data: Partial<Provider>) =>
    adminRequest<Provider>('/providers', { method: 'POST', body: JSON.stringify(data) }),

  updateProvider: (id: string, data: Partial<Provider>) =>
    adminRequest<Provider>(`/providers/${id}`, { method: 'PUT', body: JSON.stringify(data) }),

  deleteProvider: (id: string) =>
    fetch(`${BASE_URL}/admin/providers/${id}`, { method: 'DELETE', credentials: 'include' }),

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
