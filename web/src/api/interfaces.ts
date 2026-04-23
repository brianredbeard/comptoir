const BASE = '/api/v1';

export interface WorkspaceInterface {
  id: string;
  workspace_id: string;
  blueprint_version_id: string;
  slug: string;
  name: string;
  description: string;
  status: string;
  invocation_mode: string;
  exposure_policy: string;
  auth_policy: Record<string, unknown> | null;
  input_schema: Record<string, unknown> | null;
  output_schema: Record<string, unknown> | null;
  a2a_overrides: Record<string, unknown> | null;
  blueprint_name?: string;
  blueprint_slug?: string;
  workspace_name?: string;
  version_string?: string;
  created_at: string;
  updated_at: string;
}

export interface A2AAgentCard {
  name: string;
  description: string;
  version: string;
  url: string;
  documentationUrl?: string;
  iconUrl?: string;
  provider?: {
    organization: string;
    url?: string;
    contactEmail?: string;
  };
  capabilities: {
    streaming: boolean;
    pushNotifications: boolean;
    extendedAgentCard: boolean;
  };
  skills: A2ASkill[];
  defaultInputModes?: string[];
  defaultOutputModes?: string[];
  securitySchemes?: Record<string, unknown>;
  security?: Array<Record<string, string[]>>;
}

export interface A2ASkill {
  id: string;
  name: string;
  description: string;
  tags?: string[];
  examples?: string[];
  inputModes?: string[];
  outputModes?: string[];
}

export const interfacesApi = {
  // Interface operations
  listInterfaces: (wsId: string): Promise<WorkspaceInterface[]> =>
    fetch(`${BASE}/workspaces/${wsId}/interfaces`, { credentials: 'include' })
      .then(r => r.json())
      .then(r => (r.interfaces ?? []) as WorkspaceInterface[]),

  createInterface: (wsId: string, data: {
    blueprint_version_id: string;
    slug: string;
    name: string;
    description?: string;
    invocation_mode?: string;
    exposure_policy?: string;
    auth_policy?: Record<string, unknown>;
    input_schema?: Record<string, unknown>;
    output_schema?: Record<string, unknown>;
  }) =>
    fetch(`${BASE}/workspaces/${wsId}/interfaces`, {
      method: 'POST',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data),
    }).then(r => r.json()),

  getInterface: (wsId: string, id: string): Promise<WorkspaceInterface> =>
    fetch(`${BASE}/workspaces/${wsId}/interfaces/${id}`, { credentials: 'include' })
      .then(r => r.json()),

  updateInterface: (wsId: string, id: string, data: {
    name?: string;
    description?: string;
    status?: string;
    invocation_mode?: string;
    exposure_policy?: string;
    auth_policy?: Record<string, unknown>;
    input_schema?: Record<string, unknown>;
    output_schema?: Record<string, unknown>;
    a2a_overrides?: Record<string, unknown>;
  }) =>
    fetch(`${BASE}/workspaces/${wsId}/interfaces/${id}`, {
      method: 'PUT',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data),
    }).then(r => r.json()),

  deleteInterface: (wsId: string, id: string) =>
    fetch(`${BASE}/workspaces/${wsId}/interfaces/${id}`, {
      method: 'DELETE',
      credentials: 'include',
    }),

  // Catalog operations
  listCatalog: (params?: { status?: string; exposure?: string; workspace?: string }): Promise<WorkspaceInterface[]> => {
    const query = new URLSearchParams();
    if (params?.status) query.set('status', params.status);
    if (params?.exposure) query.set('exposure', params.exposure);
    if (params?.workspace) query.set('workspace', params.workspace);
    const qs = query.toString() ? '?' + query.toString() : '';
    return fetch(`${BASE}/catalog/agents${qs}`, { credentials: 'include' })
      .then(r => r.json())
      .then(r => (r.interfaces ?? []) as WorkspaceInterface[]);
  },

  // A2A Agent Card discovery
  getAgentCard: (interfaceSlug: string, workspaceId: string): Promise<A2AAgentCard> =>
    fetch(`/.well-known/agent-card.json?interface=${encodeURIComponent(interfaceSlug)}&workspace_id=${encodeURIComponent(workspaceId)}`)
      .then(r => r.json()),
};
