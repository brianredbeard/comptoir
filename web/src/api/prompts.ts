const BASE = '/api/v1';

export interface PromptVariable {
  name: string;
  type: 'text' | 'textarea' | 'select' | 'number' | 'date';
  options?: string[];
  default?: string;
  required?: boolean;
}

export interface PromptTemplate {
  id: string;
  workspace_id?: string;
  name: string;
  command?: string;
  content: string;
  version: number;
  variables: PromptVariable[];
  is_enabled: boolean;
  tags: string[];
  created_by?: string;
  created_at: string;
}

export const promptsApi = {
  list: (workspaceId?: string) => {
    const q = workspaceId ? `?workspace_id=${workspaceId}` : '';
    return fetch(`${BASE}/prompts${q}`, { credentials: 'include' })
      .then(r => r.json())
      .then(r => (r.prompts ?? []) as PromptTemplate[]);
  },

  create: (data: { name: string; command?: string; content: string; workspace_id?: string; variables?: PromptVariable[]; is_enabled?: boolean; tags?: string[] }) =>
    fetch(`${BASE}/prompts`, {
      method: 'POST', credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data),
    }).then(r => r.json()) as Promise<PromptTemplate>,

  update: (id: string, data: { command?: string; content?: string; variables?: PromptVariable[]; is_enabled?: boolean; tags?: string[] }) =>
    fetch(`${BASE}/prompts/${id}`, {
      method: 'PUT', credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data),
    }).then(r => r.json()) as Promise<PromptTemplate>,

  listCommands: () =>
    fetch(`${BASE}/prompts/commands`, { credentials: 'include' })
      .then(r => r.json())
      .then(r => (r.prompts ?? []) as PromptTemplate[]),

  delete: (id: string) =>
    fetch(`${BASE}/prompts/${id}`, { method: 'DELETE', credentials: 'include' }),
};
