import { useState } from 'react';
import { Label, Button, Checkbox } from '@patternfly/react-core';
import { UserIcon, RobotIcon, TimesIcon } from '@patternfly/react-icons';
import Markdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { Message, api } from '../api/client';

interface MessageListProps {
  messages: Message[];
  conversationId?: string;
  onUpdate?: () => void;
  onRefreshUsage?: () => Promise<void>;
}

export function MessageList({ messages, conversationId, onUpdate, onRefreshUsage }: MessageListProps): React.JSX.Element {
  const [selectMode, setSelectMode] = useState(false);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [expandedMessages, setExpandedMessages] = useState<Set<string>>(new Set());

  if (messages.length === 0) {
    return (
      <div style={{ padding: '2rem', textAlign: 'center', color: '#6a6e73' }}>
        No messages yet. Send a message to start the conversation.
      </div>
    );
  }

  const handleDelete = async (messageId: string): Promise<void> => {
    if (!conversationId) return;
    try {
      await api.deleteMessage(conversationId, messageId);
      await onRefreshUsage?.();
      onUpdate?.();
    } catch (err) {
      console.error('Failed to delete message:', err);
      alert('Failed to delete message');
    }
  };

  const handleDeleteSelected = async (): Promise<void> => {
    if (!conversationId) return;
    try {
      await Promise.all(Array.from(selected).map(id => api.deleteMessage(conversationId, id)));
      await onRefreshUsage?.();
      setSelected(new Set());
      setSelectMode(false);
      onUpdate?.();
    } catch (err) {
      console.error('Failed to delete messages:', err);
      alert('Some messages could not be deleted');
    }
  };

  const toggleSelect = (id: string): void => {
    const next = new Set(selected);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    setSelected(next);
  };

  const toggleExpand = (id: string): void => {
    const next = new Set(expandedMessages);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    setExpandedMessages(next);
  };

  const isLongMessage = (content: string): boolean => {
    return content.split('\n').length > 8;
  };

  const getRoleLabel = (role: string): { text: string; color: 'blue' | 'green' | 'purple'; icon: React.ReactNode } => {
    if (role === 'system') return { text: 'System', color: 'purple', icon: null };
    if (role === 'user') return { text: 'You', color: 'blue', icon: <UserIcon /> };
    return { text: 'AI', color: 'green', icon: <RobotIcon /> };
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: '1rem', padding: '1rem' }}>
      <div style={{ display: 'flex', justifyContent: 'flex-end', gap: '0.5rem' }}>
        <Button variant="link" size="sm" onClick={() => setSelectMode(!selectMode)}>
          {selectMode ? 'Cancel' : 'Select'}
        </Button>
        {selectMode && selected.size > 0 && (
          <Button variant="danger" size="sm" onClick={handleDeleteSelected}>
            Delete selected ({selected.size})
          </Button>
        )}
      </div>
      {messages.map(msg => {
        const roleInfo = getRoleLabel(msg.role);
        const isExpanded = expandedMessages.has(msg.id);
        const isLong = isLongMessage(msg.content);

        return (
          <div
            key={msg.id}
            style={{
              display: 'flex',
              gap: '0.75rem',
              alignItems: 'flex-start',
              padding: '0.75rem',
              backgroundColor: msg.role === 'assistant' ? '#f0f0f0' : 'transparent',
              borderRadius: '8px',
              position: 'relative',
            }}
            onMouseEnter={(e) => {
              if (!selectMode && conversationId) {
                const btn = e.currentTarget.querySelector('.delete-btn') as HTMLElement;
                if (btn) btn.style.display = 'block';
              }
            }}
            onMouseLeave={(e) => {
              const btn = e.currentTarget.querySelector('.delete-btn') as HTMLElement;
              if (btn) btn.style.display = 'none';
            }}
          >
            {selectMode && (
              <Checkbox
                id={`select-${msg.id}`}
                isChecked={selected.has(msg.id)}
                onChange={() => toggleSelect(msg.id)}
              />
            )}
            <Label color={roleInfo.color} icon={roleInfo.icon}>
              {roleInfo.text}
            </Label>
            <div style={{ flex: 1, lineHeight: 1.6, position: 'relative' }}>
              <div style={{
                maxHeight: isLong && !isExpanded ? '10rem' : 'none',
                overflow: 'hidden',
              }}>
                {msg.role === 'assistant' ? (
                  <Markdown remarkPlugins={[remarkGfm]}>{msg.content}</Markdown>
                ) : (
                  <span style={{ whiteSpace: 'pre-wrap' }}>{msg.content}</span>
                )}
              </div>
              {isLong && (
                <Button variant="link" size="sm" onClick={() => toggleExpand(msg.id)}>
                  {isExpanded ? 'Show less' : 'Show more'}
                </Button>
              )}
            </div>
            {!selectMode && conversationId && (
              <button
                className="delete-btn"
                onClick={() => handleDelete(msg.id)}
                style={{
                  display: 'none',
                  position: 'absolute',
                  top: '0.5rem',
                  right: '0.5rem',
                  background: 'none',
                  border: 'none',
                  cursor: 'pointer',
                  padding: '4px',
                  color: '#6a6e73',
                }}
                aria-label="Delete message"
              >
                <TimesIcon />
              </button>
            )}
          </div>
        );
      })}
    </div>
  );
}
