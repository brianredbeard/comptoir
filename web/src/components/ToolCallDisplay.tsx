import { Card, CardBody, Label, Spinner, CodeBlock, CodeBlockCode } from '@patternfly/react-core';
import { ToolCall } from '../api/client';

interface ToolCallDisplayProps {
  toolCall: ToolCall;
  result?: string;
}

export function ToolCallDisplay({ toolCall, result }: ToolCallDisplayProps) {
  return (
    <Card isCompact style={{ marginBottom: '0.5rem', background: 'var(--pf-t--global--background--color--secondary--default)' }}>
      <CardBody>
        <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', marginBottom: '0.5rem' }}>
          <span style={{ fontSize: '1.2em' }}>🔧</span>
          <Label color="blue">{toolCall.function.name}</Label>
          {!result && <Spinner size="sm" />}
        </div>

        {toolCall.function.arguments && toolCall.function.arguments !== '{}' && (
          <div style={{ marginBottom: '0.5rem' }}>
            <CodeBlock>
              <CodeBlockCode>{toolCall.function.arguments}</CodeBlockCode>
            </CodeBlock>
          </div>
        )}

        {result && (
          <div style={{ paddingTop: '0.5rem', borderTop: '1px solid var(--pf-t--global--border--color--default)' }}>
            <strong>Result:</strong>
            <div style={{ marginTop: '0.25rem', whiteSpace: 'pre-wrap' }}>{result}</div>
          </div>
        )}
      </CardBody>
    </Card>
  );
}
