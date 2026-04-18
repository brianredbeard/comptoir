import { useState } from 'react';
import {
  TextArea,
  Button,
  Flex,
  FlexItem,
  ToggleGroup,
  ToggleGroupItem,
  Switch,
} from '@patternfly/react-core';
import { PaperPlaneIcon } from '@patternfly/react-icons';

interface ChatInputProps {
  onSend: (content: string) => void;
  onInsert?: (content: string, role: string) => void;
  disabled?: boolean;
}

export function ChatInput({ onSend, onInsert, disabled }: ChatInputProps): React.JSX.Element {
  const [content, setContent] = useState('');
  const [insertMode, setInsertMode] = useState(false);
  const [role, setRole] = useState<'user' | 'assistant' | 'system'>('user');

  const handleSend = (): void => {
    const trimmed = content.trim();
    if (!trimmed) return;
    onSend(trimmed);
    setContent('');
  };

  const handleInsert = (): void => {
    const trimmed = content.trim();
    if (!trimmed) return;
    onInsert?.(trimmed, role);
    setContent('');
  };

  const handleKeyDown = (e: React.KeyboardEvent): void => {
    if (e.key === 'Enter' && e.altKey) {
      e.preventDefault();
      handleInsert();
    } else if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      if (insertMode) handleInsert();
      else handleSend();
    }
  };

  const placeholder = insertMode
    ? `Type a message... (Enter to insert as ${role}, ALT+Enter shortcut)`
    : 'Type a message... (Enter to send, ALT+Enter to insert without AI)';

  return (
    <div style={{ borderTop: '1px solid #d2d2d2' }}>
      <Flex direction={{ default: 'column' }} style={{ padding: '1rem', gap: '0.5rem' }}>
        {insertMode && (
          <FlexItem>
            <ToggleGroup aria-label="Message role">
              <ToggleGroupItem
                text="User"
                isSelected={role === 'user'}
                onChange={() => setRole('user')}
              />
              <ToggleGroupItem
                text="Assistant"
                isSelected={role === 'assistant'}
                onChange={() => setRole('assistant')}
              />
              <ToggleGroupItem
                text="System"
                isSelected={role === 'system'}
                onChange={() => setRole('system')}
              />
            </ToggleGroup>
          </FlexItem>
        )}
        <Flex>
          <FlexItem grow={{ default: 'grow' }}>
            <TextArea
              value={content}
              onChange={(_e, val) => setContent(val)}
              onKeyDown={handleKeyDown}
              placeholder={placeholder}
              aria-label="Chat message"
              rows={2}
              isDisabled={disabled}
              autoFocus
            />
          </FlexItem>
          <FlexItem alignSelf={{ default: 'alignSelfFlexEnd' }} style={{ display: 'flex', gap: '0.5rem', flexDirection: 'column' }}>
            <Switch
              id="insert-mode-toggle"
              label="Insert"
              isChecked={insertMode}
              onChange={(_e, checked) => setInsertMode(checked)}
            />
            <Button
              variant="primary"
              icon={<PaperPlaneIcon />}
              onClick={insertMode ? handleInsert : handleSend}
              isDisabled={disabled || !content.trim()}
              aria-label={insertMode ? "Insert message" : "Send message"}
            />
          </FlexItem>
        </Flex>
      </Flex>
    </div>
  );
}
