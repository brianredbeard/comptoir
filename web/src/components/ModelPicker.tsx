import { useEffect, useState } from 'react';
import { MenuToggle, Select, SelectList, SelectOption } from '@patternfly/react-core';
import { api, Model } from '../api/client';

interface ModelPickerProps {
  value: string;
  onChange: (modelId: string) => void;
}

export function ModelPicker({ value, onChange }: ModelPickerProps) {
  const [models, setModels] = useState<Model[]>([]);
  const [isOpen, setIsOpen] = useState(false);

  useEffect(() => {
    api.listModels().then(setModels).catch(console.error);
  }, []);

  const selected = models.find(m => m.id === value);

  return (
    <Select
      isOpen={isOpen}
      selected={value}
      onSelect={(_e, val) => {
        onChange(val as string);
        setIsOpen(false);
      }}
      onOpenChange={setIsOpen}
      toggle={(toggleRef) => (
        <MenuToggle
          ref={toggleRef}
          onClick={() => setIsOpen(!isOpen)}
          isExpanded={isOpen}
          style={{ minWidth: '200px' }}
        >
          {selected?.name || value || 'Select model'}
        </MenuToggle>
      )}
    >
      <SelectList>
        {models.length === 0 ? (
          <SelectOption value="" isDisabled>
            No models available
          </SelectOption>
        ) : (
          models.map(m => (
            <SelectOption key={m.id} value={m.id} description={m.provider}>
              {m.name}
            </SelectOption>
          ))
        )}
      </SelectList>
    </Select>
  );
}
