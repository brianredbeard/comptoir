const BASE = '/api/v1';

export interface Workspace {
  id: string;
  name: string;
  description: string;
  created_at: string;
}

export const workspacesApi = {
  list: () =>
    fetch(`${BASE}/workspaces`, { credentials: 'include' })
      .then(r => r.json())
      .then(r => (r.workspaces ?? []) as Workspace[]),

  create: (data: { name: string; description?: string }) =>
    fetch(`${BASE}/workspaces`, {
      method: 'POST', credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data),
    }).then(r => r.json()),
};
