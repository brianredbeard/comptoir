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

  const [envHosts, setEnvHosts] = useState<string[]>([]);
  const [dynamicHosts, setDynamicHosts] = useState<string[]>([]);
  const [newHost, setNewHost] = useState('');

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

  const loadAllowedHosts = async () => {
    try {
      const data = await mcpApi.getAllowedHosts();
      setEnvHosts(data.env_hosts ?? []);
      setDynamicHosts(data.dynamic_hosts ?? []);
    } catch {
      // Config endpoint may not be available
    }
  };

  useEffect(() => {
    loadServers();
    loadAllowedHosts();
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
      <div style={{ marginBottom: 'var(--pf-t--global--spacer--lg)' }}>
        <Button onClick={() => setIsAdding(!isAdding)}>
          {isAdding ? 'Cancel' : 'Add Server'}
        </Button>
      </div>

      {isAdding && (
        <Form style={{ marginBottom: 'var(--pf-t--global--spacer--lg)', padding: 'var(--pf-t--global--spacer--lg)', border: '1px solid var(--pf-t--global--border--color--default)' }}>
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
                    {server.description && <div style={{ fontSize: '0.9em', color: 'var(--pf-t--global--text--color--subtle)' }}>{server.description}</div>}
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
                <div key={tool.tool_name} style={{ padding: '0.5rem', borderBottom: '1px solid var(--pf-t--global--border--color--default)' }}>
                  <strong>{tool.tool_name}</strong>
                  {tool.description && <div style={{ fontSize: '0.9em', color: 'var(--pf-t--global--text--color--subtle)' }}>{tool.description}</div>}
                </div>
              )) || <div>No tools cached</div>}
            </DataListContent>
          </DataListItem>
        ))}
      </DataList>

      {servers.length === 0 && <div style={{ textAlign: 'center', padding: 'var(--pf-t--global--spacer--2xl)', color: 'var(--pf-t--global--text--color--subtle)' }}>No MCP servers configured</div>}

      <div style={{ marginTop: 'var(--pf-t--global--spacer--2xl)', padding: 'var(--pf-t--global--spacer--lg)', border: '1px solid var(--pf-t--global--border--color--default)', borderRadius: 'var(--pf-t--global--border--radius--small)' }}>
        <h4 style={{ marginBottom: '0.5rem' }}>Allowed Internal Hosts</h4>
        <p style={{ fontSize: '0.85em', color: 'var(--pf-t--global--text--color--subtle)', marginBottom: '0.75rem' }}>
          MCP servers on private networks (RFC 1918) are blocked by default. Add hostnames here to allow connections.
        </p>

        {envHosts.length > 0 && (
          <div style={{ marginBottom: '0.5rem' }}>
            <span style={{ fontSize: '0.85em', color: 'var(--pf-t--global--text--color--subtle)' }}>From environment: </span>
            {envHosts.map(h => <Label key={h} style={{ marginRight: '0.25rem' }}>{h}</Label>)}
          </div>
        )}

        <div style={{ display: 'flex', gap: '0.5rem', alignItems: 'center', marginBottom: '0.5rem' }}>
          {dynamicHosts.map(host => (
            <Label
              key={host}
              onClose={() => {
                const updated = dynamicHosts.filter(h => h !== host);
                setDynamicHosts(updated);
                mcpApi.setAllowedHosts(updated).then(() => addAlert('success', `Removed ${host}`)).catch(() => addAlert('danger', 'Failed to update'));
              }}
            >
              {host}
            </Label>
          ))}
        </div>

        <div style={{ display: 'flex', gap: '0.5rem' }}>
          <TextInput
            value={newHost}
            onChange={(_, val) => setNewHost(val)}
            placeholder="hostname or IP (e.g. berstuk.lan)"
            style={{ maxWidth: '300px' }}
          />
          <Button
            variant="secondary"
            size="sm"
            isDisabled={!newHost.trim()}
            onClick={async () => {
              const updated = [...dynamicHosts, newHost.trim()];
              try {
                await mcpApi.setAllowedHosts(updated);
                setDynamicHosts(updated);
                setNewHost('');
                addAlert('success', `Added ${newHost.trim()} to allowed hosts`);
              } catch {
                addAlert('danger', 'Failed to add host');
              }
            }}
          >
            Add Host
          </Button>
        </div>
      </div>
    </div>
  );
}
