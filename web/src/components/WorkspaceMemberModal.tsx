import { useEffect, useState } from 'react';
import {
  Modal,
  ModalBody,
  ModalHeader,
  ModalFooter,
  Button,
  FormGroup,
  TextInput,
  FormSelect,
  FormSelectOption,
  List,
  ListItem,
} from '@patternfly/react-core';
import { WorkspaceMember, UserSearchResult, workspacesApi } from '../api/workspaces';

interface WorkspaceMemberModalProps {
  isOpen: boolean;
  workspaceId: string;
  workspaceName: string;
  onClose: () => void;
}

export function WorkspaceMemberModal({
  isOpen,
  workspaceId,
  workspaceName,
  onClose,
}: WorkspaceMemberModalProps): React.JSX.Element {
  const [members, setMembers] = useState<WorkspaceMember[]>([]);
  const [searchQuery, setSearchQuery] = useState('');
  const [searchResults, setSearchResults] = useState<UserSearchResult[]>([]);
  const [selectedUserId, setSelectedUserId] = useState('');
  const [selectedRole, setSelectedRole] = useState<'viewer' | 'editor' | 'admin'>('viewer');

  useEffect(() => {
    if (isOpen) {
      workspacesApi.listMembers(workspaceId).then(setMembers).catch(console.error);
    }
  }, [isOpen, workspaceId]);

  useEffect(() => {
    if (searchQuery.length >= 3) {
      workspacesApi.searchUsers(searchQuery).then(setSearchResults).catch(console.error);
    } else {
      setSearchResults([]);
    }
  }, [searchQuery]);

  const handleAddMember = async (): Promise<void> => {
    if (!selectedUserId) return;
    await workspacesApi.addMember(workspaceId, selectedUserId, selectedRole);
    setSearchQuery('');
    setSearchResults([]);
    setSelectedUserId('');
    workspacesApi.listMembers(workspaceId).then(setMembers).catch(console.error);
  };

  const handleRemoveMember = async (userId: string): Promise<void> => {
    await workspacesApi.removeMember(workspaceId, userId);
    workspacesApi.listMembers(workspaceId).then(setMembers).catch(console.error);
  };

  return (
    <Modal
      isOpen={isOpen}
      onClose={onClose}
      variant="medium"
      aria-label="Manage workspace members"
    >
      <ModalHeader title={`${workspaceName} — Members`} />
      <ModalBody>
        <FormGroup label="Add member" fieldId="search-email">
          <TextInput
            id="search-email"
            placeholder="Search by email..."
            value={searchQuery}
            onChange={(_e, v) => setSearchQuery(v)}
            autoComplete="off"
          />
          {searchResults.length > 0 && (
            <div style={{ border: '1px solid var(--pf-t--global--border--color--default)', marginTop: '0.25rem', borderRadius: '4px', maxHeight: '150px', overflowY: 'auto' }}>
              {searchResults.map(user => (
                <div
                  key={user.id}
                  onClick={() => { setSelectedUserId(user.id); setSearchQuery(user.email); setSearchResults([]); }}
                  style={{ padding: '0.5rem', cursor: 'pointer', borderBottom: '1px solid var(--pf-t--global--background--color--secondary--default)' }}
                >
                  {user.email} ({user.display_name})
                </div>
              ))}
            </div>
          )}
        </FormGroup>
        {selectedUserId && (
          <div style={{ display: 'flex', gap: '0.5rem', marginTop: '0.5rem' }}>
            <FormSelect
              value={selectedRole}
              onChange={(_e, v) => setSelectedRole(v as 'viewer' | 'editor' | 'admin')}
            >
              <FormSelectOption value="viewer" label="Viewer" />
              <FormSelectOption value="editor" label="Editor" />
              <FormSelectOption value="admin" label="Admin" />
            </FormSelect>
            <Button onClick={handleAddMember}>Add</Button>
          </div>
        )}

        <h3 style={{ marginTop: '1.5rem', marginBottom: '0.5rem' }}>Current Members</h3>
        {members.length === 0 ? (
          <p style={{ color: 'var(--pf-t--global--text--color--subtle)' }}>No members yet</p>
        ) : (
          <List isPlain>
            {members.map(m => (
              <ListItem key={m.user_id} style={{ display: 'flex', justifyContent: 'space-between', padding: '0.5rem 0' }}>
                <div>
                  {m.email} — <span style={{ textTransform: 'capitalize' }}>{m.role}</span>
                </div>
                {m.role !== 'owner' && (
                  <Button variant="link" size="sm" onClick={() => handleRemoveMember(m.user_id)}>
                    Remove
                  </Button>
                )}
              </ListItem>
            ))}
          </List>
        )}
      </ModalBody>
      <ModalFooter>
        <Button variant="link" onClick={onClose}>Close</Button>
      </ModalFooter>
    </Modal>
  );
}
