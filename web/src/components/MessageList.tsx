import { useState } from 'react';
import { Label, Button, Checkbox, Tooltip, EmptyState, EmptyStateBody } from '@patternfly/react-core';
import { UserIcon, RobotIcon, TimesIcon, CopyIcon, BookmarkIcon, CommentsIcon } from '@patternfly/react-icons';
import Markdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { Message, api } from '../api/client';
import { AttachmentDisplay } from './AttachmentDisplay';
import { RetryControls } from './RetryControls';
import { MessageVote } from './MessageVote';
import { useAlerts } from '../contexts/AlertProvider';

interface MessageListProps {
  messages: Message[];
  conversationId?: string;
  onUpdate?: () => void;
  onRefreshUsage?: () => Promise<void>;
  onRegenerate?: (modelId?: string) => void;
  isStreaming?: boolean;
  onSaveAsShortcut?: (content: string) => void;
}

export function MessageList({ messages, conversationId, onUpdate, onRefreshUsage, onRegenerate, isStreaming, onSaveAsShortcut }: MessageListProps): React.JSX.Element {
  const { addAlert } = useAlerts();
  const [selectMode, setSelectMode] = useState(false);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [expandedMessages, setExpandedMessages] = useState<Set<string>>(new Set());

  if (messages.length === 0) {
    return (
      <EmptyState titleText="No messages yet" icon={CommentsIcon}>
        <EmptyStateBody>Send a message to start the conversation.</EmptyStateBody>
      </EmptyState>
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
    <div style={{ display: 'flex', flexDirection: 'column', gap: 'var(--pf-t--global--spacer--lg)', padding: 'var(--pf-t--global--spacer--lg)' }}>
      <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 'var(--pf-t--global--spacer--sm)' }}>
        <Button variant="link" size="sm" onClick={() => setSelectMode(!selectMode)}>
          {selectMode ? 'Cancel' : 'Select'}
        </Button>
        {selectMode && selected.size > 0 && (
          <Button variant="danger" size="sm" onClick={handleDeleteSelected}>
            Delete selected ({selected.size})
          </Button>
        )}
      </div>
      {messages.map((msg, index) => {
        const roleInfo = getRoleLabel(msg.role);
        const isExpanded = expandedMessages.has(msg.id);
        const isLong = isLongMessage(msg.content);

        // Find last assistant message
        const lastAssistantIndex = messages.map((m, i) => m.role === 'assistant' ? i : -1).filter(i => i >= 0).pop() ?? -1;
        const isLastAssistant = msg.role === 'assistant' && index === lastAssistantIndex;

        return (
          <div
            key={msg.id}
            style={{
              display: 'flex',
              gap: 'var(--pf-t--global--spacer--md)',
              alignItems: 'flex-start',
              padding: 'var(--pf-t--global--spacer--md)',
              backgroundColor: msg.role === 'assistant' ? 'var(--pf-t--global--background--color--secondary--default)' : 'transparent',
              borderRadius: 'var(--pf-t--global--border--radius--medium)',
              position: 'relative',
            }}
            onMouseEnter={(e) => {
              if (!selectMode && conversationId) {
                const actions = e.currentTarget.querySelector('.message-actions') as HTMLElement;
                if (actions) actions.style.display = 'flex';
              }
            }}
            onMouseLeave={(e) => {
              const actions = e.currentTarget.querySelector('.message-actions') as HTMLElement;
              if (actions) actions.style.display = 'none';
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
            {msg.role === 'assistant' && msg.model_id && (
              <Label color="grey" style={{ fontSize: '0.75rem', marginLeft: 'var(--pf-t--global--spacer--sm)' }}>
                {msg.model_id}
              </Label>
            )}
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
              {msg.attachments && msg.attachments.length > 0 && (
                <AttachmentDisplay attachments={msg.attachments} />
              )}
              {isLong && (
                <Button variant="link" size="sm" onClick={() => toggleExpand(msg.id)}>
                  {isExpanded ? 'Show less' : 'Show more'}
                </Button>
              )}
              {isLastAssistant && onRegenerate && (
                <RetryControls
                  onRetry={() => onRegenerate()}
                  onRetryWith={(modelId) => onRegenerate(modelId)}
                  disabled={isStreaming}
                />
              )}
              {msg.role === 'assistant' && conversationId && (
                <MessageVote
                  conversationId={conversationId}
                  messageId={msg.id}
                  currentVote={null}
                  onVoteChange={onUpdate}
                />
              )}
            </div>
            {!selectMode && conversationId && (
              <div
                className="message-actions"
                style={{
                  display: 'none',
                  position: 'absolute',
                  top: 'var(--pf-t--global--spacer--sm)',
                  right: 'var(--pf-t--global--spacer--sm)',
                  gap: 'var(--pf-t--global--spacer--xs)',
                  alignItems: 'center',
                }}
              >
                <Tooltip content="Copy message">
                  <Button
                    variant="plain"
                    size="sm"
                    aria-label="Copy message"
                    onClick={async () => {
                      try {
                        const htmlContent = `<div>${msg.content}</div>`;
                        const blob = new Blob([htmlContent], { type: 'text/html' });
                        const textBlob = new Blob([msg.content], { type: 'text/plain' });
                        await navigator.clipboard.write([
                          new ClipboardItem({ 'text/html': blob, 'text/plain': textBlob }),
                        ]);
                        addAlert('success', 'Copied to clipboard');
                      } catch {
                        await navigator.clipboard.writeText(msg.content);
                        addAlert('success', 'Copied to clipboard');
                      }
                    }}
                  >
                    <CopyIcon />
                  </Button>
                </Tooltip>
                {onSaveAsShortcut && (
                  <Tooltip content="Save as shortcut">
                    <Button
                      variant="plain"
                      size="sm"
                      aria-label="Save as shortcut"
                      onClick={() => {
                        const name = prompt('Name for this shortcut:');
                        if (name) {
                          api.createSavedQuery(name, msg.content, true)
                            .then(() => {
                              addAlert('success', 'Saved as shortcut');
                              onSaveAsShortcut(msg.content);
                            })
                            .catch(() => addAlert('danger', 'Failed to save shortcut'));
                        }
                      }}
                    >
                      <BookmarkIcon />
                    </Button>
                  </Tooltip>
                )}
                <Button
                  variant="plain"
                  size="sm"
                  aria-label="Delete message"
                  onClick={() => handleDelete(msg.id)}
                >
                  <TimesIcon />
                </Button>
              </div>
            )}
          </div>
        );
      })}
    </div>
  );
}
