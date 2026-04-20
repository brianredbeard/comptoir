import { useState } from 'react';
import {
  Modal,
  ModalVariant,
  ModalHeader,
  ModalBody,
  ModalFooter,
  Button,
  Form,
  FormGroup,
  TextInput,
  TextArea,
  Select,
  SelectOption,
  SelectList,
  MenuToggle,
} from '@patternfly/react-core';
import { PromptTemplate, PromptVariable } from '../api/prompts';

interface VariableFormProps {
  template: PromptTemplate;
  onSubmit: (filledContent: string) => void;
  onCancel: () => void;
}

export function VariableForm({ template, onSubmit, onCancel }: VariableFormProps): React.JSX.Element {
  const [values, setValues] = useState<Record<string, string>>(() => {
    const initial: Record<string, string> = {};
    template.variables.forEach(v => {
      initial[v.name] = v.default || '';
    });
    return initial;
  });

  const [selectOpen, setSelectOpen] = useState<Record<string, boolean>>({});

  const handleSubmit = () => {
    // Validate required fields
    for (const v of template.variables) {
      if (v.required && !values[v.name]?.trim()) {
        alert(`${v.name} is required`);
        return;
      }
    }

    // Substitute variables in template content
    // Only replace variables that are defined in template.variables
    const varNames = new Set(template.variables.map(v => v.name));
    let filled = template.content;
    filled = filled.replace(/\{\{(\w+)\}\}/g, (match, varName) => {
      return varNames.has(varName) ? (values[varName] || '') : match;
    });

    onSubmit(filled);
  };

  const renderInput = (variable: PromptVariable) => {
    switch (variable.type) {
      case 'text':
        return (
          <TextInput
            value={values[variable.name] || ''}
            onChange={(_e, val) => setValues(prev => ({ ...prev, [variable.name]: val }))}
            isRequired={variable.required}
          />
        );

      case 'textarea':
        return (
          <TextArea
            value={values[variable.name] || ''}
            onChange={(_e, val) => setValues(prev => ({ ...prev, [variable.name]: val }))}
            isRequired={variable.required}
            rows={4}
          />
        );

      case 'select':
        return (
          <Select
            isOpen={selectOpen[variable.name] || false}
            selected={values[variable.name] || ''}
            onSelect={(_e, val) => {
              setValues(prev => ({ ...prev, [variable.name]: val as string }));
              setSelectOpen(prev => ({ ...prev, [variable.name]: false }));
            }}
            onOpenChange={(isOpen) => setSelectOpen(prev => ({ ...prev, [variable.name]: isOpen }))}
            toggle={(ref) => (
              <MenuToggle
                ref={ref}
                onClick={() => setSelectOpen(prev => ({ ...prev, [variable.name]: !prev[variable.name] }))}
                isExpanded={selectOpen[variable.name] || false}
                style={{ minWidth: '200px' }}
              >
                {values[variable.name] || 'Select...'}
              </MenuToggle>
            )}
          >
            <SelectList>
              {variable.options?.map(opt => (
                <SelectOption key={opt} value={opt}>{opt}</SelectOption>
              ))}
            </SelectList>
          </Select>
        );

      case 'number':
        return (
          <TextInput
            type="number"
            value={values[variable.name] || ''}
            onChange={(_e, val) => setValues(prev => ({ ...prev, [variable.name]: val }))}
            isRequired={variable.required}
          />
        );

      case 'date':
        return (
          <TextInput
            type="date"
            value={values[variable.name] || ''}
            onChange={(_e, val) => setValues(prev => ({ ...prev, [variable.name]: val }))}
            isRequired={variable.required}
          />
        );

      default:
        return <TextInput value="" isDisabled />;
    }
  };

  return (
    <Modal
      variant={ModalVariant.small}
      isOpen={true}
      onClose={onCancel}
    >
      <ModalHeader title={`Fill template variables: ${template.name}`} />
      <ModalBody>
        <Form>
          {template.variables.map(variable => (
            <FormGroup
              key={variable.name}
              label={variable.name}
              isRequired={variable.required}
            >
              {renderInput(variable)}
            </FormGroup>
          ))}
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="primary" onClick={handleSubmit}>
          Insert
        </Button>
        <Button variant="link" onClick={onCancel}>
          Cancel
        </Button>
      </ModalFooter>
    </Modal>
  );
}
