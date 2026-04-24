import { useState, useEffect } from 'react';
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
} from '@patternfly/react-core';
import { PromptTemplate, PromptVariable } from '../api/prompts';
import { VariableEditor } from './VariableEditor';

interface PromptModalProps {
  isOpen: boolean;
  onClose: () => void;
  onSave: (data: { name: string; command: string; content: string; tags: string[]; variables: PromptVariable[] }) => void;
  template?: PromptTemplate;
}

export function PromptModal({ isOpen, onClose, onSave, template }: PromptModalProps): React.JSX.Element {
  const [name, setName] = useState('');
  const [command, setCommand] = useState('');
  const [content, setContent] = useState('');
  const [tags, setTags] = useState('');
  const [variables, setVariables] = useState<PromptVariable[]>([]);

  useEffect(() => {
    if (template) {
      setName(template.name);
      setCommand(template.command || '');
      setContent(template.content);
      setTags(template.tags?.join(', ') || '');
      setVariables(template.variables || []);
    } else {
      setName('');
      setCommand('');
      setContent('');
      setTags('');
      setVariables([]);
    }
  }, [template, isOpen]);

  // Auto-generate command from name
  useEffect(() => {
    if (!template && name) {
      const generated = name
        .toLowerCase()
        .replace(/[^a-z0-9-]+/g, '-')
        .replace(/^-+|-+$/g, '')
        .replace(/-+/g, '-')
        .substring(0, 32);
      setCommand(generated);
    }
  }, [name, template]);

  const handleSubmit = () => {
    if (!name.trim() || !content.trim()) {
      alert('Name and content are required');
      return;
    }

    onSave({
      name: name.trim(),
      command: command.trim() || name.toLowerCase().replace(/\s+/g, '-'),
      content: content.trim(),
      tags: tags.split(',').map(t => t.trim()).filter(Boolean),
      variables,
    });

    onClose();
  };

  return (
    <Modal
      variant={ModalVariant.large}
      isOpen={isOpen}
      onClose={onClose}
    >
      <ModalHeader title={template ? 'Edit Prompt Template' : 'Create Prompt Template'} />
      <ModalBody>
        <Form>
          <FormGroup label="Name" isRequired>
            <TextInput
              value={name}
              onChange={(_e, val) => setName(val)}
              placeholder="e.g., Code Review"
            />
          </FormGroup>

          <FormGroup label="Slash Command" isRequired>
            <TextInput
              value={command}
              onChange={(_e, val) => setCommand(val)}
              placeholder="e.g., review"
            />
            <div style={{ fontSize: '0.875rem', color: 'var(--pf-t--global--text--color--subtle)', marginTop: '0.25rem' }}>
              Users will type /{command} to invoke this template
            </div>
          </FormGroup>

          <FormGroup label="Content" isRequired>
            <TextArea
              value={content}
              onChange={(_e, val) => setContent(val)}
              placeholder="Template content with {{variables}}"
              rows={8}
            />
          </FormGroup>

          <FormGroup label="Tags">
            <TextInput
              value={tags}
              onChange={(_e, val) => setTags(val)}
              placeholder="tag1, tag2, tag3"
            />
          </FormGroup>

          <FormGroup label="Variables">
            <VariableEditor variables={variables} onChange={setVariables} />
          </FormGroup>
        </Form>
      </ModalBody>
      <ModalFooter>
        <Button variant="primary" onClick={handleSubmit}>
          {template ? 'Save (creates new version)' : 'Create'}
        </Button>
        <Button variant="link" onClick={onClose}>
          Cancel
        </Button>
      </ModalFooter>
    </Modal>
  );
}
