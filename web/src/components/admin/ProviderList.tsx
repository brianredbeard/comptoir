import { useEffect, useState } from 'react';
import { Button, Label, Modal, ModalBody, ModalFooter, ModalHeader, Switch } from '@patternfly/react-core';
import { adminApi, type Provider } from '../../api/admin';
import { ProviderWizard, type WizardData } from './ProviderWizard';

export function ProviderList(): React.JSX.Element {
  const [providers, setProviders] = useState<Provider[]>([]);
  const [wizardOpen, setWizardOpen] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<Provider | null>(null);
  const [refreshingId, setRefreshingId] = useState<string | null>(null);

  const reload = (): void => {
    adminApi.listProviders().then(setProviders).catch(console.error);
  };

  useEffect(() => { reload(); }, []);

  const handleWizardSave = (data: WizardData): void => {
    const creds: Record<string, string> = {};
    if (data.credentials.api_key) creds.api_key = data.credentials.api_key;
    if (data.credentials.base_url) creds.base_url = data.credentials.base_url;
    if (data.credentials.endpoint) creds.endpoint = data.credentials.endpoint;

    adminApi.createProviderFull({
      name: data.credentials.name,
      type: data.type,
      endpoint_url: data.credentials.endpoint || data.credentials.base_url,
      credentials: creds,
      default_max_context_tokens: data.defaultContextLimit,
      models: data.models
        .filter((m) => m.enabled)
        .map((m) => ({
          model_id: m.id,
          display_name: m.displayName,
          is_enabled: true,
          max_context_tokens: m.maxContextTokens,
        })),
    }).then(reload).catch(console.error);
  };

  const handleToggleEnabled = (provider: Provider): void => {
    adminApi.setProviderEnabled(provider.id, !provider.is_enabled)
      .then(reload)
      .catch(console.error);
  };

  const handleRefresh = (id: string): void => {
    setRefreshingId(id);
    adminApi.refreshModels(id)
      .then((r) => {
        if (r.added > 0) reload();
      })
      .catch(console.error)
      .finally(() => setRefreshingId(null));
  };

  const handleDelete = (): void => {
    if (!deleteTarget) return;
    adminApi.deleteProvider(deleteTarget.id)
      .then(() => {
        setProviders((prev) => prev.filter((p) => p.id !== deleteTarget.id));
        setDeleteTarget(null);
      })
      .catch(console.error);
  };

  return (
    <div>
      <div style={{ display: 'flex', justifyContent: 'flex-end', marginBottom: '1rem' }}>
        <Button onClick={() => setWizardOpen(true)}>Add Provider</Button>
      </div>

      <ProviderWizard isOpen={wizardOpen} onClose={() => setWizardOpen(false)} onSave={handleWizardSave} />

      <table style={{ width: '100%', borderCollapse: 'collapse' }}>
        <thead>
          <tr style={{ borderBottom: '2px solid #d2d2d2', textAlign: 'left' }}>
            <th style={{ padding: '0.5rem' }}>Name</th>
            <th style={{ padding: '0.5rem' }}>Type</th>
            <th style={{ padding: '0.5rem' }}>Status</th>
            <th style={{ padding: '0.5rem' }}>Actions</th>
          </tr>
        </thead>
        <tbody>
          {providers.map((p) => (
            <tr key={p.id} style={{ borderBottom: '1px solid #d2d2d2' }}>
              <td style={{ padding: '0.5rem' }}>{p.name}</td>
              <td style={{ padding: '0.5rem' }}>
                <Label color="blue">{p.type}</Label>
              </td>
              <td style={{ padding: '0.5rem' }}>
                <Switch
                  id={`toggle-${p.id}`}
                  label={p.is_enabled ? 'Enabled' : 'Disabled'}
                  isChecked={p.is_enabled}
                  onChange={() => handleToggleEnabled(p)}
                />
              </td>
              <td style={{ padding: '0.5rem' }}>
                <Button
                  variant="link"
                  size="sm"
                  isLoading={refreshingId === p.id}
                  onClick={() => handleRefresh(p.id)}
                >
                  Refresh Models
                </Button>
                <Button
                  variant="link"
                  isDanger
                  size="sm"
                  onClick={() => setDeleteTarget(p)}
                >
                  Delete
                </Button>
              </td>
            </tr>
          ))}
          {providers.length === 0 && (
            <tr>
              <td colSpan={4} style={{ padding: '2rem', textAlign: 'center', color: '#6a6e73' }}>
                No providers configured
              </td>
            </tr>
          )}
        </tbody>
      </table>

      {/* Delete confirmation modal */}
      <Modal
        isOpen={deleteTarget !== null}
        onClose={() => setDeleteTarget(null)}
        variant="small"
        aria-label="Confirm delete"
      >
        <ModalHeader title="Delete Provider" />
        <ModalBody>
          Are you sure you want to delete <strong>{deleteTarget?.name}</strong>? This will remove all associated model configurations.
        </ModalBody>
        <ModalFooter>
          <Button variant="danger" onClick={handleDelete}>Delete</Button>
          <Button variant="link" onClick={() => setDeleteTarget(null)}>Cancel</Button>
        </ModalFooter>
      </Modal>
    </div>
  );
}
