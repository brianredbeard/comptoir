import {
  Button,
  EmptyState,
  EmptyStateBody,
} from '@patternfly/react-core';
import { PlusCircleIcon, CommentsIcon, TrashIcon } from '@patternfly/react-icons';
import { Conversation } from '../api/client';

interface ConversationListProps {
  conversations: Conversation[];
  activeId?: string;
  onSelect: (id: string) => void;
  onCreate: () => void;
  onDelete: (id: string) => void;
}

export function ConversationList({ conversations, activeId, onSelect, onCreate, onDelete }: ConversationListProps) {
  if (conversations.length === 0) {
    return (
      <div style={{ padding: 'var(--pf-t--global--spacer--lg)' }}>
        <EmptyState titleText="No conversations yet" icon={CommentsIcon}>
          <EmptyStateBody>Start a new chat to begin.</EmptyStateBody>
        </EmptyState>
        <Button
          variant="primary"
          icon={<PlusCircleIcon />}
          onClick={onCreate}
          isBlock
          style={{ marginTop: 'var(--pf-t--global--spacer--lg)' }}
        >
          New Chat
        </Button>
      </div>
    );
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', height: '100%' }}>
      <div style={{ padding: 'var(--pf-t--global--spacer--sm)' }}>
        <Button variant="primary" icon={<PlusCircleIcon />} onClick={onCreate} isBlock size="sm">
          New Chat
        </Button>
      </div>
      <div style={{ flex: 1, overflowY: 'auto' }}>
        {conversations.map(conv => (
          <div
            key={conv.id}
            onClick={() => onSelect(conv.id)}
            style={{
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'space-between',
              padding: 'var(--pf-t--global--spacer--sm) var(--pf-t--global--spacer--md)',
              cursor: 'pointer',
              backgroundColor: conv.id === activeId ? 'var(--pf-t--global--background--color--primary--default)' : 'transparent',
              color: conv.id === activeId ? 'var(--pf-t--global--text--color--on-brand--default)' : 'inherit',
              borderRadius: 'var(--pf-t--global--border--radius--small)',
              margin: '2px 4px',
            }}
          >
            <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', flex: 1 }}>
              {conv.title || 'Untitled'}
            </span>
            <Button
              variant="plain"
              size="sm"
              onClick={(e) => { e.stopPropagation(); onDelete(conv.id); }}
              style={{
                color: conv.id === activeId ? 'var(--pf-t--global--text--color--on-brand--default)' : 'var(--pf-t--global--icon--color--subtle)',
              }}
              aria-label={`Delete ${conv.title || 'conversation'}`}
            >
              <TrashIcon />
            </Button>
          </div>
        ))}
      </div>
    </div>
  );
}
