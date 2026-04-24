import { useMemo, useState } from 'react';
import {
  Button,
  ClipboardCopy,
  FormGroup,
  TextArea,
  TextInput,
  Select,
  SelectList,
  SelectOption,
  MenuToggle,
} from '@patternfly/react-core';
import { PromptTemplate, PromptVariable } from '../api/prompts';

interface PromptTestPanelProps {
  template: PromptTemplate;
  onClose: () => void;
}

export function PromptTestPanel({ template, onClose }: PromptTestPanelProps): React.JSX.Element {
  const [values, setValues] = useState<Record<string, string>>(() => {
    const initial: Record<string, string> = {};
    (template.variables ?? []).forEach(v => {
      initial[v.name] = v.default || '';
    });
    return initial;
  });

  const [selectOpen, setSelectOpen] = useState<Record<string, boolean>>({});

  // Memoize variable names set
  const varNames = useMemo(
    () => new Set((template.variables ?? []).map(v => v.name)),
    [template.variables]
  );

  // Substitute variables in template content (memoized)
  const rendered = useMemo(() => {
    let output = template.content;
    output = output.replace(/\{\{(\w+)\}\}/g, (match, varName) => {
      return varNames.has(varName) ? (values[varName] || match) : match;
    });
    return output;
  }, [template.content, values, varNames]);

  // Find missing required variables
  const missingRequired = (template.variables ?? []).filter(
    v => v.required && !values[v.name]?.trim()
  );

  const renderInput = (variable: PromptVariable): React.JSX.Element => {
    switch (variable.type) {
      case 'textarea':
        return (
          <TextArea
            aria-label={variable.name}
            value={values[variable.name] || ''}
            onChange={(_e, val) => setValues(prev => ({ ...prev, [variable.name]: val }))}
            rows={3}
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
            aria-label={variable.name}
            value={values[variable.name] || ''}
            onChange={(_e, val) => setValues(prev => ({ ...prev, [variable.name]: val }))}
          />
        );

      case 'date':
        return (
          <TextInput
            type="date"
            aria-label={variable.name}
            value={values[variable.name] || ''}
            onChange={(_e, val) => setValues(prev => ({ ...prev, [variable.name]: val }))}
          />
        );

      default: // text
        return (
          <TextInput
            aria-label={variable.name}
            value={values[variable.name] || ''}
            onChange={(_e, val) => setValues(prev => ({ ...prev, [variable.name]: val }))}
          />
        );
    }
  };

  return (
    <div style={{ borderTop: '2px solid var(--pf-t--global--text--color--brand--default)', padding: '1.5rem', background: 'var(--pf-t--global--background--color--secondary--default)' }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '1rem' }}>
        <h3 style={{ margin: 0, fontSize: '1rem' }}>Test Preview</h3>
        <Button variant="plain" size="sm" onClick={onClose} aria-label="Close">✕</Button>
      </div>

      {/* Variable inputs */}
      {(template.variables ?? []).length > 0 && (
        <div style={{ marginBottom: '1rem' }}>
          <h4 style={{ fontSize: '0.875rem', fontWeight: 600, color: 'var(--pf-t--global--text--color--subtle)', marginBottom: '0.75rem' }}>Variables</h4>
          {(template.variables ?? []).map(variable => (
            <FormGroup
              key={variable.name}
              label={variable.name}
              isRequired={variable.required}
              fieldId={`test-var-${variable.name}`}
            >
              {renderInput(variable)}
              {variable.required && !values[variable.name]?.trim() && (
                <div style={{ fontSize: '0.75rem', color: 'var(--pf-t--global--text--color--status--danger--default)', marginTop: '0.25rem' }}>
                  {variable.name} is required
                </div>
              )}
            </FormGroup>
          ))}
        </div>
      )}

      {/* Missing required warnings summary */}
      {missingRequired.length > 0 && (template.variables ?? []).length > 0 && (
        <div style={{ fontSize: '0.8rem', color: 'var(--pf-t--global--text--color--status--danger--default)', marginBottom: '0.75rem' }}>
          {missingRequired.length} required variable{missingRequired.length !== 1 ? 's' : ''} not filled.
        </div>
      )}

      {/* Rendered output */}
      <div>
        <h4 style={{ fontSize: '0.875rem', fontWeight: 600, color: 'var(--pf-t--global--text--color--subtle)', marginBottom: '0.5rem' }}>Rendered Output</h4>
        <ClipboardCopy isReadOnly isExpanded variant="expansion" style={{ marginBottom: '0.5rem' }}>
          {rendered}
        </ClipboardCopy>
        <div style={{ fontSize: '0.75rem', color: 'var(--pf-t--global--text--color--subtle)' }}>
          {rendered.length} characters
        </div>
      </div>
    </div>
  );
}
