import { Button, FormGroup, TextInput, Select, SelectOption, SelectList, MenuToggle, Checkbox } from '@patternfly/react-core';
import { PlusIcon, TrashIcon } from '@patternfly/react-icons';
import { PromptVariable } from '../api/prompts';
import { useState } from 'react';

interface VariableEditorProps {
  variables: PromptVariable[];
  onChange: (variables: PromptVariable[]) => void;
}

export function VariableEditor({ variables, onChange }: VariableEditorProps): React.JSX.Element {
  const [typeOpen, setTypeOpen] = useState<Record<number, boolean>>({});

  const handleAdd = () => {
    onChange([...variables, { name: '', type: 'text', required: false }]);
  };

  const handleRemove = (index: number) => {
    onChange(variables.filter((_, i) => i !== index));
  };

  const handleFieldChange = (index: number, field: keyof PromptVariable, value: any) => {
    const updated = [...variables];
    updated[index] = { ...updated[index], [field]: value };
    onChange(updated);
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: '1rem' }}>
      {variables.map((variable, index) => (
        <div key={index} style={{ display: 'grid', gridTemplateColumns: '2fr 1.5fr 2fr auto auto auto', gap: '0.5rem', alignItems: 'end', padding: '0.5rem', backgroundColor: 'var(--pf-t--global--background--color--secondary--default)', borderRadius: '4px' }}>
          <FormGroup label="Name" isRequired>
            <TextInput
              value={variable.name}
              onChange={(_e, val) => handleFieldChange(index, 'name', val)}
              placeholder="variable_name"
            />
          </FormGroup>

          <FormGroup label="Type" isRequired>
            <Select
              isOpen={typeOpen[index] || false}
              selected={variable.type}
              onSelect={(_e, val) => {
                handleFieldChange(index, 'type', val as string);
                setTypeOpen(prev => ({ ...prev, [index]: false }));
              }}
              onOpenChange={(isOpen) => setTypeOpen(prev => ({ ...prev, [index]: isOpen }))}
              toggle={(ref) => (
                <MenuToggle
                  ref={ref}
                  onClick={() => setTypeOpen(prev => ({ ...prev, [index]: !prev[index] }))}
                  isExpanded={typeOpen[index] || false}
                >
                  {variable.type}
                </MenuToggle>
              )}
            >
              <SelectList>
                <SelectOption value="text">text</SelectOption>
                <SelectOption value="textarea">textarea</SelectOption>
                <SelectOption value="select">select</SelectOption>
                <SelectOption value="number">number</SelectOption>
                <SelectOption value="date">date</SelectOption>
              </SelectList>
            </Select>
          </FormGroup>

          {variable.type === 'select' && (
            <FormGroup label="Options (comma-separated)" isRequired>
              <TextInput
                value={variable.options?.join(', ') || ''}
                onChange={(_e, val) => handleFieldChange(index, 'options', val.split(',').map(s => s.trim()).filter(Boolean))}
                placeholder="low, medium, high"
              />
            </FormGroup>
          )}

          {variable.type !== 'select' && (
            <FormGroup label="Default">
              <TextInput
                value={variable.default || ''}
                onChange={(_e, val) => handleFieldChange(index, 'default', val)}
              />
            </FormGroup>
          )}

          <FormGroup label="Required">
            <Checkbox
              isChecked={variable.required || false}
              onChange={(_e, checked) => handleFieldChange(index, 'required', checked)}
              id={`required-${index}`}
              aria-label="Required"
            />
          </FormGroup>

          <Button variant="danger" icon={<TrashIcon />} onClick={() => handleRemove(index)} aria-label="Remove variable" />
        </div>
      ))}

      <div>
        <Button variant="secondary" icon={<PlusIcon />} onClick={handleAdd}>
          Add Variable
        </Button>
      </div>
    </div>
  );
}
