import { useState } from 'react';
import {
  Dropdown,
  DropdownItem,
  DropdownList,
  MenuToggle,
  Modal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  Button,
  TextInput,
  FormGroup,
  FormSelect,
  FormSelectOption,
} from '@patternfly/react-core';
import { EllipsisVIcon } from '@patternfly/react-icons';
import { Conversation, api } from '../api/client';
import { Workspace } from '../api/workspaces';
import { ShareModal } from './ShareModal';

interface ConversationContextMenuProps {
  conversation: Conversation;
  workspaces: Workspace[];
  onUpdate: () => void;
  onDelete: (id: string) => void;
  onFork: (newConvId: string) => void;
}

export function ConversationContextMenu({
  conversation,
  workspaces,
  onUpdate,
  onDelete,
  onFork,
}: ConversationContextMenuProps): React.JSX.Element {
  const [menuOpen, setMenuOpen] = useState(false);
  const [renaming, setRenaming] = useState(false);
  const [moveModalOpen, setMoveModalOpen] = useState(false);
  const [deleteModalOpen, setDeleteModalOpen] = useState(false);
  const [shareModalOpen, setShareModalOpen] = useState(false);
  const [newTitle, setNewTitle] = useState(conversation.title);
  const [selectedWorkspace, setSelectedWorkspace] = useState('');

  const handleRename = async (): Promise<void> => {
    if (newTitle && newTitle !== conversation.title) {
      await api.renameConversation(conversation.id, newTitle);
      onUpdate();
    }
    setRenaming(false);
  };

  const handleMove = async (): Promise<void> => {
    if (selectedWorkspace) {
      await fetch(`/api/v1/conversations/${conversation.id}/workspace`, {
        method: 'PUT', credentials: 'include',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ workspace_id: selectedWorkspace }),
      });
      onUpdate();
    }
    setMoveModalOpen(false);
  };

  const handleFork = async (): Promise<void> => {
    const result = await api.forkConversation(conversation.id);
    onFork(result.conversation.id);
    setMenuOpen(false);
  };

  const handleDelete = (): void => {
    setDeleteModalOpen(false);
    setMenuOpen(false);
    onDelete(conversation.id);
  };

  if (renaming) {
    return (
      <TextInput
        value={newTitle}
        onChange={(_e, v) => setNewTitle(v)}
        onBlur={handleRename}
        onKeyDown={(e) => {
          if (e.key === 'Enter') handleRename();
          if (e.key === 'Escape') { setNewTitle(conversation.title); setRenaming(false); }
        }}
        autoFocus
        style={{ width: '100%' }}
      />
    );
  }

  return (
    <>
      <Dropdown
        isOpen={menuOpen}
        onOpenChange={setMenuOpen}
        toggle={(ref) => (
          <MenuToggle
            ref={ref}
            onClick={(e) => { e.stopPropagation(); setMenuOpen(!menuOpen); }}
            variant="plain"
            aria-label="Conversation actions"
          >
            <EllipsisVIcon />
          </MenuToggle>
        )}
      >
        <DropdownList>
          <DropdownItem onClick={(e) => { e?.stopPropagation(); setRenaming(true); setMenuOpen(false); }}>
            Rename
          </DropdownItem>
          <DropdownItem onClick={(e) => { e?.stopPropagation(); setMoveModalOpen(true); setMenuOpen(false); }}>
            Move to...
          </DropdownItem>
          <DropdownItem onClick={(e) => { e?.stopPropagation(); handleFork(); }}>
            Fork
          </DropdownItem>
          <DropdownItem onClick={(e) => { e?.stopPropagation(); setShareModalOpen(true); setMenuOpen(false); }}>
            Share
          </DropdownItem>
          <DropdownItem onClick={(e) => {
            e?.stopPropagation();
            setMenuOpen(false);
            const format = prompt('Download format: markdown, json, or pdf', 'markdown');
            if (format && ['markdown', 'json', 'pdf'].includes(format)) {
              api.exportConversation(conversation.id, format as 'markdown' | 'json' | 'pdf')
                .then(async resp => {
                  const blob = await resp.blob();
                  const ext = format === 'markdown' ? 'md' : format;
                  const url = URL.createObjectURL(blob);
                  const a = document.createElement('a');
                  a.href = url;
                  a.download = `conversation-${conversation.title}.${ext}`;
                  a.click();
                  URL.revokeObjectURL(url);
                })
                .catch(err => console.error('Download failed:', err));
            }
          }}>
            Download
          </DropdownItem>
          <DropdownItem onClick={(e) => { e?.stopPropagation(); setDeleteModalOpen(true); setMenuOpen(false); }}>
            Delete
          </DropdownItem>
        </DropdownList>
      </Dropdown>

      {/* Move to workspace modal */}
      <Modal
        isOpen={moveModalOpen}
        onClose={() => setMoveModalOpen(false)}
        variant="small"
        aria-label="Move conversation"
      >
        <ModalHeader title="Move to workspace" />
        <ModalBody>
          <FormGroup label="Workspace" fieldId="workspace-select">
            <FormSelect
              id="workspace-select"
              value={selectedWorkspace}
              onChange={(_e, v) => setSelectedWorkspace(v as string)}
            >
              <FormSelectOption value="" label="Select a workspace" isPlaceholder />
              <FormSelectOption value="null" label="Personal" />
              {workspaces.map(ws => (
                <FormSelectOption key={ws.id} value={ws.id} label={ws.name} />
              ))}
            </FormSelect>
          </FormGroup>
        </ModalBody>
        <ModalFooter>
          <Button variant="primary" onClick={handleMove}>Move</Button>
          <Button variant="link" onClick={() => setMoveModalOpen(false)}>Cancel</Button>
        </ModalFooter>
      </Modal>

      {/* Delete confirmation modal */}
      <Modal
        isOpen={deleteModalOpen}
        onClose={() => setDeleteModalOpen(false)}
        variant="small"
        aria-label="Confirm delete"
      >
        <ModalHeader title="Delete conversation" />
        <ModalBody>
          Are you sure you want to delete <strong>{conversation.title}</strong>?
        </ModalBody>
        <ModalFooter>
          <Button variant="danger" onClick={handleDelete}>Delete</Button>
          <Button variant="link" onClick={() => setDeleteModalOpen(false)}>Cancel</Button>
        </ModalFooter>
      </Modal>

      {/* Share modal */}
      <ShareModal
        conversationId={conversation.id}
        isOpen={shareModalOpen}
        onClose={() => setShareModalOpen(false)}
      />
    </>
  );
}
