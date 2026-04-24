const BASE = '/api/v1';

export interface Workspace {
  id: string;
  name: string;
  description: string;
  created_at: string;
}

export interface WorkspaceMember {
  user_id: string;
  email: string;
  display_name: string;
  role: 'owner' | 'admin' | 'editor' | 'viewer';
}

export interface UserSearchResult {
  id: string;
  email: string;
  display_name: string;
}

export const workspacesApi = {
  list: () =>
    fetch(`${BASE}/workspaces`, { credentials: 'include' })
      .then(r => r.json())
      .then(r => (r.workspaces ?? []) as Workspace[]),

  create: async (data: { name: string; description?: string }): Promise<Workspace> => {
    const r = await fetch(`${BASE}/workspaces`, {
      method: 'POST', credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data),
    });
    if (!r.ok) {
      const body = await r.json().catch(() => ({}));
      throw new Error(body?.error?.message ?? `Failed to create workspace (${r.status})`);
    }
    return r.json();
  },

  update: (id: string, data: { name: string; description?: string }) =>
    fetch(`${BASE}/workspaces/${id}`, {
      method: 'PUT', credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data),
    }).then(r => r.json()),

  listMembers: (workspaceId: string) =>
    fetch(`${BASE}/workspaces/${workspaceId}/members`, { credentials: 'include' })
      .then(r => r.json())
      .then(r => (r.members ?? []) as WorkspaceMember[]),

  addMember: (workspaceId: string, userId: string, role: string) =>
    fetch(`${BASE}/workspaces/${workspaceId}/members`, {
      method: 'POST', credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ user_id: userId, role }),
    }),

  removeMember: (workspaceId: string, userId: string) =>
    fetch(`${BASE}/workspaces/${workspaceId}/members/${userId}`, {
      method: 'DELETE', credentials: 'include',
    }),

  searchUsers: (email: string) =>
    fetch(`${BASE}/users/search?email=${encodeURIComponent(email)}`, { credentials: 'include' })
      .then(r => r.json())
      .then(r => (r.users ?? []) as UserSearchResult[]),
};
