import { useState, useEffect } from 'react';
import {
  DataList,
  DataListItem,
  DataListItemRow,
  DataListItemCells,
  DataListCell,
  DataListToggle,
  DataListContent,
  Button,
  Badge,
  Label,
  Form,
  FormGroup,
  TextInput,
  Select,
  SelectOption,
  SelectList,
  MenuToggle,
  Spinner,
} from '@patternfly/react-core';
import { mcpApi, MCPServer, MCPTool } from '../../api/mcp';
import { useAlerts } from '../../contexts/AlertProvider';

export function MCPServerManager() {
  const { addAlert } = useAlerts();
  const [servers, setServers] = useState<MCPServer[]>([]);
  const [loading, setLoading] = useState(true);
  const [expandedServers, setExpandedServers] = useState<Set<string>>(new Set());
  const [tools, setTools] = useState<Map<string, MCPTool[]>>(new Map());
  const [testingServer, setTestingServer] = useState<string | null>(null);
  const [isAdding, setIsAdding] = useState(false);
  const [newServer, setNewServer] = useState({ name: '', endpoint_url: '', transport: 'streamable_http' });
  const [transportOpen, setTransportOpen] = useState(false);

  const loadServers = async () => {
    try {
      const data = await mcpApi.listServers();
      setServers(data);
    } catch (err) {
      addAlert('danger', 'Failed to load MCP servers');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadServers();
  }, []);

  const handleToggle = async (serverId: string) => {
    const newExpanded = new Set(expandedServers);
    if (newExpanded.has(serverId)) {
      newExpanded.delete(serverId);
    } else {
      newExpanded.add(serverId);
      // Load tools if not already loaded
      if (!tools.has(serverId)) {
        try {
          const serverTools = await mcpApi.listTools(serverId);
          setTools(new Map(tools).set(serverId, serverTools));
        } catch (err) {
          addAlert('danger', 'Failed to load tools');
        }
      }
    }
    setExpandedServers(newExpanded);
  };

  const handleTestConnection = async (serverId: string) => {
    setTestingServer(serverId);
    try {
      const result = await mcpApi.testConnection(serverId);
      addAlert('success', `Connected: ${result.tool_count} tools discovered`);
      loadServers();
    } catch (err) {
      addAlert('danger', 'Connection test failed');
    } finally {
      setTestingServer(null);
    }
  };

  const handleDelete = async (serverId: string) => {
    if (!window.confirm('Delete this MCP server?')) return;
    try {
      await mcpApi.deleteServer(serverId);
      addAlert('success', 'Server deleted');
      loadServers();
    } catch (err) {
      addAlert('danger', 'Failed to delete server');
    }
  };

  const handleCreate = async () => {
    try {
      await mcpApi.createServer(newServer);
      addAlert('success', 'Server created');
      setIsAdding(false);
      setNewServer({ name: '', endpoint_url: '', transport: 'streamable_http' });
      loadServers();
    } catch (err) {
      addAlert('danger', 'Failed to create server');
    }
  };

  if (loading) {
    return <Spinner />;
  }

  return (
    <div>
      <div style={{ marginBottom: '1rem' }}>
        <Button onClick={() => setIsAdding(!isAdding)}>
          {isAdding ? 'Cancel' : 'Add Server'}
        </Button>
      </div>

      {isAdding && (
        <Form style={{ marginBottom: '1rem', padding: '1rem', border: '1px solid #ddd' }}>
          <FormGroup label="Name" isRequired>
            <TextInput value={newServer.name} onChange={(_, val) => setNewServer({ ...newServer, name: val })} />
          </FormGroup>
          <FormGroup label="Endpoint URL" isRequired>
            <TextInput value={newServer.endpoint_url} onChange={(_, val) => setNewServer({ ...newServer, endpoint_url: val })} placeholder="http://localhost:8080/mcp" />
          </FormGroup>
          <FormGroup label="Transport">
            <Select
              isOpen={transportOpen}
              onOpenChange={(isOpen) => setTransportOpen(isOpen)}
              onSelect={(_e, value) => {
                setNewServer({ ...newServer, transport: value as string });
                setTransportOpen(false);
              }}
              toggle={(toggleRef) => <MenuToggle ref={toggleRef} onClick={() => setTransportOpen(!transportOpen)}>{newServer.transport}</MenuToggle>}
            >
              <SelectList>
                <SelectOption value="streamable_http">Streamable HTTP</SelectOption>
                <SelectOption value="sse">SSE</SelectOption>
                <SelectOption value="stdio">Stdio</SelectOption>
              </SelectList>
            </Select>
          </FormGroup>
          <Button onClick={handleCreate} isDisabled={!newServer.name || !newServer.endpoint_url}>Create</Button>
        </Form>
      )}

      <DataList aria-label="MCP Servers">
        {servers.map((server) => (
          <DataListItem key={server.id} isExpanded={expandedServers.has(server.id)}>
            <DataListItemRow>
              <DataListToggle onClick={() => handleToggle(server.id)} isExpanded={expandedServers.has(server.id)} id={server.id} />
              <DataListItemCells
                dataListCells={[
                  <DataListCell key="name">
                    <strong>{server.name}</strong>
                    {server.description && <div style={{ fontSize: '0.9em', color: '#666' }}>{server.description}</div>}
                  </DataListCell>,
                  <DataListCell key="endpoint">{server.endpoint_url}</DataListCell>,
                  <DataListCell key="transport">
                    <Label>{server.transport}</Label>
                  </DataListCell>,
                  <DataListCell key="status">
                    <Label color={server.status === 'active' ? 'green' : 'grey'}>{server.status}</Label>
                  </DataListCell>,
                  <DataListCell key="tools">
                    <Badge>{tools.get(server.id)?.length ?? '?'} tools</Badge>
                  </DataListCell>,
                  <DataListCell key="actions">
                    <Button variant="secondary" size="sm" onClick={() => handleTestConnection(server.id)} isLoading={testingServer === server.id}>
                      Test
                    </Button>{' '}
                    <Button variant="danger" size="sm" onClick={() => handleDelete(server.id)}>
                      Delete
                    </Button>
                  </DataListCell>,
                ]}
              />
            </DataListItemRow>
            <DataListContent aria-label="Tools" isHidden={!expandedServers.has(server.id)}>
              {tools.get(server.id)?.map((tool) => (
                <div key={tool.tool_name} style={{ padding: '0.5rem', borderBottom: '1px solid #eee' }}>
                  <strong>{tool.tool_name}</strong>
                  {tool.description && <div style={{ fontSize: '0.9em', color: '#666' }}>{tool.description}</div>}
                </div>
              )) || <div>No tools cached</div>}
            </DataListContent>
          </DataListItem>
        ))}
      </DataList>

      {servers.length === 0 && <div style={{ textAlign: 'center', padding: '2rem', color: '#999' }}>No MCP servers configured</div>}
    </div>
  );
}
