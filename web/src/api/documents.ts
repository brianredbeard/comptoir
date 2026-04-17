const BASE = '/api/v1';

export interface Document {
  id: string;
  workspace_id: string;
  filename: string;
  mime_type: string;
  size_bytes: number;
  status: string;
  chunk_count: number;
  created_at: string;
}

export const documentsApi = {
  upload: (workspaceId: string, file: File) => {
    const form = new FormData();
    form.append('workspace_id', workspaceId);
    form.append('file', file);
    return fetch(`${BASE}/documents`, { method: 'POST', credentials: 'include', body: form })
      .then(r => r.json());
  },

  list: (workspaceId: string) =>
    fetch(`${BASE}/documents?workspace_id=${workspaceId}`, { credentials: 'include' })
      .then(r => r.json())
      .then(r => (r.documents ?? []) as Document[]),

  delete: (id: string) =>
    fetch(`${BASE}/documents/${id}`, { method: 'DELETE', credentials: 'include' }),
};
