import { Fragment, useEffect, useState } from 'react';
import { Button, Label, Modal, ModalBody, ModalFooter, ModalHeader, Switch, TextInput } from '@patternfly/react-core';
import { ChevronDownIcon, ChevronRightIcon } from '@patternfly/react-icons';
import { adminApi, type Provider, type ProviderModel } from '../../api/admin';
import { ProviderWizard, type WizardData } from './ProviderWizard';
import { ProviderEditModal } from './ProviderEditModal';

export function ProviderList(): React.JSX.Element {
  const [providers, setProviders] = useState<Provider[]>([]);
  const [wizardOpen, setWizardOpen] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<Provider | null>(null);
  const [editTarget, setEditTarget] = useState<Provider | null>(null);
  const [refreshingId, setRefreshingId] = useState<string | null>(null);
  const [expandedProviders, setExpandedProviders] = useState<Map<string, ProviderModel[]>>(new Map());
  const [editingModel, setEditingModel] = useState<{ providerId: string; modelId: string } | null>(null);
  const [editValues, setEditValues] = useState<{ displayName: string; maxContextTokens: string; costPerInputToken: string; costPerOutputToken: string }>({ displayName: '', maxContextTokens: '', costPerInputToken: '', costPerOutputToken: '' });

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
          cost_per_input_token: m.costPerInputToken,
          cost_per_output_token: m.costPerOutputToken,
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

  const handleExpandProvider = (providerId: string): void => {
    if (expandedProviders.has(providerId)) {
      const next = new Map(expandedProviders);
      next.delete(providerId);
      setExpandedProviders(next);
    } else {
      adminApi.listProviderModels(providerId).then(models => {
        const next = new Map(expandedProviders);
        next.set(providerId, models);
        setExpandedProviders(next);
      }).catch(console.error);
    }
  };

  const handleToggleModel = (providerId: string, modelId: string, currentState: boolean): void => {
    const models = expandedProviders.get(providerId);
    if (!models) return;
    const model = models.find(m => m.model_id === modelId);
    if (!model) return;

    adminApi.updateModel(providerId, modelId, {
      display_name: model.display_name,
      max_context_tokens: model.max_context_tokens,
      is_enabled: !currentState,
      cost_per_input_token: model.cost_per_input_token?.toString(),
      cost_per_output_token: model.cost_per_output_token?.toString(),
    }).then(() => {
      const updated = models.map(m =>
        m.model_id === modelId ? { ...m, is_enabled: !currentState } : m
      );
      const next = new Map(expandedProviders);
      next.set(providerId, updated);
      setExpandedProviders(next);
    }).catch(console.error);
  };

  const handleEditModel = (providerId: string, modelId: string): void => {
    const models = expandedProviders.get(providerId);
    if (!models) return;
    const model = models.find(m => m.model_id === modelId);
    if (!model) return;

    setEditingModel({ providerId, modelId });
    setEditValues({
      displayName: model.display_name,
      maxContextTokens: model.max_context_tokens?.toString() || '',
      costPerInputToken: model.cost_per_input_token?.toString() || '',
      costPerOutputToken: model.cost_per_output_token?.toString() || '',
    });
  };

  const handleSaveModel = (): void => {
    if (!editingModel) return;
    const { providerId, modelId } = editingModel;
    const models = expandedProviders.get(providerId);
    if (!models) return;
    const model = models.find(m => m.model_id === modelId);
    if (!model) return;

    const maxTokens = editValues.maxContextTokens ? parseInt(editValues.maxContextTokens, 10) : undefined;

    adminApi.updateModel(providerId, modelId, {
      display_name: editValues.displayName,
      max_context_tokens: maxTokens,
      is_enabled: model.is_enabled,
      cost_per_input_token: editValues.costPerInputToken || undefined,
      cost_per_output_token: editValues.costPerOutputToken || undefined,
    }).then(() => {
      const costIn = editValues.costPerInputToken ? parseFloat(editValues.costPerInputToken) : undefined;
      const costOut = editValues.costPerOutputToken ? parseFloat(editValues.costPerOutputToken) : undefined;
      const updated = models.map(m =>
        m.model_id === modelId
          ? { ...m, display_name: editValues.displayName, max_context_tokens: maxTokens, cost_per_input_token: costIn, cost_per_output_token: costOut }
          : m
      );
      const next = new Map(expandedProviders);
      next.set(providerId, updated);
      setExpandedProviders(next);
      setEditingModel(null);
    }).catch(console.error);
  };

  return (
    <div>
      <div style={{ display: 'flex', justifyContent: 'flex-end', marginBottom: '1rem' }}>
        <Button onClick={() => setWizardOpen(true)}>Add Provider</Button>
      </div>

      <ProviderWizard isOpen={wizardOpen} onClose={() => setWizardOpen(false)} onSave={handleWizardSave} />
      {editTarget && (
        <ProviderEditModal
          isOpen={true}
          provider={editTarget}
          onClose={() => setEditTarget(null)}
          onSave={() => { reload(); setEditTarget(null); }}
        />
      )}

      <table style={{ width: '100%', borderCollapse: 'collapse' }}>
        <thead>
          <tr style={{ borderBottom: '2px solid var(--pf-t--global--border--color--default)', textAlign: 'left' }}>
            <th style={{ padding: '0.5rem', width: '30px' }}></th>
            <th style={{ padding: '0.5rem' }}>Name</th>
            <th style={{ padding: '0.5rem' }}>Type</th>
            <th style={{ padding: '0.5rem' }}>Status</th>
            <th style={{ padding: '0.5rem' }}>Actions</th>
          </tr>
        </thead>
        <tbody>
          {providers.map((p) => {
            const isExpanded = expandedProviders.has(p.id);
            const models = expandedProviders.get(p.id) || [];
            return (
              <Fragment key={p.id}>
                <tr style={{ borderBottom: '1px solid var(--pf-t--global--border--color--default)' }}>
                  <td style={{ padding: '0.5rem', cursor: 'pointer' }} onClick={() => handleExpandProvider(p.id)}>
                    {isExpanded ? <ChevronDownIcon /> : <ChevronRightIcon />}
                  </td>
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
                    <Button variant="link" size="sm" onClick={() => setEditTarget(p)}>
                      Edit
                    </Button>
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
                {isExpanded && models.length > 0 && (
                  <tr key={`${p.id}-models`}>
                    <td></td>
                    <td colSpan={4} style={{ padding: '0 0.5rem 0.5rem 2rem' }}>
                      <div style={{ backgroundColor: 'var(--pf-t--global--background--color--secondary--default)', padding: '0.5rem', borderRadius: '4px' }}>
                        <strong style={{ fontSize: '0.9rem' }}>Models</strong>
                        {models.map(m => {
                          const isEditing = editingModel?.providerId === p.id && editingModel?.modelId === m.model_id;
                          return (
                            <div key={m.model_id} style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', padding: '0.25rem 0', borderBottom: '1px solid var(--pf-t--global--border--color--default)' }}>
                              <Switch
                                id={`model-${m.id}`}
                                aria-label={`Toggle ${m.model_id}`}
                                isChecked={m.is_enabled}
                                onChange={() => handleToggleModel(p.id, m.model_id, m.is_enabled)}
                              />
                              {isEditing ? (
                                <>
                                  <TextInput
                                    value={editValues.displayName}
                                    onChange={(_e, v) => setEditValues({ ...editValues, displayName: v })}
                                    style={{ width: '200px', fontSize: '0.85rem' }}
                                    aria-label="Display name"
                                  />
                                  <TextInput
                                    value={editValues.maxContextTokens}
                                    onChange={(_e, v) => setEditValues({ ...editValues, maxContextTokens: v.replace(/\D/g, '') })}
                                    placeholder="Max tokens"
                                    style={{ width: '120px', fontSize: '0.85rem' }}
                                    aria-label="Max context tokens"
                                  />
                                  <TextInput
                                    value={editValues.costPerInputToken}
                                    onChange={(_e, v) => setEditValues({ ...editValues, costPerInputToken: v })}
                                    placeholder="Input cost"
                                    style={{ width: '110px', fontSize: '0.85rem' }}
                                    aria-label="Cost per input token"
                                  />
                                  <TextInput
                                    value={editValues.costPerOutputToken}
                                    onChange={(_e, v) => setEditValues({ ...editValues, costPerOutputToken: v })}
                                    placeholder="Output cost"
                                    style={{ width: '110px', fontSize: '0.85rem' }}
                                    aria-label="Cost per output token"
                                  />
                                  <Button size="sm" onClick={handleSaveModel}>Save</Button>
                                  <Button size="sm" variant="link" onClick={() => setEditingModel(null)}>Cancel</Button>
                                </>
                              ) : (
                                <>
                                  <span style={{ flex: 1, fontSize: '0.85rem' }}>{m.display_name}</span>
                                  <span style={{ fontSize: '0.85rem', color: 'var(--pf-t--global--text--color--subtle)', minWidth: '120px' }}>
                                    {m.max_context_tokens ? `${m.max_context_tokens.toLocaleString()} tokens` : 'No limit set'}
                                  </span>
                                  <span style={{ fontSize: '0.85rem', minWidth: '160px', color: (m.cost_per_input_token != null && m.cost_per_output_token != null) ? 'var(--pf-t--global--text--color--subtle)' : 'var(--pf-t--global--text--color--status--danger--default)' }}>
                                    {m.cost_per_input_token != null && m.cost_per_output_token != null
                                      ? `$${(m.cost_per_input_token * 1_000_000).toFixed(2)} / $${(m.cost_per_output_token * 1_000_000).toFixed(2)} per 1M`
                                      : 'No pricing set'}
                                  </span>
                                  <Button variant="link" size="sm" onClick={() => handleEditModel(p.id, m.model_id)}>
                                    Edit
                                  </Button>
                                </>
                              )}
                            </div>
                          );
                        })}
                      </div>
                    </td>
                  </tr>
                )}
              </Fragment>
            );
          })}
          {providers.length === 0 && (
            <tr>
              <td colSpan={5} style={{ padding: '2rem', textAlign: 'center', color: 'var(--pf-t--global--text--color--subtle)' }}>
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
