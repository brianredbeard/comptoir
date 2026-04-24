import { useEffect, useState } from 'react';
import {
  Button,
  EmptyState,
  EmptyStateBody,
  ExpandableSection,
  Dropdown,
  DropdownItem,
  DropdownList,
  MenuToggle,
  Modal,
  ModalBody,
  ModalHeader,
  ModalFooter,
  FormGroup,
  TextInput,
  TextArea,
} from '@patternfly/react-core';
import { PlusCircleIcon, CommentsIcon, EllipsisVIcon } from '@patternfly/react-icons';
import { Conversation } from '../api/client';
import { Workspace, workspacesApi } from '../api/workspaces';
import { useAlerts } from '../contexts/AlertProvider';
import { ConversationContextMenu } from './ConversationContextMenu';
import { WorkspaceMemberModal } from './WorkspaceMemberModal';
import { SavedQueriesList } from './SavedQueriesList';

interface GroupedConversationListProps {
  conversations: Conversation[];
  activeId?: string;
  onSelect: (id: string) => void;
  onCreate: () => void;
  onCreateInWorkspace?: (workspaceId: string) => void;
  onDelete: (id: string) => void;
  onDeleteWorkspace?: (workspaceId: string) => void;
  onUpdate?: () => void;
  onFillInput?: (content: string) => void;
}

interface ConversationGroup {
  workspaceId: string | null;
  workspaceName: string;
  conversations: Conversation[];
  isExpanded: boolean;
}

