import { describe, it, expect, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { MCPServerManager } from './MCPServerManager';
import { renderWithAuth } from '../../test/helpers';

vi.mock('../../api/mcp', () => ({
  mcpApi: {
    listServers: vi.fn().mockResolvedValue([
      { id: '1', name: 'Test Server', endpoint_url: 'http://test', transport: 'streamable_http', status: 'active', scope: 'global', created_at: '2024-01-01' },
    ]),
    listTools: vi.fn().mockResolvedValue([
      { tool_name: 'get_weather', description: 'Get weather', input_schema: {}, is_enabled: true },
    ]),
    testConnection: vi.fn().mockResolvedValue({ connected: true, server_name: 'Test', tool_count: 1, tools: [] }),
    deleteServer: vi.fn().mockResolvedValue(undefined),
    createServer: vi.fn().mockResolvedValue({ id: '2', name: 'New', transport: 'streamable_http', status: 'active', scope: 'global', created_at: '2024-01-01' }),
    getAllowedHosts: vi.fn().mockResolvedValue({ env_hosts: [], dynamic_hosts: [] }),
  },
}));

describe('MCPServerManager', () => {
  it('renders server list', async () => {
    renderWithAuth(<MCPServerManager />);
    expect(await screen.findByText('Test Server')).toBeInTheDocument();
  });

  it('shows add server button', async () => {
    renderWithAuth(<MCPServerManager />);
    expect(await screen.findByText('Add Server')).toBeInTheDocument();
  });

  it('shows "Not scanned" for servers with no health data', async () => {
    const { mcpApi } = await import('../../api/mcp');
    vi.mocked(mcpApi.listServers).mockResolvedValueOnce([
      {
        id: '1',
        name: 'Never Tested',
        endpoint_url: 'http://test',
        transport: 'streamable_http',
        status: 'active',
        scope: 'global',
        created_at: '2024-01-01',
        // No health fields - server never tested
      },
    ]);

    renderWithAuth(<MCPServerManager />);
    expect(await screen.findByText('Not scanned')).toBeInTheDocument();
  });

  it('shows error state with retry when load fails', async () => {
    const { mcpApi } = await import('../../api/mcp');
    vi.mocked(mcpApi.listServers).mockRejectedValueOnce(new Error('Network error'));

    renderWithAuth(<MCPServerManager />);

    // Should show Retry button (inline error state), NOT empty guidance
    expect(await screen.findByRole('button', { name: /retry/i })).toBeInTheDocument();
    expect(screen.queryByText('No MCP servers configured')).not.toBeInTheDocument();
  });

  it('shows empty guidance when list is truly empty', async () => {
    const { mcpApi } = await import('../../api/mcp');
    vi.mocked(mcpApi.listServers).mockResolvedValueOnce([]);

    renderWithAuth(<MCPServerManager />);

    // Should show empty guidance, NOT error state
    expect(await screen.findByText('No MCP servers configured')).toBeInTheDocument();
    expect(screen.queryByText(/retry/i)).not.toBeInTheDocument();
  });

  it('shows relative time for tested servers', async () => {
    const { mcpApi } = await import('../../api/mcp');
    const twoMinutesAgo = new Date(Date.now() - 2 * 60 * 1000).toISOString();

    vi.mocked(mcpApi.listServers).mockResolvedValueOnce([
      {
        id: '1',
        name: 'Recently Tested',
        endpoint_url: 'http://test',
        transport: 'streamable_http',
        status: 'active',
        scope: 'global',
        created_at: '2024-01-01',
        last_test_status: 'ok',
        last_discovered_tool_count: 3,
        last_tested_at: twoMinutesAgo,
      },
    ]);

    renderWithAuth(<MCPServerManager />);

    // Should show relative time
    expect(await screen.findByText(/checked.*ago/i)).toBeInTheDocument();
  });

  it('shows error message for offline servers', async () => {
    const { mcpApi } = await import('../../api/mcp');
    const oneHourAgo = new Date(Date.now() - 60 * 60 * 1000).toISOString();

    vi.mocked(mcpApi.listServers).mockResolvedValueOnce([
      {
        id: '1',
        name: 'Offline Server',
        endpoint_url: 'http://test',
        transport: 'streamable_http',
        status: 'active',
        scope: 'global',
        created_at: '2024-01-01',
        last_test_status: 'offline',
        last_test_error: 'connection refused',
        last_tested_at: oneHourAgo,
      },
    ]);

    renderWithAuth(<MCPServerManager />);

    // Should show error message and time
    expect(await screen.findByText(/connection refused/i)).toBeInTheDocument();
    expect(await screen.findByText(/checked.*ago/i)).toBeInTheDocument();
  });

  it('shows singular "1 tool" for servers with one tool', async () => {
    const { mcpApi } = await import('../../api/mcp');
    vi.mocked(mcpApi.listServers).mockResolvedValueOnce([
      {
        id: '1',
        name: 'Single Tool Server',
        endpoint_url: 'http://test',
        transport: 'streamable_http',
        status: 'active',
        scope: 'global',
        created_at: '2024-01-01',
        last_test_status: 'ok',
        last_discovered_tool_count: 1,
        last_tested_at: new Date().toISOString(),
      },
    ]);

    renderWithAuth(<MCPServerManager />);

    // Should show singular form
    expect(await screen.findByText('1 tool')).toBeInTheDocument();
    expect(screen.queryByText('1 tools')).not.toBeInTheDocument();
  });

  it('shows "0 tools" for servers with zero tools', async () => {
    const { mcpApi } = await import('../../api/mcp');
    vi.mocked(mcpApi.listServers).mockResolvedValueOnce([
      {
        id: '1',
        name: 'No Tools Server',
        endpoint_url: 'http://test',
        transport: 'streamable_http',
        status: 'active',
        scope: 'global',
        created_at: '2024-01-01',
        last_test_status: 'ok',
        last_discovered_tool_count: 0,
        last_tested_at: new Date().toISOString(),
      },
    ]);

    renderWithAuth(<MCPServerManager />);

    expect(await screen.findByText('0 tools')).toBeInTheDocument();
  });

  it('shows "Error" state for servers with test errors', async () => {
    const { mcpApi } = await import('../../api/mcp');
    vi.mocked(mcpApi.listServers).mockResolvedValueOnce([
      {
        id: '1',
        name: 'Error Server',
        endpoint_url: 'http://test',
        transport: 'streamable_http',
        status: 'active',
        scope: 'global',
        created_at: '2024-01-01',
        last_test_status: 'error',
        last_test_error: 'TLS handshake failed',
        last_tested_at: new Date().toISOString(),
      },
    ]);

    renderWithAuth(<MCPServerManager />);

    expect(await screen.findByText('Error')).toBeInTheDocument();
    expect(await screen.findByText(/TLS handshake failed/i)).toBeInTheDocument();
  });
});
