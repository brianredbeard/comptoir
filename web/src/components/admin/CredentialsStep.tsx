import { useState } from 'react';
import {
  Form,
  FormGroup,
  FormHelperText,
  HelperText,
  HelperTextItem,
  TextInput,
  Radio,
  FormSelect,
  FormSelectOption,
} from '@patternfly/react-core';
import type { ProviderType } from './ProviderTypeStep';

export interface CredentialsData {
  name: string;
  api_key: string;
  base_url: string;
  endpoint: string;
  auth_method: string;
  project_id: string;
  region: string;
  service_account_json: string;
}

const EMPTY_CREDENTIALS: CredentialsData = {
  name: '',
  api_key: '',
  base_url: '',
  endpoint: '',
  auth_method: 'api_key',
  project_id: '',
  region: '',
  service_account_json: '',
};

interface CredentialsStepProps {
  providerType: ProviderType;
  credentials: CredentialsData;
  onChange: (creds: CredentialsData) => void;
}

export function emptyCredentials(): CredentialsData {
  return { ...EMPTY_CREDENTIALS };
}

export function CredentialsStep({ providerType, credentials, onChange }: CredentialsStepProps): React.JSX.Element {
  const update = (field: keyof CredentialsData, value: string): void => {
    onChange({ ...credentials, [field]: value });
  };

  const [filename, setFilename] = useState('');

  const handleFileUpload = (e: React.ChangeEvent<HTMLInputElement>): void => {
    const file = e.target.files?.[0];
    if (!file) return;
    setFilename(file.name);
    const reader = new FileReader();
    reader.onload = (ev) => {
      update('service_account_json', ev.target?.result as string);
    };
    reader.readAsText(file);
  };

  return (
    <Form>
      <FormGroup label="Provider Name" isRequired fieldId="provider-name">
        <TextInput
          id="provider-name"
          isRequired
          autoComplete="off"
          value={credentials.name}
          onChange={(_e, v) => update('name', v)}
          placeholder="e.g. Production OpenAI"
        />
      </FormGroup>

      {/* API Key providers: OpenAI, Anthropic, Gemini, Custom */}
      {(providerType === 'openai' || providerType === 'anthropic' || providerType === 'gemini' || providerType === 'custom') && (
        <>
          <FormGroup label="API Key" isRequired fieldId="api-key">
            <TextInput
              id="api-key"
              type="password"
              isRequired
              value={credentials.api_key}
              onChange={(_e, v) => update('api_key', v)}
            />
          </FormGroup>
          <FormGroup label="Base URL" fieldId="base-url">
            <TextInput
              id="base-url"
              isRequired={providerType === 'custom'}
              value={credentials.base_url}
              onChange={(_e, v) => update('base_url', v)}
              placeholder="https://api.example.com/v1"
            />
            <FormHelperText>
              <HelperText>
                <HelperTextItem>
                  {providerType === 'custom' ? 'Required for custom providers' : 'Optional — uses default endpoint if empty'}
                </HelperTextItem>
              </HelperText>
            </FormHelperText>
          </FormGroup>
        </>
      )}

      {/* VertexAI */}
      {providerType === 'vertexai' && (
        <>
          <FormGroup label="Project ID" isRequired fieldId="project-id">
            <TextInput
              id="project-id"
              isRequired
              value={credentials.project_id}
              onChange={(_e, v) => update('project_id', v)}
            />
          </FormGroup>
          <FormGroup label="Region" isRequired fieldId="region">
            <FormSelect id="region" value={credentials.region} onChange={(_e, v) => update('region', v)}>
              <FormSelectOption value="" label="Select a region" isPlaceholder />
              <FormSelectOption value="us-central1" label="us-central1" />
              <FormSelectOption value="us-east1" label="us-east1" />
              <FormSelectOption value="us-west1" label="us-west1" />
              <FormSelectOption value="europe-west1" label="europe-west1" />
              <FormSelectOption value="europe-west4" label="europe-west4" />
              <FormSelectOption value="asia-east1" label="asia-east1" />
            </FormSelect>
          </FormGroup>
          <FormGroup label="Service Account Key (JSON)" isRequired fieldId="sa-key">
            <input
              id="sa-key"
              type="file"
              accept=".json"
              onChange={handleFileUpload}
              style={{ padding: '0.5rem 0' }}
            />
            {filename && <div style={{ marginTop: 'var(--pf-t--global--spacer--xs)', fontSize: '0.85rem', color: 'var(--pf-t--global--text--color--subtle)' }}>{filename}</div>}
          </FormGroup>
        </>
      )}

      {/* vLLM */}
      {providerType === 'vllm' && (
        <>
          <FormGroup label="Endpoint URL" isRequired fieldId="endpoint">
            <TextInput
              id="endpoint"
              isRequired
              autoComplete="off"
              value={credentials.endpoint}
              onChange={(_e, v) => update('endpoint', v)}
              placeholder="http://localhost:8000/v1"
            />
          </FormGroup>
          <FormGroup label="Authentication" fieldId="auth-method">
            <Radio
              id="auth-none"
              name="auth-method"
              label="None"
              isChecked={credentials.auth_method === 'none'}
              onChange={() => update('auth_method', 'none')}
            />
            <Radio
              id="auth-apikey"
              name="auth-method"
              label="API Key"
              isChecked={credentials.auth_method === 'api_key'}
              onChange={() => update('auth_method', 'api_key')}
            />
            <Radio
              id="auth-oauth"
              name="auth-method"
              label="OAuth2 / OIDC"
              isChecked={credentials.auth_method === 'oauth2'}
              onChange={() => update('auth_method', 'oauth2')}
            />
          </FormGroup>
          {credentials.auth_method === 'api_key' && (
            <FormGroup label="API Key" isRequired fieldId="vllm-api-key">
              <TextInput
                id="vllm-api-key"
                type="password"
                isRequired
                value={credentials.api_key}
                onChange={(_e, v) => update('api_key', v)}
              />
            </FormGroup>
          )}
        </>
      )}

      {/* ramalama — local runtime, simpler config */}
      {providerType === 'ramalama' && (
        <>
          <FormGroup label="Endpoint URL" isRequired fieldId="endpoint">
            <TextInput
              id="endpoint"
              isRequired
              autoComplete="off"
              value={credentials.endpoint}
              onChange={(_e, v) => update('endpoint', v)}
              placeholder="http://localhost:8080/v1"
            />
            <FormHelperText>
              <HelperText>
                <HelperTextItem>
                  The URL where ramalama serve is running
                </HelperTextItem>
              </HelperText>
            </FormHelperText>
          </FormGroup>
        </>
      )}
    </Form>
  );
}
