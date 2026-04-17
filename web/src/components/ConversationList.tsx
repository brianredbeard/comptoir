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

  return (
    <div style={{ display: 'flex', flexDirection: 'column', height: '100%' }}>
      <div style={{ padding: '0.5rem' }}>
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
            <button
              onClick={(e) => { e.stopPropagation(); onDelete(conv.id); }}
              style={{
                background: 'none', border: 'none', cursor: 'pointer', padding: '2px',
                color: conv.id === activeId ? 'rgba(255,255,255,0.7)' : '#6a6e73',
                visibility: 'visible',
              }}
              title="Delete conversation"
              aria-label={`Delete ${conv.title || 'conversation'}`}
            >
              <TrashIcon />
            </button>
          </div>
        ))}
      </div>
    </div>
  );
}
