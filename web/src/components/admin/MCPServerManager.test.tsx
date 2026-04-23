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
});
