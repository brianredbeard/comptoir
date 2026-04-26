import { requestJson, requestVoid } from './client';

export interface MCPServer {
  id: string;
  name: string;
  description?: string;
  endpoint_url?: string;
  transport: string;
  status: string;
  scope: string;
  created_at: string;
  // Health/discovery metadata (from backend test connection)
  last_tested_at?: string;
  last_test_status?: string; // "ok" | "offline" | "error" | null
  last_test_error?: string;
  last_discovered_tool_count?: number;
}

export interface MCPTool {
  tool_name: string;
  description?: string;
  input_schema: Record<string, unknown>;
  is_enabled: boolean;
}

export interface TestConnectionResult {
  connected: boolean;
  server_name: string;
  tool_count: number;
  tools: Array<{ name: string; description: string }>;
}

export interface AvailableTool {
  name: string;
  description: string;
  server_name: string;
}

export const mcpApi = {
  listAvailableTools: async (workspaceId?: string): Promise<AvailableTool[]> => {
    const params = workspaceId ? `?workspace_id=${workspaceId}` : '';
    try {
      const data = await requestJson<{ tools: AvailableTool[] | null }>(`/mcp/tools${params}`);
      return data.tools ?? [];
    } catch {
      return [];
    }
  },

  listServers: (): Promise<MCPServer[]> =>
    requestJson<{ servers: MCPServer[] | null }>('/mcp/servers')
      .then(r => r.servers ?? []),

  createServer: (data: Partial<MCPServer>): Promise<MCPServer> =>
    requestJson<MCPServer>('/mcp/servers', {
      method: 'POST',
      body: JSON.stringify(data),
    }),

  deleteServer: (id: string): Promise<void> =>
    requestVoid(`/mcp/servers/${id}`, { method: 'DELETE' }),

  testConnection: (id: string): Promise<TestConnectionResult> =>
    requestJson<TestConnectionResult>(`/mcp/servers/${id}/test`, { method: 'POST' }),

  listTools: (id: string): Promise<MCPTool[]> =>
    requestJson<{ tools: MCPTool[] | null }>(`/mcp/servers/${id}/tools`)
      .then(r => r.tools ?? []),

  getAllowedHosts: (): Promise<{ env_hosts: string[]; dynamic_hosts: string[] }> =>
    requestJson<{ env_hosts: string[]; dynamic_hosts: string[] }>('/mcp/config/allowed-hosts'),

  setAllowedHosts: (hosts: string[]): Promise<void> =>
    requestVoid('/mcp/config/allowed-hosts', {
      method: 'PUT',
      body: JSON.stringify({ hosts }),
    }),
};
