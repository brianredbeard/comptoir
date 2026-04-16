import {
  Nav,
  NavItem,
  NavList,
  Button,
  EmptyState,
  EmptyStateBody,
} from '@patternfly/react-core';
import { PlusCircleIcon, CommentsIcon } from '@patternfly/react-icons';
import { Conversation } from '../api/client';

interface ConversationListProps {
  conversations: Conversation[];
  activeId?: string;
  onSelect: (id: string) => void;
  onCreate: () => void;
}

export function ConversationList({ conversations, activeId, onSelect, onCreate }: ConversationListProps) {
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
        <Button
          variant="primary"
          icon={<PlusCircleIcon />}
          onClick={onCreate}
          isBlock
          size="sm"
        >
          New Chat
        </Button>
      </div>
      <Nav>
        <NavList>
          {conversations.map(conv => (
            <NavItem
              key={conv.id}
              isActive={conv.id === activeId}
              onClick={() => onSelect(conv.id)}
            >
              {conv.title || 'Untitled'}
            </NavItem>
          ))}
        </NavList>
      </Nav>
    </div>
  );
}
