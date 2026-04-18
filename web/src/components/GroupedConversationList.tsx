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
} from '@patternfly/react-core';
import { PlusCircleIcon, CommentsIcon, EllipsisVIcon } from '@patternfly/react-icons';
import { Conversation } from '../api/client';
import { Workspace, workspacesApi } from '../api/workspaces';
import { ConversationContextMenu } from './ConversationContextMenu';
import { WorkspaceMemberModal } from './WorkspaceMemberModal';

interface GroupedConversationListProps {
  conversations: Conversation[];
  activeId?: string;
  onSelect: (id: string) => void;
  onCreate: () => void;
  onCreateInWorkspace?: (workspaceId: string) => void;
  onDelete: (id: string) => void;
  onDeleteWorkspace?: (workspaceId: string) => void;
  onUpdate?: () => void;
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
}: GroupedConversationListProps): React.JSX.Element {
  const [workspaces, setWorkspaces] = useState<Workspace[]>([]);
  const [expandedSections, setExpandedSections] = useState<Set<string>>(new Set(['personal']));
  const [workspaceMenuOpen, setWorkspaceMenuOpen] = useState<string | null>(null);
  const [memberModalOpen, setMemberModalOpen] = useState<string | null>(null);

  useEffect(() => {
    workspacesApi.list().then(setWorkspaces).catch(console.error);
  }, []);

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

  return (
    <div style={{ display: 'flex', flexDirection: 'column', height: '100%' }}>
      <div style={{ padding: '0.5rem' }}>
        <Button variant="primary" icon={<PlusCircleIcon />} onClick={onCreate} isBlock size="sm">
          New Chat
        </Button>
      </div>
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
                    backgroundColor: conv.id === activeId ? 'var(--pf-t--global--background--color--primary--default)' : 'transparent',
                    color: conv.id === activeId ? 'white' : 'inherit',
                    borderRadius: '4px',
                    margin: '2px 4px',
                  }}
                >
                  <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', flex: 1 }}>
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
            </div>
          );
        })}
      </div>
    </div>
  );
}
