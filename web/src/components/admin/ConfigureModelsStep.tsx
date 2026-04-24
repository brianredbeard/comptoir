import { useState } from 'react';
import {
  Checkbox,
  Form,
  FormGroup,
  NumberInput,
  Switch,
  TextInput,
} from '@patternfly/react-core';

export interface ModelRow {
  id: string;
  name: string;
  enabled: boolean;
  displayName: string;
  maxContextTokens: number | undefined;
  costPerInputToken: string | undefined;
  costPerOutputToken: string | undefined;
}

interface ConfigureModelsStepProps {
  models: ModelRow[];
  defaultContextLimit: number;
  onModelsChange: (models: ModelRow[]) => void;
  onDefaultContextChange: (limit: number) => void;
  providerType: string;
}

export function ConfigureModelsStep({
  models,
  defaultContextLimit,
  onModelsChange,
  onDefaultContextChange,
  providerType,
}: ConfigureModelsStepProps): React.JSX.Element {
  const [allowAll, setAllowAll] = useState(false);

  const updateModel = (idx: number, updates: Partial<ModelRow>): void => {
    const next = models.map((m, i) => (i === idx ? { ...m, ...updates } : m));
    onModelsChange(next);
  };

  const handleAllowAll = (checked: boolean): void => {
    setAllowAll(checked);
    onModelsChange(models.map((m) => ({ ...m, enabled: checked })));
  };

  const isInternalProvider = providerType === 'vllm' || providerType === 'ramalama';

  return (
    <Form>
      <FormGroup label="Default Context Limit (tokens)" fieldId="default-context">
        <NumberInput
          id="default-context"
          value={defaultContextLimit}
          min={1024}
          max={2097152}
          onMinus={() => onDefaultContextChange(Math.max(1024, defaultContextLimit - 4096))}
          onPlus={() => onDefaultContextChange(defaultContextLimit + 4096)}
          onChange={(e: React.FormEvent<HTMLInputElement>) => {
            const v = parseInt((e.target as HTMLInputElement).value, 10);
            if (!isNaN(v)) onDefaultContextChange(v);
          }}
        />
      </FormGroup>

      {isInternalProvider && (
        <FormGroup fieldId="allow-all">
          <Switch
            id="allow-all"
            label="Allow all models"
            isChecked={allowAll}
            onChange={(_e, checked) => handleAllowAll(checked)}
          />
        </FormGroup>
      )}

      <table style={{ width: '100%', borderCollapse: 'collapse', marginTop: '1rem' }}>
        <thead>
          <tr style={{ borderBottom: '2px solid var(--pf-t--global--border--color--default)', textAlign: 'left' }}>
            <th style={{ padding: '0.5rem', width: '40px' }}>Enable</th>
            <th style={{ padding: '0.5rem' }}>Model ID</th>
            <th style={{ padding: '0.5rem' }}>Display Name</th>
            <th style={{ padding: '0.5rem', width: '160px' }}>Max Context</th>
            <th style={{ padding: '0.5rem', width: '150px' }}>Input Cost</th>
            <th style={{ padding: '0.5rem', width: '150px' }}>Output Cost</th>
          </tr>
        </thead>
        <tbody>
          {models.map((m, i) => (
            <tr key={m.id} style={{ borderBottom: '1px solid var(--pf-t--global--border--color--default)' }}>
              <td style={{ padding: '0.5rem' }}>
                <Checkbox
                  id={`enable-${m.id}`}
                  isChecked={m.enabled}
                  onChange={(_e, checked) => updateModel(i, { enabled: checked })}
                />
              </td>
              <td style={{ padding: '0.5rem', fontFamily: 'monospace', fontSize: '0.85rem' }}>{m.id}</td>
              <td style={{ padding: '0.5rem' }}>
                <TextInput
                  id={`name-${m.id}`}
                  value={m.displayName}
                  onChange={(_e, v) => updateModel(i, { displayName: v })}
                  placeholder={m.name}
                />
              </td>
              <td style={{ padding: '0.5rem' }}>
                <TextInput
                  id={`ctx-${m.id}`}
                  type="number"
                  value={m.maxContextTokens ?? ''}
                  onChange={(_e, v) => updateModel(i, { maxContextTokens: v ? parseInt(v, 10) : undefined })}
                  placeholder="default"
                />
              </td>
              <td style={{ padding: '0.5rem' }}>
                <TextInput
                  id={`cost-in-${m.id}`}
                  value={m.costPerInputToken ?? ''}
                  onChange={(_e, v) => updateModel(i, { costPerInputToken: v || undefined })}
                  placeholder="per token"
                />
              </td>
              <td style={{ padding: '0.5rem' }}>
                <TextInput
                  id={`cost-out-${m.id}`}
                  value={m.costPerOutputToken ?? ''}
                  onChange={(_e, v) => updateModel(i, { costPerOutputToken: v || undefined })}
                  placeholder="per token"
                />
              </td>
            </tr>
          ))}
          {models.length === 0 && (
            <tr>
              <td colSpan={6} style={{ padding: '2rem', textAlign: 'center', color: 'var(--pf-t--global--text--color--subtle)' }}>
                No models discovered — go back and test the connection first
              </td>
            </tr>
          )}
        </tbody>
      </table>
    </Form>
  );
}
