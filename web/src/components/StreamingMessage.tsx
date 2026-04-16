import { Label, Spinner } from '@patternfly/react-core';
import { RobotIcon } from '@patternfly/react-icons';
import Markdown from 'react-markdown';
import remarkGfm from 'remark-gfm';

interface StreamingMessageProps {
  content: string;
  isStreaming: boolean;
}

export function StreamingMessage({ content, isStreaming }: StreamingMessageProps) {
  if (!content && !isStreaming) return null;

  return (
    <div
      style={{
        display: 'flex',
        gap: '0.75rem',
        alignItems: 'flex-start',
        padding: '0.75rem',
        backgroundColor: '#f0f0f0',
        borderRadius: '8px',
      }}
    >
      <Label color="green" icon={<RobotIcon />}>
        AI
      </Label>
      <div style={{ flex: 1, lineHeight: 1.6 }}>
        {content ? (
          <Markdown remarkPlugins={[remarkGfm]}>{content}</Markdown>
        ) : (
          <Spinner size="md" />
        )}
        {isStreaming && content && (
          <span style={{ display: 'inline-block', animation: 'blink 1s infinite' }}>|</span>
        )}
      </div>
    </div>
  );
}
