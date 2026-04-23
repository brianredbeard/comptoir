import { useState } from 'react';
import {
  Alert,
  Modal,
  ModalBody,
  ModalHeader,
  Wizard,
  WizardStep,
} from '@patternfly/react-core';
import { ProviderTypeStep, type ProviderType } from './ProviderTypeStep';
import { CredentialsStep, emptyCredentials, type CredentialsData } from './CredentialsStep';
import { TestConnectionStep } from './TestConnectionStep';
import { ConfigureModelsStep, type ModelRow } from './ConfigureModelsStep';
import type { TestProviderResponse } from '../../api/admin';

interface ProviderWizardProps {
  isOpen: boolean;
  onClose: () => void;
  onSave: (data: WizardData) => void;
}

export interface WizardData {
  type: ProviderType;
  credentials: CredentialsData;
  models: ModelRow[];
  defaultContextLimit: number;
}

export function ProviderWizard({ isOpen, onClose, onSave }: ProviderWizardProps): React.JSX.Element {
  const [providerType, setProviderType] = useState<ProviderType | null>(null);
  const [credentials, setCredentials] = useState<CredentialsData>(emptyCredentials());
  const [testResult, setTestResult] = useState<TestProviderResponse | null>(null);
  const [models, setModels] = useState<ModelRow[]>([]);
  const [defaultContextLimit, setDefaultContextLimit] = useState(32768);

  const handleTypeSelect = (type: ProviderType): void => {
    setProviderType(type);
    const creds = emptyCredentials();
    if (type === 'ramalama') creds.auth_method = 'none';
    setCredentials(creds);
    setTestResult(null);
    setModels([]);
  };

  const handleTestResult = (result: TestProviderResponse): void => {
    setTestResult(result);
    if (result.success && result.models) {
      setModels(result.models.map((m) => ({
        id: m.id,
        name: m.name,
        displayName: m.name,
        enabled: false,
        maxContextTokens: undefined,
        costPerInputToken: undefined,
        costPerOutputToken: undefined,
      })));
    }
  };

  const handleSave = (): void => {
    if (!providerType) return;
    onSave({ type: providerType, credentials, models, defaultContextLimit });
    onClose();
  };

  return (
    <Modal
      isOpen={isOpen}
      onClose={onClose}
      variant="large"
      aria-label="Add Provider"
    >
      <ModalHeader title="Add Provider" />
      <ModalBody>
        <Wizard onSave={handleSave} onClose={onClose}>
          <WizardStep
            name="Provider Type"
            id="step-type"
            footer={{ isNextDisabled: !providerType }}
            status={providerType ? 'default' : undefined}
          >
            <ProviderTypeStep selected={providerType} onSelect={handleTypeSelect} />
            {!providerType && (
              <Alert variant="info" isInline isPlain title="Select a provider type to continue" style={{ marginTop: '1rem' }} />
            )}
          </WizardStep>
          <WizardStep
            name="Credentials"
            id="step-credentials"
            isDisabled={!providerType}
            footer={{ isNextDisabled: !credentials.name }}
          >
            {providerType && (
              <CredentialsStep
                providerType={providerType}
                credentials={credentials}
                onChange={setCredentials}
              />
            )}
          </WizardStep>
          <WizardStep
            name="Test Connection"
            id="step-test"
            isDisabled={!providerType || !credentials.name}
          >
            {providerType && (
              <TestConnectionStep
                providerType={providerType}
                credentials={credentials}
                onResult={handleTestResult}
              />
            )}
          </WizardStep>
          <WizardStep
            name="Configure Models"
            id="step-models"
            isDisabled={!testResult?.success}
          >
            {providerType && (
              <ConfigureModelsStep
                models={models}
                defaultContextLimit={defaultContextLimit}
                onModelsChange={setModels}
                onDefaultContextChange={setDefaultContextLimit}
                providerType={providerType}
              />
            )}
          </WizardStep>
        </Wizard>
      </ModalBody>
    </Modal>
  );
}
