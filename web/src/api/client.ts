import { Attachment } from './attachments';

const BASE_URL = '/api/v1';

// Track whether the user has been authenticated in this session
let hasBeenAuthenticated = false;

export function markAuthenticated(): void {
  hasBeenAuthenticated = true;
}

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

    // Fire session-expired only if user was previously authenticated
    // (not on initial auth check when user hasn't logged in yet)
    if (resp.status === 401 && hasBeenAuthenticated) {
      window.dispatchEvent(new CustomEvent('session-expired'));
    }

    throw new Error(err.error.message);
  }

  return resp.json();
}

// Exported request helpers for other API modules
export async function requestJson<T>(path: string, options?: RequestInit): Promise<T> {
  return request<T>(path, options);
}

export async function requestVoid(path: string, options?: RequestInit): Promise<void> {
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
      error: { code: 'UNKNOWN', message: resp.statusText },
    }));
    throw new Error(err.error.message);
  }
}

export interface ToolCall {
  id: string;
  type?: string;
  function: {
    name: string;
    arguments: string;
  };
}

export interface User {
  id: string;
  email: string;
  display_name: string;
  groups?: string[];
  // Effective platform-admin authority, derived server-side from the
  // platform:system#administer ReBAC relation (TM-004) — NOT the platform-admins
  // group claim. Use this to gate admin UI, never the group membership.
  platform_admin?: boolean;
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
  token_count?: number;
  tool_calls?: ToolCall[];
  created_at: string;
  attachments?: Attachment[];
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

  // Sharing
  shareConversation: (conversationId: string, visibility: 'public' | 'authenticated', messageId?: string) =>
    request<{ link: { id: string; token: string; visibility: string; created_at: string } }>(`/conversations/${conversationId}/share`, {
      method: 'POST',
      body: JSON.stringify({ visibility, message_id: messageId }),
    }),

  listShares: (conversationId: string) =>
    request<{ links: Array<{ id: string; token: string; visibility: string; created_at: string }> }>(`/conversations/${conversationId}/shares`),

  revokeShare: (shareId: string) =>
    fetch(`${BASE_URL}/shares/${shareId}`, {
      method: 'DELETE',
      credentials: 'include',
    }),

  exportConversation: (conversationId: string, format: 'markdown' | 'json' | 'pdf') =>
    fetch(`${BASE_URL}/conversations/${conversationId}/export?format=${format}`, {
      credentials: 'include',
    }),

  // Votes
  voteMessage: (conversationId: string, messageId: string, vote: 'up' | 'down', category?: string, feedback?: string) =>
    request(`/conversations/${conversationId}/messages/${messageId}/vote`, {
      method: 'POST',
      body: JSON.stringify({ vote, category, feedback }),
    }),

  removeVote: (conversationId: string, messageId: string) =>
    fetch(`${BASE_URL}/conversations/${conversationId}/messages/${messageId}/vote`, {
      method: 'DELETE',
      credentials: 'include',
    }),

  getVote: (conversationId: string, messageId: string) =>
    request<{ vote: { id: string; vote: string; category?: string; feedback?: string } | null }>(`/conversations/${conversationId}/messages/${messageId}/vote`),

  // Flags
  flagMessage: (conversationId: string, messageId: string, reason?: string) =>
    request(`/conversations/${conversationId}/messages/${messageId}/flag`, {
      method: 'POST',
      body: JSON.stringify({ reason }),
    }),

  // Saved queries
  listSavedQueries: (pinned?: boolean) =>
    request<{ queries: Array<{ id: string; name: string; content: string; is_pinned: boolean; created_at: string }> }>(`/saved-queries${pinned ? '?pinned=true' : ''}`),

  createSavedQuery: (name: string, content: string, isPinned: boolean = false) =>
    request<{ query: { id: string; name: string; content: string; is_pinned: boolean; created_at: string } }>('/saved-queries', {
      method: 'POST',
      body: JSON.stringify({ name, content, is_pinned: isPinned }),
    }),

  updateSavedQuery: (id: string, name: string, isPinned: boolean) =>
    request(`/saved-queries/${id}`, {
      method: 'PATCH',
      body: JSON.stringify({ name, is_pinned: isPinned }),
    }),

  deleteSavedQuery: (id: string) =>
    fetch(`${BASE_URL}/saved-queries/${id}`, {
      method: 'DELETE',
      credentials: 'include',
    }),

  updateMyProfile: (data: { default_cost_center?: string }) =>
    request<User>('/profile', {
      method: 'PATCH',
      body: JSON.stringify(data),
    }),
};
