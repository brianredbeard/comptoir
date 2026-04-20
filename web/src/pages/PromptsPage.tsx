import { useEffect, useState } from 'react';
import {
  Button,
  PageSection,
  Toolbar,
  ToolbarContent,
  ToolbarItem,
  Switch,
  Label,
} from '@patternfly/react-core';
import { Table, Thead, Tr, Th, Tbody, Td } from '@patternfly/react-table';
import { Layout } from '../components/Layout';
import { PromptModal } from '../components/PromptModal';
import { promptsApi, PromptTemplate, PromptVariable } from '../api/prompts';
import { HelpTooltip } from '../components/help/HelpTooltip';

export function PromptsPage() {
  const [prompts, setPrompts] = useState<PromptTemplate[]>([]);
  const [showModal, setShowModal] = useState(false);
  const [editingTemplate, setEditingTemplate] = useState<PromptTemplate | undefined>(undefined);
  const [expandedVersions, setExpandedVersions] = useState<Set<string>>(new Set());

  const loadPrompts = () => {
    promptsApi.list().then(setPrompts).catch(console.error);
  };

  useEffect(() => {
    loadPrompts();
  }, []);

  const handleCreate = () => {
    setEditingTemplate(undefined);
    setShowModal(true);
  };

  const handleEdit = (template: PromptTemplate) => {
    setEditingTemplate(template);
    setShowModal(true);
  };

  const handleSave = async (data: { name: string; command: string; content: string; tags: string[]; variables: PromptVariable[] }) => {
    try {
      if (editingTemplate) {
        await promptsApi.update(editingTemplate.id, {
          command: data.command,
          content: data.content,
          tags: data.tags,
          variables: data.variables,
        });
      } else {
        await promptsApi.create({
          name: data.name,
          command: data.command,
          content: data.content,
          tags: data.tags,
          variables: data.variables,
          is_enabled: true,
        });
      }
      loadPrompts();
    } catch (err) {
      console.error('Save failed:', err);
      alert('Failed to save template');
    }
  };

  const handleDelete = async (id: string, name: string) => {
    if (!confirm(`Delete template "${name}"? This will remove all versions.`)) return;
    try {
      await promptsApi.delete(id);
      loadPrompts();
    } catch (err) {
      console.error('Delete failed:', err);
    }
  };

  const handleToggleEnabled = async (template: PromptTemplate) => {
    try {
      await promptsApi.update(template.id, { is_enabled: !template.is_enabled });
      loadPrompts();
    } catch (err) {
      console.error('Toggle failed:', err);
    }
  };

  const toggleVersionHistory = (name: string) => {
    setExpandedVersions(prev => {
      const next = new Set(prev);
      if (next.has(name)) {
        next.delete(name);
      } else {
        next.add(name);
      }
      return next;
    });
  };

  // Group by name, show latest version in main row
  const grouped = prompts.reduce((acc, p) => {
    if (!acc[p.name]) {
      acc[p.name] = [];
    }
    acc[p.name].push(p);
    return acc;
  }, {} as Record<string, PromptTemplate[]>);

  return (
    <Layout>
      <PageSection>
        <Toolbar>
          <ToolbarContent>
            <ToolbarItem>
              <h1 style={{ display: 'flex', alignItems: 'center', gap: '0.5rem' }}>
                Prompt Templates
                <HelpTooltip
                  sectionId="prompt-templates"
                  description="Create reusable message patterns with variables. Use slash commands like /code-review to invoke templates in chat."
                />
              </h1>
            </ToolbarItem>
            <ToolbarItem variant="separator" />
            <ToolbarItem>
              <Button variant="primary" onClick={handleCreate}>Create</Button>
            </ToolbarItem>
          </ToolbarContent>
        </Toolbar>

        <Table variant="compact">
          <Thead>
            <Tr>
              <Th>Name</Th>
              <Th>Command</Th>
              <Th>Version</Th>
              <Th>Tags</Th>
              <Th>Status</Th>
              <Th>Actions</Th>
            </Tr>
          </Thead>
          <Tbody>
            {Object.keys(grouped).length === 0 && (
              <Tr>
                <Td colSpan={6} style={{ textAlign: 'center', padding: '2rem', color: '#6a6e73' }}>
                  No prompt templates. Click "Create" to add one.
                </Td>
              </Tr>
            )}
            {Object.entries(grouped).map(([name, versions]) => {
              const latest = versions[0];
              const hasOlderVersions = versions.length > 1;
              const showHistory = expandedVersions.has(name);

              return (
                <>
                  <Tr key={latest.id}>
                    <Td>
                      {latest.name}
                      {hasOlderVersions && (
                        <Button
                          variant="link"
                          size="sm"
                          onClick={() => toggleVersionHistory(name)}
                          style={{ marginLeft: '0.5rem', fontSize: '0.75rem' }}
                        >
                          {showHistory ? 'Hide' : 'Show'} {versions.length - 1} older version{versions.length - 1 !== 1 ? 's' : ''}
                        </Button>
                      )}
                    </Td>
                    <Td>
                      <code style={{ fontSize: '0.875rem', color: '#0066cc' }}>
                        /{latest.command || '—'}
                      </code>
                    </Td>
                    <Td>v{latest.version}</Td>
                    <Td>{latest.tags?.join(', ') || '—'}</Td>
                    <Td>
                      <Label color={latest.is_enabled ? 'green' : 'grey'}>
                        {latest.is_enabled ? 'Enabled' : 'Disabled'}
                      </Label>
                    </Td>
                    <Td>
                      <div style={{ display: 'flex', gap: '0.5rem', alignItems: 'center' }}>
                        <Switch
                          id={`toggle-${latest.id}`}
                          aria-label="Enable/disable"
                          isChecked={latest.is_enabled}
                          onChange={() => handleToggleEnabled(latest)}
                        />
                        <Button variant="link" size="sm" onClick={() => handleEdit(latest)}>
                          Edit
                        </Button>
                        <Button variant="link" isDanger size="sm" onClick={() => handleDelete(latest.id, latest.name)}>
                          Delete
                        </Button>
                      </div>
                    </Td>
                  </Tr>

                  {showHistory && versions.slice(1).map(old => (
                    <Tr key={old.id} style={{ backgroundColor: '#f5f5f5' }}>
                      <Td style={{ paddingLeft: '2rem', fontSize: '0.875rem', color: '#6a6e73' }}>
                        (older version)
                      </Td>
                      <Td>
                        <code style={{ fontSize: '0.875rem', color: '#6a6e73' }}>
                          /{old.command || '—'}
                        </code>
                      </Td>
                      <Td>v{old.version}</Td>
                      <Td>{old.tags?.join(', ') || '—'}</Td>
                      <Td>—</Td>
                      <Td style={{ fontSize: '0.75rem', color: '#6a6e73' }}>
                        {new Date(old.created_at).toLocaleString()}
                      </Td>
                    </Tr>
                  ))}
                </>
              );
            })}
          </Tbody>
        </Table>

        {showModal && (
          <PromptModal
            isOpen={showModal}
            onClose={() => setShowModal(false)}
            onSave={handleSave}
            template={editingTemplate}
          />
        )}
      </PageSection>
    </Layout>
  );
}

