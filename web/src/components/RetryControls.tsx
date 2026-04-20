import { useState, useEffect } from 'react';
import { Button, MenuToggle, Select, SelectList, SelectOption } from '@patternfly/react-core';
import { RedoIcon } from '@patternfly/react-icons';
import { api, Model } from '../api/client';

interface RetryControlsProps {
  onRetry: () => void;
  onRetryWith: (modelId: string) => void;
  disabled?: boolean;
}

export function RetryControls({ onRetry, onRetryWith, disabled }: RetryControlsProps): React.JSX.Element {
  const [models, setModels] = useState<Model[]>([]);
  const [isOpen, setIsOpen] = useState(false);

  useEffect(() => {
    api.listModels().then(setModels).catch(console.error);
  }, []);

  return (
    <div style={{ display: 'flex', gap: '0.5rem', marginTop: '0.5rem', alignItems: 'center' }}>
      <Button
        variant="link"
        size="sm"
        icon={<RedoIcon />}
        onClick={onRetry}
        isDisabled={disabled}
      >
        Retry
      </Button>

      <Select
        isOpen={isOpen}
        onSelect={(_e, val) => {
          onRetryWith(val as string);
          setIsOpen(false);
        }}
        onOpenChange={setIsOpen}
        toggle={(toggleRef) => (
          <MenuToggle
            ref={toggleRef}
            onClick={() => setIsOpen(!isOpen)}
            isExpanded={isOpen}
            isDisabled={disabled}
            variant="plain"
            style={{ fontSize: '0.875rem' }}
          >
            Retry with...
          </MenuToggle>
        )}
      >
        <SelectList>
          {models.map(m => (
            <SelectOption key={m.id} value={m.id} description={m.provider}>
              {m.name}
            </SelectOption>
          ))}
        </SelectList>
      </Select>
    </div>
  );
}
