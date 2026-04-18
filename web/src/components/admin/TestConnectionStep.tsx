import { useEffect, useState } from 'react';
import {
  Alert,
  Bullseye,
  Spinner,
  Stack,
  StackItem,
  Title,
} from '@patternfly/react-core';
import { CheckCircleIcon, TimesCircleIcon } from '@patternfly/react-icons';
import { adminApi, type TestProviderResponse } from '../../api/admin';
import type { ProviderType } from './ProviderTypeStep';
import type { CredentialsData } from './CredentialsStep';

interface TestConnectionStepProps {
  providerType: ProviderType;
  credentials: CredentialsData;
  onResult: (result: TestProviderResponse) => void;
}

export function TestConnectionStep({ providerType, credentials, onResult }: TestConnectionStepProps): React.JSX.Element {
  const [loading, setLoading] = useState(true);
  const [result, setResult] = useState<TestProviderResponse | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    setLoading(true);
    setError(null);
    setResult(null);

    const creds: Record<string, string> = {};
    if (credentials.api_key) creds.api_key = credentials.api_key;
    if (credentials.base_url) creds.base_url = credentials.base_url;
    if (credentials.endpoint) creds.endpoint = credentials.endpoint;
    if (credentials.project_id) creds.project_id = credentials.project_id;
    if (credentials.region) creds.region = credentials.region;

    adminApi.testProvider(providerType, creds)
      .then((r) => {
        setResult(r);
        onResult(r);
      })
      .catch((e: Error) => {
        setError(e.message);
        onResult({ success: false, error: e.message });
      })
      .finally(() => setLoading(false));
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [providerType]);

  if (loading) {
    return (
      <Bullseye style={{ minHeight: 200 }}>
        <Stack hasGutter>
          <StackItem>
            <Bullseye><Spinner size="xl" /></Bullseye>
          </StackItem>
          <StackItem>
            <Bullseye>Testing connection...</Bullseye>
          </StackItem>
        </Stack>
      </Bullseye>
    );
  }

  if (error) {
    return <Alert variant="danger" title="Connection failed" isInline>{error}</Alert>;
  }

  if (result && !result.success) {
    return (
      <Alert variant="danger" title="Connection failed" isInline>
        <TimesCircleIcon /> {result.error || 'Unknown error'}
      </Alert>
    );
  }

  return (
    <Stack hasGutter>
      <StackItem>
        <Alert variant="success" title="Connection successful" isInline>
          <CheckCircleIcon /> {result?.models?.length ?? 0} models discovered
        </Alert>
      </StackItem>
      {result?.models && result.models.length > 0 && (
        <StackItem>
          <Title headingLevel="h4">Discovered Models</Title>
          <ul style={{ listStyle: 'none', padding: 0, margin: '0.5rem 0' }}>
            {result.models.map((m) => (
              <li key={m.id} style={{ padding: '0.25rem 0' }}>{m.name || m.id}</li>
            ))}
          </ul>
        </StackItem>
      )}
    </Stack>
  );
}
