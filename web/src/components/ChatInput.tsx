import { useState } from 'react';
import { TextArea, Button, Flex, FlexItem } from '@patternfly/react-core';
import { PaperPlaneIcon } from '@patternfly/react-icons';

interface ChatInputProps {
  onSend: (content: string) => void;
  disabled?: boolean;
}

export function ChatInput({ onSend, disabled }: ChatInputProps) {
  const [content, setContent] = useState('');

  const handleSend = () => {
    const trimmed = content.trim();
    if (!trimmed) return;
    onSend(trimmed);
    setContent('');
  };

  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      handleSend();
    }
  };

  return (
    <Flex style={{ padding: '1rem', borderTop: '1px solid #d2d2d2' }}>
      <FlexItem grow={{ default: 'grow' }}>
        <TextArea
          value={content}
          onChange={(_e, val) => setContent(val)}
          onKeyDown={handleKeyDown}
          placeholder="Type a message... (Enter to send, Shift+Enter for newline)"
          aria-label="Chat message"
          rows={2}
          isDisabled={disabled}
          autoFocus
        />
      </FlexItem>
      <FlexItem alignSelf={{ default: 'alignSelfFlexEnd' }}>
        <Button
          variant="primary"
          icon={<PaperPlaneIcon />}
          onClick={handleSend}
          isDisabled={disabled || !content.trim()}
          aria-label="Send message"
        />
      </FlexItem>
    </Flex>
  );
}
