const BASE = '/api/v1';

export interface Attachment {
  id: string;
  message_id?: string;
  conversation_id: string;
  filename: string;
  mime_type: string;
  size_bytes: number;
  storage_path: string;
  category: string;
  extracted_content?: string;
  metadata?: Record<string, unknown>;
  status?: string;
  mode: 'full' | 'rag';
  uploaded_by?: string;
  created_at: string;
  url?: string;
}

export const attachmentsApi = {
  upload: async (conversationId: string, file: File): Promise<Attachment> => {
    const form = new FormData();
    form.append('file', file);
    const resp = await fetch(`${BASE}/conversations/${conversationId}/attachments`, {
      method: 'POST',
      credentials: 'include',
      body: form,
    });
    if (!resp.ok) {
      const errData = await resp.json().catch(() => ({ error: { code: 'UNKNOWN', message: resp.statusText } }));
      const message = errData.error?.message || resp.statusText;
      if (resp.status === 413) throw new Error('File too large. Maximum size is 32MB.');
      if (resp.status === 401) throw new Error('Not authenticated');
      if (resp.status === 403) throw new Error('Permission denied');
      throw new Error(message);
    }
    return resp.json();
  },

  list: async (conversationId: string): Promise<Attachment[]> => {
    const resp = await fetch(`${BASE}/conversations/${conversationId}/attachments`, {
      credentials: 'include',
    });
    const data = await resp.json();
    return (data.attachments ?? []) as Attachment[];
  },

  delete: async (conversationId: string, attachmentId: string): Promise<void> => {
    await fetch(`${BASE}/conversations/${conversationId}/attachments/${attachmentId}`, {
      method: 'DELETE',
      credentials: 'include',
    });
  },

  updateMode: async (conversationId: string, attachmentId: string, mode: 'full' | 'rag'): Promise<void> => {
    await fetch(`${BASE}/conversations/${conversationId}/attachments/${attachmentId}/mode`, {
      method: 'PATCH',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ mode }),
    });
  },
};
