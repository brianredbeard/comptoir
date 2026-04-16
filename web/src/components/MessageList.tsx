import { Label } from '@patternfly/react-core';
import { UserIcon, RobotIcon } from '@patternfly/react-icons';
import { Message } from '../api/client';

interface MessageListProps {
  messages: Message[];
}

export function MessageList({ messages }: MessageListProps) {
  if (messages.length === 0) {
    return (
      <div style={{ padding: '2rem', textAlign: 'center', color: '#6a6e73' }}>
        No messages yet. Send a message to start the conversation.
      </div>
    );
  }

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: '1rem', padding: '1rem' }}>
      {messages.map(msg => (
        <div
          key={msg.id}
          style={{
            display: 'flex',
            gap: '0.75rem',
            alignItems: 'flex-start',
            padding: '0.75rem',
            backgroundColor: msg.role === 'assistant' ? '#f0f0f0' : 'transparent',
            borderRadius: '8px',
          }}
        >
          <Label
            color={msg.role === 'user' ? 'blue' : 'green'}
            icon={msg.role === 'user' ? <UserIcon /> : <RobotIcon />}
          >
            {msg.role === 'user' ? 'You' : 'AI'}
          </Label>
          <div style={{ flex: 1, whiteSpace: 'pre-wrap', lineHeight: 1.6 }}>
            {msg.content}
          </div>
        </div>
      ))}
    </div>
  );
}
