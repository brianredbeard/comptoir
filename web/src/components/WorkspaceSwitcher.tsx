import { useEffect, useState } from 'react';
import { MenuToggle, Select, SelectList, SelectOption, Button, TextInput, Modal, ModalBody, ModalHeader, ModalFooter } from '@patternfly/react-core';
import { workspacesApi, Workspace } from '../api/workspaces';
import { HelpPopover } from './help/HelpPopover';

interface WorkspaceSwitcherProps {
  value: string | null;
  onChange: (wsId: string) => void;
}

export function WorkspaceSwitcher({ value, onChange }: WorkspaceSwitcherProps) {
  const [workspaces, setWorkspaces] = useState<Workspace[]>([]);
  const [isOpen, setIsOpen] = useState(false);
  const [showCreate, setShowCreate] = useState(false);
  const [newName, setNewName] = useState('');

  const loadWorkspaces = () => {
    workspacesApi.list().then(wss => {
      setWorkspaces(wss);
      if (!value && wss.length > 0) {
        onChange(wss[0].id);
      }
    }).catch(console.error);
  };

  useEffect(() => { loadWorkspaces(); }, []);

  const selected = workspaces.find(w => w.id === value);

  const handleCreate = async () => {
    if (!newName.trim()) return;
    const ws = await workspacesApi.create({ name: newName.trim() });
    setNewName('');
    setShowCreate(false);
    loadWorkspaces();
    onChange(ws.id);
  };

  return (
    <>
      <div style={{ display: 'flex', gap: '0.5rem', alignItems: 'center' }}>
        <Select
          isOpen={isOpen}
          selected={value}
          onSelect={(_e, val) => { onChange(val as string); setIsOpen(false); }}
          onOpenChange={setIsOpen}
          toggle={(toggleRef) => (
            <MenuToggle ref={toggleRef} onClick={() => setIsOpen(!isOpen)} isExpanded={isOpen} style={{ minWidth: '200px' }}>
              {selected?.name || 'Select workspace'}
            </MenuToggle>
          )}
        >
          <SelectList>
            {workspaces.map(ws => (
              <SelectOption key={ws.id} value={ws.id}>{ws.name}</SelectOption>
            ))}
            {workspaces.length === 0 && (
              <SelectOption value="" isDisabled>No workspaces</SelectOption>
            )}
          </SelectList>
        </Select>
        <Button variant="link" size="sm" onClick={() => setShowCreate(true)}>+ New</Button>
        <HelpPopover
          sectionId="workspaces"
          description="Workspaces are collaborative spaces for organizing conversations with team members. Assign roles: owner, admin, editor, viewer."
        />
      </div>

      {showCreate && (
        <Modal
          isOpen={showCreate}
          onClose={() => setShowCreate(false)}
          variant="small"
        >
          <ModalHeader title="Create Workspace" />
          <ModalBody>
            <TextInput
              value={newName}
              onChange={(_e, val) => setNewName(val)}
              placeholder="Workspace name"
              aria-label="Workspace name"
            />
          </ModalBody>
          <ModalFooter>
            <Button variant="primary" onClick={handleCreate} isDisabled={!newName.trim()}>Create</Button>
            <Button variant="link" onClick={() => setShowCreate(false)}>Cancel</Button>
          </ModalFooter>
        </Modal>
      )}
    </>
  );
}
