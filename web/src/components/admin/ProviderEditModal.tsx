import { useState, useEffect } from 'react';
import {
  Modal,
  ModalBody,
  ModalHeader,
  ModalFooter,
  Button,
  FormGroup,
  TextInput,
  FormSelect,
  FormSelectOption,
  Checkbox,
  Alert,
} from '@patternfly/react-core';
import { adminApi, type Provider, type UpdateProviderRequest } from '../../api/admin';

interface ProviderEditModalProps {
  isOpen: boolean;
  provider: Provider;
  onClose: () => void;
  onSave: () => void;
}

export function ProviderEditModal({
  isOpen,
  provider,
  onClose,
  onSave,
}: ProviderEditModalProps): React.JSX.Element {
  const [name, setName] = useState('');
  const [endpointUrl, setEndpointUrl] = useState('');
  const [authMethod, setAuthMethod] = useState('api_key');
  const [updateCredentials, setUpdateCredentials] = useState(false);
  const [apiKey, setApiKey] = useState('');
  const [baseUrl, setBaseUrl] = useState('');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (isOpen) {
      setName(provider.name);
      setEndpointUrl(provider.endpoint_url || '');
      setAuthMethod('api_key');
      setUpdateCredentials(false);
      setApiKey('');
      setBaseUrl('');
      setError(null);
    }
  }, [isOpen, provider]);

  const handleSave = async (): Promise<void> => {
    setLoading(true);
    setError(null);

    const data: UpdateProviderRequest = {
      name,
      endpoint_url: endpointUrl,
      auth_method: authMethod,
    };

    if (updateCredentials) {
      const creds: Record<string, string> = {};
      if (apiKey) creds.api_key = apiKey;
      if (baseUrl) creds.base_url = baseUrl;
      if (endpointUrl) creds.endpoint = endpointUrl;
      data.credentials = creds;
    }

    try {
      await adminApi.updateProviderFull(provider.id, data);
      onSave();
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to update provider');
    } finally {
      setLoading(false);
    }
  };

  return (
    <Modal
      isOpen={isOpen}
      onClose={onClose}
      variant="medium"
      aria-label="Edit provider"
    >
      <ModalHeader title={`Edit Provider — ${provider.name}`} />
      <ModalBody>
        {error && <Alert variant="danger" title="Update failed" style={{ marginBottom: '1rem' }}>{error}</Alert>}

        <FormGroup label="Provider name" fieldId="name" isRequired>
          <TextInput
            id="name"
            value={name}
            onChange={(_e, v) => setName(v)}
            isDisabled={loading}
          />
        </FormGroup>

        <FormGroup label="Endpoint URL" fieldId="endpoint">
          <TextInput
            id="endpoint"
            value={endpointUrl}
            onChange={(_e, v) => setEndpointUrl(v)}
            isDisabled={loading}
          />
        </FormGroup>

        <FormGroup label="Auth method" fieldId="auth-method">
          <FormSelect
            id="auth-method"
            value={authMethod}
            onChange={(_e, v) => setAuthMethod(v as string)}
            isDisabled={loading}
          >
            <FormSelectOption value="api_key" label="API Key" />
            <FormSelectOption value="bearer" label="Bearer Token" />
          </FormSelect>
        </FormGroup>

        <Checkbox
          id="update-creds"
          label="Update credentials"
          isChecked={updateCredentials}
          onChange={(_e, checked) => setUpdateCredentials(checked)}
          isDisabled={loading}
          style={{ marginTop: '1rem' }}
        />

        {updateCredentials && (
          <>
            <FormGroup label="API Key" fieldId="api-key" style={{ marginTop: '1rem' }}>
              <TextInput
                id="api-key"
                type="password"
                value={apiKey}
                onChange={(_e, v) => setApiKey(v)}
                isDisabled={loading}
                placeholder="Enter new API key"
              />
            </FormGroup>
            <FormGroup label="Base URL (optional)" fieldId="base-url">
              <TextInput
                id="base-url"
                value={baseUrl}
                onChange={(_e, v) => setBaseUrl(v)}
                isDisabled={loading}
                placeholder="https://api.provider.com"
              />
            </FormGroup>
          </>
        )}
      </ModalBody>
      <ModalFooter>
        <Button variant="primary" onClick={handleSave} isLoading={loading}>
          {loading ? 'Testing connection...' : 'Save'}
        </Button>
        <Button variant="link" onClick={onClose} isDisabled={loading}>Cancel</Button>
      </ModalFooter>
    </Modal>
  );
}
