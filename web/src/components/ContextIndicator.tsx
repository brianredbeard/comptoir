import { useEffect, useState } from 'react';
import { Progress, ProgressVariant } from '@patternfly/react-core';
import { api } from '../api/client';

interface ContextIndicatorProps {
  conversationId: string;
  onRefresh?: () => void;
  onRefreshUsage?: (fn: () => Promise<void>) => void;
}

export function ContextIndicator({ conversationId, onRefresh, onRefreshUsage }: ContextIndicatorProps): React.JSX.Element {
  const [usage, setUsage] = useState<{ used_tokens: number; limit: number; model: string } | null>(null);

  const refreshUsage = async (): Promise<void> => {
    try {
      const data = await api.getConversationUsage(conversationId);
      setUsage(data);
      onRefresh?.();
    } catch (err) {
      console.error('Failed to fetch usage:', err);
    }
  };

  useEffect(() => {
    refreshUsage();
    onRefreshUsage?.(refreshUsage);
  }, [conversationId]);

  if (!usage) return <div />;

  const percentage = usage.limit > 0 ? (usage.used_tokens / usage.limit) * 100 : 0;
  let variant: ProgressVariant = ProgressVariant.success; // green
  if (percentage >= 95) variant = ProgressVariant.danger; // red
  else if (percentage >= 80) variant = ProgressVariant.warning; // yellow

  return (
    <div style={{ padding: '0.5rem 1rem' }}>
      <Progress
        value={usage.used_tokens}
        max={usage.limit}
        label={`${usage.used_tokens.toLocaleString()} / ${usage.limit.toLocaleString()} tokens`}
        variant={variant}
        size="sm"
      />
    </div>
  );
}
