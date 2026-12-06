import { useEffect, useState } from 'react';
import {
  Button, Label, PageSection, TextInput, Modal, ModalBody, ModalHeader, ModalFooter,
  Alert, Checkbox, ClipboardCopy,
} from '@patternfly/react-core';
import { Layout } from '../components/Layout';
import { tokensApi, PAT } from '../api/tokens';
import { HelpPopover } from '../components/help/HelpPopover';

const SCOPE_DESCRIPTIONS: Record<string, string> = {
  'chat:read': 'Read conversations, messages, prompts, and feedback',
  'chat:write': 'Send messages and mutate conversation-scoped resources',
  'workspace:read': 'View workspaces and integrations',
  'workspace:write': 'Manage workspaces and integrations',
  'documents:read': 'Read workspace documents',
  'documents:write': 'Upload and delete workspace documents',
  'agents:read': 'View agents, blueprints, runs, and schedules',
  'agents:write': 'Create and operate agents, blueprints, runs, and schedules',
  'tokens:read': 'List your personal access tokens',
  'tokens:write': 'Create and revoke personal access tokens',
  'profile:write': 'Update your own profile preferences',
  'admin:read': 'View system settings, users, and audit logs',
  'admin:write': 'Modify system settings, manage users and providers',
};

export function TokensPage(): React.JSX.Element {
  const [tokens, setTokens] = useState<PAT[]>([]);
  const [showCreate, setShowCreate] = useState(false);
  const [newName, setNewName] = useState('');
  const [selectedScopes, setSelectedScopes] = useState<string[]>([]);
  const [createdToken, setCreatedToken] = useState<string | null>(null);
  const [revokeTarget, setRevokeTarget] = useState<PAT | null>(null);

  const loadTokens = (): void => { tokensApi.list().then(setTokens).catch(console.error); };
  useEffect(() => { loadTokens(); }, []);

  const availableScopes = Object.keys(SCOPE_DESCRIPTIONS);

  const handleCreate = async (): Promise<void> => {
    const result = await tokensApi.create({ name: newName, scopes: selectedScopes });
    setCreatedToken(result.token || null);
    setNewName('');
    setSelectedScopes([]);
    setShowCreate(false);
    loadTokens();
  };

  const handleRevoke = async (): Promise<void> => {
    if (!revokeTarget) return;
    await tokensApi.revoke(revokeTarget.id);
    setRevokeTarget(null);
    loadTokens();
  };

  return (
    <Layout>
      <PageSection>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '1.5rem' }}>
          <h1 style={{ display: 'flex', alignItems: 'center', gap: '0.5rem' }}>
            Personal Access Tokens
            <HelpPopover
              sectionId="personal-access-tokens"
              description="Create API tokens for programmatic access. Treat them like passwords and copy immediately — they're shown only once."
            />
          </h1>
          <Button variant="primary" onClick={() => setShowCreate(true)}>Create Token</Button>
        </div>

        {createdToken && (
          <Alert variant="success" title="Token created — copy it now, it won't be shown again" isInline style={{ marginBottom: '1rem' }}>
            <ClipboardCopy isReadOnly>{createdToken}</ClipboardCopy>
          </Alert>
        )}

        <table style={{ width: '100%', borderCollapse: 'collapse', background: 'var(--pf-t--global--background--color--primary--default)', borderRadius: '8px' }}>
          <thead>
            <tr style={{ borderBottom: '2px solid var(--pf-t--global--border--color--default)', textAlign: 'left' }}>
              <th style={{ padding: '0.75rem' }}>Name</th>
              <th style={{ padding: '0.75rem' }}>Scopes</th>
              <th style={{ padding: '0.75rem' }}>Created</th>
              <th style={{ padding: '0.75rem' }}>Last Used</th>
              <th style={{ padding: '0.75rem' }}>Actions</th>
            </tr>
          </thead>
          <tbody>
            {tokens.map(t => (
              <tr key={t.id} style={{ borderBottom: '1px solid var(--pf-t--global--border--color--default)' }}>
                <td style={{ padding: '0.75rem', fontWeight: 500 }}>{t.name}</td>
                <td style={{ padding: '0.75rem' }}>
                  {t.scopes?.map(s => <Label key={s} style={{ marginRight: '4px' }}>{s}</Label>)}
                </td>
                <td style={{ padding: '0.75rem' }}>{new Date(t.created_at).toLocaleDateString()}</td>
                <td style={{ padding: '0.75rem' }}>{t.last_used_at ? new Date(t.last_used_at).toLocaleString() : '—'}</td>
                <td style={{ padding: '0.75rem' }}>
                  <Button variant="link" size="sm" isDanger onClick={() => setRevokeTarget(t)}>Revoke</Button>
                </td>
              </tr>
            ))}
            {tokens.length === 0 && (
              <tr><td colSpan={5} style={{ padding: '2rem', textAlign: 'center', color: 'var(--pf-t--global--text--color--subtle)' }}>No tokens created</td></tr>
            )}
          </tbody>
        </table>

        {/* Create Token Modal */}
        {showCreate && (
          <Modal isOpen={showCreate} onClose={() => setShowCreate(false)} variant="small">
            <ModalHeader title="Create Personal Access Token" />
            <ModalBody>
              <div style={{ marginBottom: '1rem' }}>
                <label style={{ display: 'block', marginBottom: '0.25rem', fontWeight: 500 }}>Token Name</label>
                <TextInput value={newName} onChange={(_e, val) => setNewName(val)} placeholder="e.g., CI Bot" aria-label="Token name" />
              </div>
              <div>
                <label style={{ display: 'block', marginBottom: '0.25rem', fontWeight: 500 }}>Scopes</label>
                <p style={{ color: 'var(--pf-t--global--text--color--subtle)', fontSize: '0.875rem', marginBottom: '0.75rem' }}>
                  Choose only the access this token needs.
                </p>
                {availableScopes.map(scope => (
                  <div key={scope} style={{ marginBottom: '0.75rem' }}>
                    <Checkbox
                      id={`scope-${scope}`}
                      label={scope}
                      isChecked={selectedScopes.includes(scope)}
                      onChange={(_e, checked) => {
                        setSelectedScopes(prev => checked ? [...prev, scope] : prev.filter(s => s !== scope));
                      }}
                    />
                    <div style={{ paddingLeft: '1.75rem', fontSize: '0.8rem', color: 'var(--pf-t--global--text--color--subtle)', marginTop: '0.125rem' }}>
                      {SCOPE_DESCRIPTIONS[scope]}
                    </div>
                  </div>
                ))}
              </div>
            </ModalBody>
            <ModalFooter>
              <Button variant="primary" onClick={handleCreate} isDisabled={!newName.trim() || selectedScopes.length === 0}>Create</Button>
              <Button variant="link" onClick={() => setShowCreate(false)}>Cancel</Button>
            </ModalFooter>
          </Modal>
        )}

        {/* Revoke Confirmation Modal */}
        {revokeTarget && (
          <Modal isOpen={!!revokeTarget} onClose={() => setRevokeTarget(null)} variant="small">
            <ModalHeader title="Revoke Token" />
            <ModalBody>
              <p>
                Token <strong>{revokeTarget.name}</strong> will stop working immediately.
                Any applications using this token will lose access.
              </p>
              <p style={{ marginTop: '0.5rem', color: 'var(--pf-t--global--text--color--subtle)', fontSize: '0.875rem' }}>
                Revoked tokens cannot be restored.
              </p>
            </ModalBody>
            <ModalFooter>
              <Button variant="danger" onClick={handleRevoke}>Revoke</Button>
              <Button variant="link" onClick={() => setRevokeTarget(null)}>Cancel</Button>
            </ModalFooter>
          </Modal>
        )}
      </PageSection>
    </Layout>
  );
}
