import { useEffect, useState } from 'react';
import {
  Button,
  Form,
  FormGroup,
  Label,
  TextArea,
  TextInput,
} from '@patternfly/react-core';
import { PromptTemplate, PromptVariable } from '../api/prompts';
import { Workspace } from '../api/workspaces';
import { VariableEditor } from './VariableEditor';
import { PromptTestPanel } from './PromptTestPanel';

interface PromptDetailPanelProps {
  template?: PromptTemplate;
  allVersions?: PromptTemplate[];
  isEditing: boolean;
  onEdit: () => void;
  onCancelEdit: () => void;
  onSave: (data: { name: string; command: string; content: string; tags: string[]; variables: PromptVariable[]; workspace_id?: string }) => void;
  onDelete?: (id: string, name: string) => void;
  onToggleEnabled?: (template: PromptTemplate) => void;
  workspaces: Workspace[];
}

export function PromptDetailPanel({
  template,
  allVersions,
  isEditing,
  onEdit,
  onCancelEdit,
  onSave,
  onDelete,
  onToggleEnabled,
  workspaces,
}: PromptDetailPanelProps): React.JSX.Element {
  const [showVersions, setShowVersions] = useState(false);
  const [showTestPanel, setShowTestPanel] = useState(false);
  const [name, setName] = useState('');
  const [command, setCommand] = useState('');
  const [content, setContent] = useState('');
  const [tags, setTags] = useState('');
  const [variables, setVariables] = useState<PromptVariable[]>([]);
  const [workspaceId, setWorkspaceId] = useState('');

  // Populate form when switching to edit mode or template changes
  useEffect(() => {
    if (template && isEditing) {
      setName(template.name);
      setCommand(template.command || '');
      setContent(template.content);
      setTags(template.tags?.join(', ') || '');
      setVariables(template.variables || []);
      setWorkspaceId(template.workspace_id || '');
    } else if (!template && isEditing) {
      // Create mode — empty fields
      setName('');
      setCommand('');
      setContent('');
      setTags('');
      setVariables([]);
      setWorkspaceId('');
    }
  }, [template, isEditing]);

  // Auto-generate command from name (create mode only)
  useEffect(() => {
    if (isEditing && !template && name) {
      const generated = name
        .toLowerCase()
        .replace(/[^a-z0-9-]+/g, '-')
        .replace(/^-+|-+$/g, '')
        .replace(/-+/g, '-')
        .substring(0, 32);
      setCommand(generated);
    }
  }, [name, template, isEditing]);

  const handleSubmit = (): void => {
    if (!name.trim() || !content.trim()) {
      alert('Name and content are required');
      return;
    }
    onSave({
      name: name.trim(),
      command: command.trim() || name.toLowerCase().replace(/\s+/g, '-'),
      content: content.trim(),
      tags: tags.split(',').map(t => t.trim()).filter(Boolean),
      variables,
      workspace_id: workspaceId || undefined,
    });
  };

  // Edit mode — inline form
  if (isEditing) {
    return (
      <div style={{ padding: '1.5rem' }}>
        <h2 style={{ margin: '0 0 1.5rem', fontSize: '1.25rem' }}>
          {template ? 'Edit Prompt' : 'Create Prompt'}
        </h2>
        <Form>
          <FormGroup label="Name" isRequired fieldId="prompt-name">
            <TextInput
              id="prompt-name"
              aria-label="Name"
              value={name}
              onChange={(_e, val) => setName(val)}
              placeholder="e.g., Code Review"
            />
          </FormGroup>

          <FormGroup label="Slash Command" fieldId="prompt-command">
            <TextInput
              id="prompt-command"
              value={command}
              onChange={(_e, val) => setCommand(val)}
              placeholder="e.g., review"
            />
            <div style={{ fontSize: '0.875rem', color: 'var(--pf-t--global--text--color--subtle)', marginTop: '0.25rem' }}>
              Users will type /{command} to invoke this template
            </div>
          </FormGroup>

          <FormGroup label="Content" isRequired fieldId="prompt-content">
            <TextArea
              id="prompt-content"
              aria-label="Content"
              value={content}
              onChange={(_e, val) => setContent(val)}
              placeholder="Template content with {{variables}}"
              rows={8}
            />
          </FormGroup>

          <FormGroup label="Tags" fieldId="prompt-tags">
            <TextInput
              id="prompt-tags"
              value={tags}
              onChange={(_e, val) => setTags(val)}
              placeholder="tag1, tag2, tag3"
            />
          </FormGroup>

          {!template && (
            <FormGroup label="Workspace" fieldId="prompt-workspace">
              <select
                id="prompt-workspace"
                aria-label="Workspace"
                value={workspaceId}
                onChange={(e) => setWorkspaceId(e.target.value)}
                style={{ width: '100%', padding: '0.5rem', borderRadius: '4px', border: '1px solid var(--pf-t--global--border--color--default)' }}
              >
                <option value="">None (Global)</option>
                {workspaces.map(ws => (
                  <option key={ws.id} value={ws.id}>{ws.name}</option>
                ))}
              </select>
            </FormGroup>
          )}

          <FormGroup label="Variables" fieldId="prompt-variables">
            <VariableEditor variables={variables} onChange={setVariables} />
          </FormGroup>
        </Form>

        <div style={{ display: 'flex', gap: '0.5rem', marginTop: '1.5rem' }}>
          <Button variant="primary" onClick={handleSubmit}>
            {template ? 'Save (creates new version)' : 'Save Draft'}
          </Button>
          <Button variant="link" onClick={onCancelEdit}>Cancel</Button>
        </div>
      </div>
    );
  }

  // View mode (template is guaranteed non-null when not editing)
  if (!template) return <></>;

  return (
    <div style={{ padding: '1.5rem' }}>
      {/* Header */}
      <div style={{ marginBottom: '1.5rem' }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: '0.75rem', marginBottom: '0.5rem' }}>
          <h2 style={{ margin: 0, fontSize: '1.25rem' }}>{template.name}</h2>
          <Label color={template.is_enabled ? 'green' : 'grey'}>
            {template.is_enabled ? 'Enabled' : 'Disabled'}
          </Label>
        </div>
        <div style={{ display: 'flex', gap: '1rem', color: 'var(--pf-t--global--text--color--subtle)', fontSize: '0.875rem' }}>
          <span>Command: <code style={{ color: 'var(--pf-t--global--text--color--brand--default)' }}>/{template.command || '—'}</code></span>
          <span>Version: v{template.version}</span>
          {template.workspace_id && <span>Workspace-scoped</span>}
        </div>
      </div>

      {/* Enable/Disable action */}
      {onToggleEnabled && (
        <div style={{ marginBottom: '1.5rem', padding: '0.75rem', background: 'var(--pf-t--global--background--color--secondary--default)', borderRadius: '6px' }}>
          {template.is_enabled ? (
            <div style={{ display: 'flex', alignItems: 'center', gap: '0.75rem' }}>
              <Label color="green">Enabled</Label>
              <span style={{ fontSize: '0.875rem', color: 'var(--pf-t--global--text--color--subtle)' }}>
                {template.workspace_id
                  ? 'This prompt is enabled but has limited chat visibility (workspace-scoped).'
                  : 'This prompt is published for chat use.'}
              </span>
              <Button variant="link" size="sm" onClick={() => onToggleEnabled(template)}>Disable</Button>
            </div>
          ) : (
            <div style={{ display: 'flex', alignItems: 'center', gap: '0.75rem' }}>
              <Button variant="primary" onClick={() => onToggleEnabled(template)}>
                Enable — publish for chat use
              </Button>
              {template.workspace_id && (
                <span style={{ fontSize: '0.8rem', color: 'var(--pf-t--global--text--color--subtle)' }}>
                  Workspace-scoped prompts have limited chat visibility.
                </span>
              )}
            </div>
          )}
        </div>
      )}

      {/* Actions */}
      <div style={{ display: 'flex', gap: '0.5rem', marginBottom: '1.5rem' }}>
        <Button variant="secondary" size="sm" onClick={onEdit}>Edit</Button>
        <Button variant="secondary" size="sm" onClick={() => setShowTestPanel(!showTestPanel)}>
          {showTestPanel ? 'Close Test' : 'Test'}
        </Button>
        {onDelete && (
          <Button variant="link" size="sm" isDanger onClick={() => onDelete(template.id, template.name)}>Delete</Button>
        )}
      </div>

      {/* Template content */}
      <div style={{ marginBottom: '1.5rem' }}>
        <h3 style={{ fontSize: '0.875rem', fontWeight: 600, marginBottom: '0.5rem', color: 'var(--pf-t--global--text--color--subtle)', textTransform: 'uppercase', letterSpacing: '0.05em' }}>Template Content</h3>
        <pre style={{ background: 'var(--pf-t--global--background--color--secondary--default)', padding: '1rem', borderRadius: '6px', whiteSpace: 'pre-wrap', fontSize: '0.875rem', border: '1px solid var(--pf-t--global--border--color--default)', margin: 0 }}>
          {template.content}
        </pre>
      </div>

      {/* Variables */}
      {template.variables && template.variables.length > 0 && (
        <div style={{ marginBottom: '1.5rem' }}>
          <h3 style={{ fontSize: '0.875rem', fontWeight: 600, marginBottom: '0.5rem', color: 'var(--pf-t--global--text--color--subtle)', textTransform: 'uppercase', letterSpacing: '0.05em' }}>Variables</h3>
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: '0.5rem' }}>
            {template.variables.map(v => (
              <Label key={v.name} color="blue">
                {v.name} ({v.type}){v.required ? ' *' : ''}
              </Label>
            ))}
          </div>
        </div>
      )}

      {/* Tags */}
      {template.tags && template.tags.length > 0 && (
        <div style={{ marginBottom: '1.5rem' }}>
          <h3 style={{ fontSize: '0.875rem', fontWeight: 600, marginBottom: '0.5rem', color: 'var(--pf-t--global--text--color--subtle)', textTransform: 'uppercase', letterSpacing: '0.05em' }}>Tags</h3>
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: '0.5rem' }}>
            {template.tags.map(tag => (
              <Label key={tag}>{tag}</Label>
            ))}
          </div>
        </div>
      )}

      {/* Metadata */}
      <div style={{ color: 'var(--pf-t--global--text--color--subtle)', fontSize: '0.8rem', marginBottom: '1.5rem' }}>
        Created: {new Date(template.created_at).toLocaleString()}
        {template.created_by && <span> by {template.created_by}</span>}
      </div>

      {/* Version history */}
      {allVersions && allVersions.length > 1 && (
        <div>
          <Button variant="link" size="sm" onClick={() => setShowVersions(!showVersions)} style={{ padding: 0 }}>
            {showVersions ? 'Hide' : 'Show'} {allVersions.length - 1} older version{allVersions.length - 1 !== 1 ? 's' : ''}
          </Button>
          {showVersions && (
            <div style={{ marginTop: '0.75rem' }}>
              {allVersions.slice(1).map(old => (
                <div key={old.id} style={{ padding: '0.5rem 0.75rem', background: 'var(--pf-t--global--background--color--secondary--default)', borderRadius: '4px', marginBottom: '0.5rem', fontSize: '0.875rem' }}>
                  <div style={{ display: 'flex', gap: '1rem', color: 'var(--pf-t--global--text--color--subtle)' }}>
                    <span>v{old.version}</span>
                    <span>{new Date(old.created_at).toLocaleString()}</span>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      {/* Test preview panel */}
      {showTestPanel && (
        <PromptTestPanel template={template} onClose={() => setShowTestPanel(false)} />
      )}
    </div>
  );
}
