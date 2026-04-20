import { useEffect, useState } from 'react';
import {
  Button, Label, PageSection, TextInput, Modal, ModalBody, ModalHeader, ModalFooter,
  Alert, Checkbox, ClipboardCopy,
} from '@patternfly/react-core';
import { Layout } from '../components/Layout';
import { tokensApi, PAT } from '../api/tokens';
import { HelpTooltip } from '../components/help/HelpTooltip';

export function TokensPage() {
  const [tokens, setTokens] = useState<PAT[]>([]);
  const [showCreate, setShowCreate] = useState(false);
  const [newName, setNewName] = useState('');
  const [selectedScopes, setSelectedScopes] = useState<string[]>([]);
  const [createdToken, setCreatedToken] = useState<string | null>(null);

  const loadTokens = () => tokensApi.list().then(setTokens).catch(console.error);
  useEffect(() => { loadTokens(); }, []);

  const availableScopes = ['chat:read', 'chat:write', 'admin:read', 'admin:write'];

  const handleCreate = async () => {
    const result = await tokensApi.create({ name: newName, scopes: selectedScopes });
    setCreatedToken(result.token || null);
    setNewName('');
    setSelectedScopes([]);
    setShowCreate(false);
    loadTokens();
  };

  const handleRevoke = async (id: string) => {
    await tokensApi.revoke(id);
    loadTokens();
  };

  return (
    <Layout>
      <PageSection>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '1.5rem' }}>
          <h1 style={{ display: 'flex', alignItems: 'center', gap: '0.5rem' }}>
            Personal Access Tokens
            <HelpTooltip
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

        <table style={{ width: '100%', borderCollapse: 'collapse', background: 'white', borderRadius: '8px' }}>
          <thead>
            <tr style={{ borderBottom: '2px solid #d2d2d2', textAlign: 'left' }}>
              <th style={{ padding: '0.75rem' }}>Name</th>
              <th style={{ padding: '0.75rem' }}>Scopes</th>
              <th style={{ padding: '0.75rem' }}>Created</th>
              <th style={{ padding: '0.75rem' }}>Last Used</th>
              <th style={{ padding: '0.75rem' }}>Actions</th>
            </tr>
          </thead>
          <tbody>
            {tokens.map(t => (
              <tr key={t.id} style={{ borderBottom: '1px solid #d2d2d2' }}>
                <td style={{ padding: '0.75rem', fontWeight: 500 }}>{t.name}</td>
                <td style={{ padding: '0.75rem' }}>
                  {t.scopes?.map(s => <Label key={s} style={{ marginRight: '4px' }}>{s}</Label>)}
                </td>
                <td style={{ padding: '0.75rem' }}>{new Date(t.created_at).toLocaleDateString()}</td>
                <td style={{ padding: '0.75rem' }}>{t.last_used_at ? new Date(t.last_used_at).toLocaleString() : '—'}</td>
                <td style={{ padding: '0.75rem' }}>
                  <Button variant="link" size="sm" isDanger onClick={() => handleRevoke(t.id)}>Revoke</Button>
                </td>
              </tr>
            ))}
            {tokens.length === 0 && (
              <tr><td colSpan={5} style={{ padding: '2rem', textAlign: 'center', color: '#6a6e73' }}>No tokens created</td></tr>
            )}
          </tbody>
        </table>

        {showCreate && (
          <Modal isOpen={showCreate} onClose={() => setShowCreate(false)} variant="small">
            <ModalHeader title="Create Personal Access Token" />
            <ModalBody>
              <div style={{ marginBottom: '1rem' }}>
                <label style={{ display: 'block', marginBottom: '0.25rem', fontWeight: 500 }}>Token Name</label>
                <TextInput value={newName} onChange={(_e, val) => setNewName(val)} placeholder="e.g., CI Bot" aria-label="Token name" />
              </div>
              <div>
                <label style={{ display: 'block', marginBottom: '0.5rem', fontWeight: 500 }}>Scopes</label>
                {availableScopes.map(scope => (
                  <Checkbox
                    key={scope}
                    id={`scope-${scope}`}
                    label={scope}
                    isChecked={selectedScopes.includes(scope)}
                    onChange={(_e, checked) => {
                      setSelectedScopes(prev => checked ? [...prev, scope] : prev.filter(s => s !== scope));
                    }}
                  />
                ))}
              </div>
            </ModalBody>
            <ModalFooter>
              <Button variant="primary" onClick={handleCreate} isDisabled={!newName.trim() || selectedScopes.length === 0}>Create</Button>
              <Button variant="link" onClick={() => setShowCreate(false)}>Cancel</Button>
            </ModalFooter>
          </Modal>
        )}
      </PageSection>
    </Layout>
  );
}
