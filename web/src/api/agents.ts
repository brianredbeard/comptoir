const BASE = '/api/v1';

export interface AgentBlueprint {
  id: string;
  workspace_id: string;
  slug: string;
  name: string;
  description: string;
  status: string;
  visibility: string;
  current_version_id: string | null;
  created_at: string;
  updated_at: string;
}

export interface AgentBlueprintVersion {
  id: string;
  blueprint_id: string;
  version: string;
  manifest: BlueprintManifest;
  published_at: string;
  created_at: string;
}

export interface BlueprintManifest {
  instructions: string;
  interface_schema?: Record<string, unknown>;
  tool_requirements?: ToolRequirement[];
  execution_contract?: ExecutionContract;
}

export interface ToolRequirement {
  name: string;
  category: string;
  required: boolean;
}

export interface ExecutionContract {
  model_families?: string[];
  runtime_image?: string;
}

export interface AgentInstall {
  id: string;
  workspace_id: string;
  blueprint_id: string;
  blueprint_version_id: string;
  display_name: string;
  status: string;
  update_channel: string;
  overrides: InstallOverrides | null;
  blueprint_name?: string;
  version_string?: string;
  created_at: string;
  updated_at: string;
}

export interface InstallOverrides {
  display_name?: string;
  model_family?: string;
  tool_config?: Record<string, unknown>;
}

export const agentsApi = {
  // Blueprint operations
  listBlueprints: (wsId: string): Promise<AgentBlueprint[]> =>
    fetch(`${BASE}/workspaces/${wsId}/blueprints`, { credentials: 'include' })
      .then(r => r.json())
      .then(r => (r.blueprints ?? []) as AgentBlueprint[]),

  createBlueprint: (wsId: string, data: { name: string; slug: string; description?: string }) =>
    fetch(`${BASE}/workspaces/${wsId}/blueprints`, {
      method: 'POST',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data),
    }).then(r => r.json()),

  getBlueprint: (wsId: string, id: string): Promise<AgentBlueprint> =>
    fetch(`${BASE}/workspaces/${wsId}/blueprints/${id}`, { credentials: 'include' })
      .then(r => r.json()),

  updateBlueprint: (wsId: string, id: string, data: { name: string; description?: string; status?: string; visibility?: string }) =>
    fetch(`${BASE}/workspaces/${wsId}/blueprints/${id}`, {
      method: 'PUT',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data),
    }).then(r => r.json()),

  deleteBlueprint: (wsId: string, id: string) =>
    fetch(`${BASE}/workspaces/${wsId}/blueprints/${id}`, {
      method: 'DELETE',
      credentials: 'include',
    }),

  // Version operations
  createVersion: (wsId: string, bpId: string, data: { version: string; manifest: BlueprintManifest }) =>
    fetch(`${BASE}/workspaces/${wsId}/blueprints/${bpId}/versions`, {
      method: 'POST',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data),
    }).then(r => r.json()),

  listVersions: (wsId: string, bpId: string): Promise<AgentBlueprintVersion[]> =>
    fetch(`${BASE}/workspaces/${wsId}/blueprints/${bpId}/versions`, { credentials: 'include' })
      .then(r => r.json())
      .then(r => (r.versions ?? []) as AgentBlueprintVersion[]),

  // Install operations
  listInstalls: (wsId: string): Promise<AgentInstall[]> =>
    fetch(`${BASE}/workspaces/${wsId}/installs`, { credentials: 'include' })
      .then(r => r.json())
      .then(r => (r.installs ?? []) as AgentInstall[]),

  createInstall: (wsId: string, data: { blueprint_id: string; blueprint_version_id: string; display_name: string }) =>
    fetch(`${BASE}/workspaces/${wsId}/installs`, {
      method: 'POST',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data),
    }).then(r => r.json()),

  getInstall: (wsId: string, id: string): Promise<AgentInstall> =>
    fetch(`${BASE}/workspaces/${wsId}/installs/${id}`, { credentials: 'include' })
      .then(r => r.json()),

  updateInstall: (wsId: string, id: string, data: { display_name?: string; status?: string; update_channel?: string; overrides?: InstallOverrides }) =>
    fetch(`${BASE}/workspaces/${wsId}/installs/${id}`, {
      method: 'PUT',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data),
    }).then(r => r.json()),

  deleteInstall: (wsId: string, id: string) =>
    fetch(`${BASE}/workspaces/${wsId}/installs/${id}`, {
      method: 'DELETE',
      credentials: 'include',
    }),

  repinInstall: (wsId: string, id: string, versionId: string) =>
    fetch(`${BASE}/workspaces/${wsId}/installs/${id}/version`, {
      method: 'PUT',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ version_id: versionId }),
    }).then(r => r.json()),
};
