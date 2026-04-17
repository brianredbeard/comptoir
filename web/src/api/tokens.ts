const BASE = '/api/v1';

export interface PAT {
  id: string;
  name: string;
  scopes: string[];
  expires_at: string | null;
  last_used_at: string | null;
  created_at: string;
  token?: string; // only on create response
}

export const tokensApi = {
  list: () =>
    fetch(`${BASE}/auth/tokens`, { credentials: 'include' })
      .then(r => r.json())
      .then(r => (r.tokens ?? []) as PAT[]),

  create: (data: { name: string; scopes: string[]; expires_in_days?: number }) =>
    fetch(`${BASE}/auth/tokens`, {
      method: 'POST', credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data),
    }).then(r => r.json()) as Promise<PAT>,

  revoke: (id: string) =>
    fetch(`${BASE}/auth/tokens/${id}`, { method: 'DELETE', credentials: 'include' }),
};
