import { useEffect, useMemo, useState } from 'react';
import {
  Button,
  Label,
  PageSection,
  Toolbar,
  ToolbarContent,
  ToolbarItem,
} from '@patternfly/react-core';
import { Layout } from '../components/Layout';
import { PromptDetailPanel } from '../components/PromptDetailPanel';
import { promptsApi, PromptTemplate, PromptVariable } from '../api/prompts';
import { workspacesApi, Workspace } from '../api/workspaces';
import { HelpPopover } from '../components/help/HelpPopover';

export function PromptsPage(): React.JSX.Element {
  const [prompts, setPrompts] = useState<PromptTemplate[]>([]);
  const [workspaces, setWorkspaces] = useState<Workspace[]>([]);
  const [selectedWorkspace, setSelectedWorkspace] = useState<string>('');
  const [selectedPromptId, setSelectedPromptId] = useState<string | null>(null);
  const [isEditing, setIsEditing] = useState(false);

  const loadPrompts = (): void => {
    const workspaceId = selectedWorkspace || undefined;
    promptsApi.list(workspaceId).then(setPrompts).catch(console.error);
  };

  useEffect(() => {
    workspacesApi.list().then(setWorkspaces).catch(console.error);
  }, []);

  useEffect(() => {
    loadPrompts();
  }, [selectedWorkspace]);

  const handleCreate = (): void => {
    setSelectedPromptId(null);
    setIsEditing(true);
  };

  const handleEdit = (): void => {
    setIsEditing(true);
  };

  const handleCancelEdit = (): void => {
    setIsEditing(false);
  };

  const handleSave = async (data: { name: string; command: string; content: string; tags: string[]; variables: PromptVariable[]; workspace_id?: string }): Promise<void> => {
    try {
      const selectedPrompt = prompts.find(p => p.id === selectedPromptId);
      if (selectedPrompt) {
        const updated = await promptsApi.update(selectedPrompt.id, {
          command: data.command,
          content: data.content,
          tags: data.tags,
          variables: data.variables,
        });
        setSelectedPromptId(updated.id);
      } else {
        await promptsApi.create({
          name: data.name,
          command: data.command,
          content: data.content,
          tags: data.tags,
          variables: data.variables,
          workspace_id: data.workspace_id,
          is_enabled: false,
        });
        // Switch filter to match newly created prompt's workspace (or global if no workspace)
        // useEffect on selectedWorkspace handles the reload — don't call loadPrompts() here to avoid race
        const targetFilter = data.workspace_id || '';
        if (targetFilter !== selectedWorkspace) {
          setSelectedWorkspace(targetFilter);
          setIsEditing(false);
          return; // useEffect will reload with new filter
        }
      }
      setIsEditing(false);
      loadPrompts();
    } catch (err) {
      console.error('Save failed:', err);
      alert('Failed to save template');
    }
  };

  const handleDelete = async (id: string, name: string): Promise<void> => {
    const selectedPrompt = prompts.find(p => p.id === id);
    const versionText = selectedPrompt ? `v${selectedPrompt.version}` : 'this version';
    if (!confirm(`Delete "${name}" ${versionText}?`)) return;
    try {
      await promptsApi.delete(id);
      if (selectedPromptId === id) {
        setSelectedPromptId(null);
        setIsEditing(false);
      }
      loadPrompts();
    } catch (err) {
      console.error('Delete failed:', err);
    }
  };

  // Group by name, sort versions descending — latest first
  const latestPrompts = useMemo(() => {
    const grouped = prompts.reduce((acc, p) => {
      if (!acc[p.name]) {
        acc[p.name] = [];
      }
      acc[p.name].push(p);
      return acc;
    }, {} as Record<string, PromptTemplate[]>);

    for (const versions of Object.values(grouped)) {
      versions.sort((a, b) => b.version - a.version);
    }

    return Object.values(grouped).map(versions => versions[0]);
  }, [prompts]);

  const selectedPrompt = prompts.find(p => p.id === selectedPromptId) ?? undefined;
  const grouped = useMemo(() => {
    return prompts.reduce((acc, p) => {
      if (!acc[p.name]) {
        acc[p.name] = [];
      }
      acc[p.name].push(p);
      return acc;
    }, {} as Record<string, PromptTemplate[]>);
  }, [prompts]);
  const selectedVersions = selectedPrompt ? (grouped[selectedPrompt.name] || []) : [];

  const handleToggleEnabled = async (template: PromptTemplate): Promise<void> => {
    try {
      const updated = await promptsApi.update(template.id, {
        command: template.command,
        content: template.content,
        tags: template.tags,
        variables: template.variables,
        is_enabled: !template.is_enabled,
      });
      setSelectedPromptId(updated.id);
      loadPrompts();
    } catch (err) {
      console.error('Toggle failed:', err);
    }
  };

  return (
    <Layout>
      <PageSection>
        <Toolbar>
          <ToolbarContent>
            <ToolbarItem>
              <h1 style={{ display: 'flex', alignItems: 'center', gap: '0.5rem' }}>
                Prompt Templates
                <HelpPopover
                  sectionId="prompt-templates"
                  description="Create reusable message patterns with variables. Use slash commands like /code-review to invoke templates in chat."
                />
              </h1>
            </ToolbarItem>
            <ToolbarItem variant="separator" />
            <ToolbarItem>
              <select
                aria-label="Workspace filter"
                value={selectedWorkspace}
                onChange={(e) => setSelectedWorkspace(e.target.value)}
                style={{ padding: '0.5rem', borderRadius: '4px', border: '1px solid var(--pf-t--global--border--color--default)' }}
              >
                <option value="">Global prompts</option>
                {workspaces.map(ws => (
                  <option key={ws.id} value={ws.id}>{ws.name}</option>
                ))}
              </select>
            </ToolbarItem>
            <ToolbarItem variant="separator" />
            <ToolbarItem>
              <Button variant="primary" onClick={handleCreate}>Create</Button>
            </ToolbarItem>
          </ToolbarContent>
        </Toolbar>

        {/* List + Detail layout */}
        <div style={{ display: 'flex', gap: '1px', background: 'var(--pf-t--global--border--color--default)', borderRadius: '8px', overflow: 'hidden', marginTop: '1rem', minHeight: '400px' }}>
          {/* Left rail — prompt list */}
          <div style={{ width: '300px', flexShrink: 0, background: 'var(--pf-t--global--background--color--primary--default)', overflowY: 'auto' }}>
            {latestPrompts.length === 0 ? (
              <div style={{ padding: '2rem', textAlign: 'center', color: 'var(--pf-t--global--text--color--subtle)', fontSize: '0.875rem' }}>
                No prompt templates. Click &quot;Create&quot; to add one.
              </div>
            ) : (
              latestPrompts.map(p => (
                <button
                  key={p.id}
                  type="button"
                  onClick={() => { setSelectedPromptId(p.id); setIsEditing(false); }}
                  style={{
                    display: 'block',
                    width: '100%',
                    padding: '0.75rem 1rem',
                    border: 'none',
                    borderBottom: '1px solid var(--pf-t--global--background--color--secondary--default)',
                    background: selectedPromptId === p.id ? 'var(--pf-t--global--background--color--primary--hover)' : 'transparent',
                    cursor: 'pointer',
                    textAlign: 'left',
                  }}
                >
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '0.25rem' }}>
                    <span style={{ fontWeight: 500, fontSize: '0.875rem' }}>{p.name}</span>
                    <Label color={p.is_enabled ? 'green' : 'grey'} isCompact>
                      {p.is_enabled ? 'Enabled' : 'Disabled'}
                    </Label>
                  </div>
                  <div style={{ fontSize: '0.75rem', color: 'var(--pf-t--global--text--color--subtle)' }}>
                    <code>/{p.command || '—'}</code>
                    {p.workspace_id && <span style={{ marginLeft: '0.5rem' }}>• workspace</span>}
                  </div>
                </button>
              ))
            )}
          </div>

          {/* Right panel — detail, editor, or empty state */}
          <div style={{ flex: 1, background: 'var(--pf-t--global--background--color--primary--default)' }}>
            {(selectedPrompt || isEditing) ? (
              <PromptDetailPanel
                template={selectedPrompt}
                allVersions={selectedVersions}
                isEditing={isEditing}
                onEdit={handleEdit}
                onCancelEdit={handleCancelEdit}
                onSave={handleSave}
                onDelete={handleDelete}
                onToggleEnabled={handleToggleEnabled}
                workspaces={workspaces}
              />
            ) : (
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'center', height: '100%', color: 'var(--pf-t--global--text--color--subtle)', fontSize: '0.875rem' }}>
                Select a prompt from the list to view details, or click Create to start a new one.
              </div>
            )}
          </div>
        </div>
      </PageSection>
    </Layout>
  );
}
