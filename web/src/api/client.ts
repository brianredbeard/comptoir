const BASE_URL = '/api/v1';

export interface ApiError {
  error: {
    code: string;
    message: string;
    trace_id?: string;
  };
}

async function request<T>(path: string, options?: RequestInit): Promise<T> {
  const resp = await fetch(`${BASE_URL}${path}`, {
    ...options,
    credentials: 'include',
    headers: {
      'Content-Type': 'application/json',
      ...options?.headers,
    },
  });

  if (!resp.ok) {
    const err: ApiError = await resp.json().catch(() => ({
      error: { code: resp.status === 401 ? 'UNAUTHORIZED' : 'UNKNOWN', message: resp.statusText },
    }));
    throw new Error(err.error.message);
  }

  return resp.json();
}

export interface User {
  id: string;
  email: string;
  display_name: string;
  groups?: string[];
}

export interface Conversation {
  id: string;
  workspace_id?: string;
  title: string;
  model_id: string;
  system_prompt?: string;
  created_at: string;
  updated_at: string;
}

export interface Message {
  id: string;
  conversation_id: string;
  role: 'system' | 'user' | 'assistant' | 'tool';
  content: string;
  model_id?: string;
  created_at: string;
}

export interface Model {
  id: string;
  name: string;
  provider: string;
}

export const api = {
  getMe: () => request<User>('/auth/me'),

  listConversations: () =>
    request<{ conversations: Conversation[] | null }>('/conversations')
      .then(r => r.conversations ?? []),

  createConversation: (data: { title: string; model_id: string; system_prompt?: string }) =>
    request<Conversation>('/conversations', {
      method: 'POST',
      body: JSON.stringify(data),
    }),

  getConversation: (id: string) =>
    request<Conversation>(`/conversations/${id}`),

  deleteConversation: (id: string) =>
    fetch(`${BASE_URL}/conversations/${id}`, {
      method: 'DELETE',
      credentials: 'include',
    }),

  listMessages: (conversationId: string) =>
    request<{ messages: Message[] | null }>(`/conversations/${conversationId}/messages`)
      .then(r => r.messages ?? []),

  sendMessage: (conversationId: string, content: string) =>
    request<Message>(`/conversations/${conversationId}/messages`, {
      method: 'POST',
      body: JSON.stringify({ content }),
    }),

  listModels: () =>
    request<{ models: Model[] | null }>('/models')
      .then(r => r.models ?? []),

  renameConversation: (id: string, title: string) =>
    request<{ title: string }>(`/conversations/${id}/title`, {
      method: 'PATCH',
      body: JSON.stringify({ title }),
    }),

  forkConversation: (id: string, fromMessageId?: string) =>
    request<{ conversation: Conversation; message_count: number; source_id: string }>(`/conversations/${id}/fork`, {
      method: 'POST',
      body: JSON.stringify({ from_message_id: fromMessageId }),
    }),

  deleteMessage: (conversationId: string, messageId: string) =>
    fetch(`${BASE_URL}/conversations/${conversationId}/messages/${messageId}`, {
      method: 'DELETE',
      credentials: 'include',
    }),

  insertMessage: (conversationId: string, content: string, role: string) =>
    request<Message>(`/conversations/${conversationId}/messages/insert`, {
      method: 'POST',
      body: JSON.stringify({ content, role }),
    }),

  getConversationUsage: (conversationId: string) =>
    request<{ used_tokens: number; limit: number; model: string }>(`/conversations/${conversationId}/usage`),
};
