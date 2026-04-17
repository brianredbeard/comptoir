const BASE = '/api/v1';

export interface PromptTemplate {
  id: string;
  name: string;
  content: string;
  version: number;
  tags: string[];
  created_at: string;
}

export const promptsApi = {
  list: (workspaceId?: string) => {
    const q = workspaceId ? `?workspace_id=${workspaceId}` : '';
    return fetch(`${BASE}/prompts${q}`, { credentials: 'include' })
      .then(r => r.json())
      .then(r => (r.prompts ?? []) as PromptTemplate[]);
  },

  create: (data: { name: string; content: string; workspace_id?: string; tags?: string[] }) =>
    fetch(`${BASE}/prompts`, {
      method: 'POST', credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data),
    }).then(r => r.json()),

  delete: (id: string) =>
    fetch(`${BASE}/prompts/${id}`, { method: 'DELETE', credentials: 'include' }),
};
