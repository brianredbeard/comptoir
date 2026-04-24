import { Flex, FlexItem, Label, Spinner } from '@patternfly/react-core';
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
    <Flex
      gap={{ default: 'gapMd' }}
      alignItems={{ default: 'alignItemsFlexStart' }}
      style={{
        padding: 'var(--pf-t--global--spacer--md)',
        backgroundColor: 'var(--pf-t--global--background--color--secondary--default)',
        borderRadius: 'var(--pf-t--global--border--radius--medium)',
      }}
    >
      <FlexItem>
        <Label color="green" icon={<RobotIcon />}>
          AI
        </Label>
      </FlexItem>
      <FlexItem grow={{ default: 'grow' }} style={{ lineHeight: 1.6 }}>
        {content ? (
          <Markdown remarkPlugins={[remarkGfm]}>{content}</Markdown>
        ) : (
          <Spinner size="md" />
        )}
        {isStreaming && content && (
          <span style={{ display: 'inline-block', animation: 'blink 1s infinite' }}>|</span>
        )}
      </FlexItem>
    </Flex>
  );
}