export function GroupedConversationList({
  conversations,
  activeId,
  onSelect,
  onCreate,
  onCreateInWorkspace,
  onDelete,
  onDeleteWorkspace,
  onUpdate,
  onFillInput,
}: GroupedConversationListProps): React.JSX.Element {
  const { addAlert } = useAlerts();
  const [workspaces, setWorkspaces] = useState<Workspace[]>([]);
  const [expandedSections, setExpandedSections] = useState<Set<string>>(new Set(['personal']));
  const [workspaceMenuOpen, setWorkspaceMenuOpen] = useState<string | null>(null);
  const [memberModalOpen, setMemberModalOpen] = useState<string | null>(null);
  const [editWorkspaceId, setEditWorkspaceId] = useState<string | null>(null);
  const [editName, setEditName] = useState('');
  const [editDescription, setEditDescription] = useState('');

  useEffect(() => {
    workspacesApi.list().then(setWorkspaces).catch(console.error);
  }, []);

  const reloadWorkspaces = (): void => {
    workspacesApi.list().then(setWorkspaces).catch(console.error);
  };

  const handleEditWorkspace = (workspaceId: string): void => {
    const ws = workspaces.find(w => w.id === workspaceId);
    if (ws) {
      setEditWorkspaceId(workspaceId);
      setEditName(ws.name);
      setEditDescription(ws.description || '');
      setWorkspaceMenuOpen(null);
    }
  };

  const handleSaveWorkspace = async (): Promise<void> => {
    if (!editWorkspaceId) return;
    await workspacesApi.update(editWorkspaceId, { name: editName, description: editDescription });
    reloadWorkspaces();
    setEditWorkspaceId(null);
  };

  if (conversations.length === 0) {
    return (
      <div style={{ padding: '1rem' }}>
        <EmptyState titleText="No conversations yet" icon={CommentsIcon}>
          <EmptyStateBody>Start a new chat to begin.</EmptyStateBody>
        </EmptyState>
        <Button
          variant="primary"
          icon={<PlusCircleIcon />}
          onClick={onCreate}
          isBlock
          style={{ marginTop: '1rem' }}
        >
          New Chat
        </Button>
      </div>
    );
  }

  // Group conversations by workspace
  const groups: ConversationGroup[] = [];
  const workspaceMap = new Map<string, Workspace>();
  workspaces.forEach(ws => workspaceMap.set(ws.id, ws));

  // Personal section first (workspace_id = null)
  const personal = conversations.filter(c => !c.workspace_id);
  if (personal.length > 0) {
    groups.push({
      workspaceId: null,
      workspaceName: 'Personal',
      conversations: personal,
      isExpanded: expandedSections.has('personal'),
    });
  }

  // Other workspaces
  const grouped = new Map<string, Conversation[]>();
  conversations.forEach(c => {
    if (c.workspace_id) {
      if (!grouped.has(c.workspace_id)) grouped.set(c.workspace_id, []);
      grouped.get(c.workspace_id)!.push(c);
    }
  });

  grouped.forEach((convs, wsId) => {
    const ws = workspaceMap.get(wsId);
    groups.push({
      workspaceId: wsId,
      workspaceName: ws?.name || `Workspace ${wsId.substring(0, 8)}`,
      conversations: convs,
      isExpanded: expandedSections.has(wsId),
    });
  });

  const toggleSection = (sectionId: string): void => {
    setExpandedSections(prev => {
      const next = new Set(prev);
      if (next.has(sectionId)) next.delete(sectionId);
      else next.add(sectionId);
      return next;
    });
  };

  const [createWsOpen, setCreateWsOpen] = useState(false);
  const [newWsName, setNewWsName] = useState('');

  const handleCreateWorkspace = async (): Promise<void> => {
    if (!newWsName.trim()) return;
    try {
      await workspacesApi.create({ name: newWsName.trim() });
      setNewWsName('');
      setCreateWsOpen(false);
      reloadWorkspaces();
    } catch (err) {
      addAlert('danger', err instanceof Error ? err.message : 'Failed to create workspace');
    }
  };

  // Show workspaces that have no conversations yet
  workspaces.forEach(ws => {
    if (!grouped.has(ws.id) && groups.every(g => g.workspaceId !== ws.id)) {
      groups.push({
        workspaceId: ws.id,
        workspaceName: ws.name,
        conversations: [],
        isExpanded: expandedSections.has(ws.id),
      });
    }
  });

  return (
    <div style={{ display: 'flex', flexDirection: 'column', height: '100%' }}>
      <div style={{ padding: '0.5rem', display: 'flex', gap: '0.5rem' }}>
        <Button variant="primary" icon={<PlusCircleIcon />} onClick={onCreate} isBlock size="sm">
          New Chat
        </Button>
        <Button variant="secondary" onClick={() => setCreateWsOpen(!createWsOpen)} size="sm" title="Create workspace">
          +W
        </Button>
      </div>
      {createWsOpen && (
        <div style={{ padding: '0.5rem', display: 'flex', gap: '0.25rem' }}>
          <TextInput
            value={newWsName}
            onChange={(_e, v) => setNewWsName(v)}
            placeholder="Workspace name"
            onKeyDown={(e) => { if (e.key === 'Enter') handleCreateWorkspace(); }}
            aria-label="New workspace name"
          />
          <Button variant="primary" size="sm" onClick={handleCreateWorkspace}>Create</Button>
        </div>
      )}
      <div style={{ flex: 1, overflowY: 'auto' }}>
        {groups.map(group => {
          const sectionId = group.workspaceId || 'personal';
          const hasWorkspaceMenu = group.workspaceId !== null; // Only workspace sections get header menu
          return (
            <div key={sectionId} style={{ marginBottom: '0.5rem' }}>
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
                <ExpandableSection
                  toggleText={group.workspaceName}
                  isExpanded={group.isExpanded}
                  onToggle={() => toggleSection(sectionId)}
                  style={{ flex: 1 }}
                >
                  {group.conversations.map(conv => (
                <div
                  key={conv.id}
                  onClick={() => onSelect(conv.id)}
                  style={{
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    padding: '0.5rem 0.75rem',
                    cursor: 'pointer',
                    backgroundColor: conv.id === activeId ? 'var(--pf-t--global--color--brand--default)' : 'transparent',
                    color: conv.id === activeId ? 'var(--pf-t--global--text--color--inverse)' : 'var(--pf-t--global--text--color--regular)',
                    borderRadius: 'var(--pf-t--global--border--radius--small)',
                    margin: '2px 4px',
                  }}
                >
                  <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', flex: 1, fontWeight: 500 }}>
                    {conv.title || 'Untitled'}
                  </span>
                  <ConversationContextMenu
                    conversation={conv}
                    workspaces={workspaces}
                    onUpdate={() => onUpdate?.()}
                    onDelete={onDelete}
                    onFork={onSelect}
                  />
                </div>
              ))}
                </ExpandableSection>
                {hasWorkspaceMenu && (
                  <Dropdown
                    isOpen={workspaceMenuOpen === sectionId}
                    onOpenChange={(open) => setWorkspaceMenuOpen(open ? sectionId : null)}
                    toggle={(ref) => (
                      <MenuToggle
                        ref={ref}
                        onClick={(e) => { e.stopPropagation(); setWorkspaceMenuOpen(workspaceMenuOpen === sectionId ? null : sectionId); }}
                        variant="plain"
                        aria-label="Workspace actions"
                      >
                        <EllipsisVIcon />
                      </MenuToggle>
                    )}
                  >
                    <DropdownList>
                      <DropdownItem onClick={() => { onCreateInWorkspace?.(sectionId); setWorkspaceMenuOpen(null); }}>
                        New conversation
                      </DropdownItem>
                      <DropdownItem onClick={() => { setMemberModalOpen(sectionId); setWorkspaceMenuOpen(null); }}>
                        Manage members
                      </DropdownItem>
                      <DropdownItem onClick={() => { handleEditWorkspace(sectionId); }}>
                        Edit workspace
                      </DropdownItem>
                      <DropdownItem onClick={() => { onDeleteWorkspace?.(sectionId); setWorkspaceMenuOpen(null); }}>
                        Delete workspace
                      </DropdownItem>
                    </DropdownList>
                  </Dropdown>
                )}
              </div>
              {memberModalOpen === sectionId && (
                <WorkspaceMemberModal
                  isOpen={true}
                  workspaceId={sectionId}
                  workspaceName={group.workspaceName}
                  onClose={() => setMemberModalOpen(null)}
                />
              )}
              {editWorkspaceId === sectionId && (
                <Modal
                  isOpen={true}
                  onClose={() => setEditWorkspaceId(null)}
                  variant="small"
                  aria-label="Edit workspace"
                >
                  <ModalHeader title="Edit Workspace" />
                  <ModalBody>
                    <FormGroup label="Workspace name" fieldId="ws-name" isRequired>
                      <TextInput
                        id="ws-name"
                        value={editName}
                        onChange={(_e, v) => setEditName(v)}
                      />
                    </FormGroup>
                    <FormGroup label="Description" fieldId="ws-desc">
                      <TextArea
                        id="ws-desc"
                        value={editDescription}
                        onChange={(_e, v) => setEditDescription(v)}
                        rows={3}
                      />
                    </FormGroup>
                  </ModalBody>
                  <ModalFooter>
                    <Button variant="primary" onClick={handleSaveWorkspace}>Save</Button>
                    <Button variant="link" onClick={() => setEditWorkspaceId(null)}>Cancel</Button>
                  </ModalFooter>
                </Modal>
              )}
            </div>
          );
        })}
      </div>

      {onFillInput && <SavedQueriesList onSelectQuery={onFillInput} />}
    </div>
  );
}
