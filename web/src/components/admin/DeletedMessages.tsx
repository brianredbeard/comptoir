import { useState, useEffect } from 'react';
import {
  DataList,
  DataListItem,
  DataListItemRow,
  DataListItemCells,
  DataListCell,
  DataListToggle,
  DataListContent,
  Button,
  Alert,
} from '@patternfly/react-core';
import Markdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import { listDeletedMessages, DeletedMessage } from '../../api/admin';

export function DeletedMessages(): React.JSX.Element {
  const [messages, setMessages] = useState<DeletedMessage[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const [offset, setOffset] = useState(0);
  const limit = 50;

  useEffect(() => {
    loadMessages();
  }, [offset]);

  const loadMessages = async (): Promise<void> => {
    setLoading(true);
    setError(null);
    try {
      const result = await listDeletedMessages(limit, offset);
      setMessages(prev => offset === 0 ? result.messages : [...prev, ...result.messages]);
      setTotal(result.total);
    } catch (err) {
      console.error('Failed to load deleted messages:', err);
      setError(err instanceof Error ? err.message : 'Failed to load deleted messages');
    } finally {
      setLoading(false);
    }
  };

  const toggleExpand = (id: string): void => {
    const next = new Set(expanded);
    if (next.has(id)) {
      next.delete(id);
    } else {
      next.add(id);
    }
    setExpanded(next);
  };

  const handleLoadMore = (): void => {
    setOffset(prev => prev + limit);
  };

  if (loading && offset === 0) {
    return <div>Loading...</div>;
  }

  return (
    <div>
      <h2>Deleted Messages</h2>
      <p style={{ color: 'var(--pf-t--global--text--color--subtle)', marginBottom: '1rem' }}>
        Soft-deleted messages for compliance review
      </p>

      {error && (
        <Alert variant="danger" title="Failed to load deleted messages" style={{ marginBottom: '1rem' }}>
          {error}
          <Button variant="link" onClick={() => { setOffset(0); loadMessages(); }}>
            Retry
          </Button>
        </Alert>
      )}

      {messages.length === 0 && !error && <div>No deleted messages</div>}

      <DataList aria-label="Deleted messages">
        {messages.map((msg) => (
          <DataListItem key={msg.id} isExpanded={expanded.has(msg.id)} aria-labelledby={`msg-${msg.id}`}>
            <DataListItemRow>
              <DataListToggle
                onClick={() => toggleExpand(msg.id)}
                isExpanded={expanded.has(msg.id)}
                id={`toggle-${msg.id}`}
                aria-controls={`expand-${msg.id}`}
              />
              <DataListItemCells
                dataListCells={[
                  <DataListCell key="user">
                    <strong>{msg.user_email}</strong>
                  </DataListCell>,
                  <DataListCell key="conversation">
                    {msg.conversation_title}
                  </DataListCell>,
                  <DataListCell key="role">
                    {msg.role}
                  </DataListCell>,
                  <DataListCell key="date">
                    {new Date(msg.deleted_at).toLocaleString()}
                  </DataListCell>,
                ]}
              />
            </DataListItemRow>
            <DataListContent
              aria-label={`Deleted message ${msg.id} content`}
              id={`expand-${msg.id}`}
              isHidden={!expanded.has(msg.id)}
            >
              <div style={{ padding: '1rem', backgroundColor: 'var(--pf-t--global--background--color--secondary--default)', borderRadius: '4px' }}>
                <Markdown remarkPlugins={[remarkGfm]}>{msg.content}</Markdown>
                {msg.model_id && (
                  <div style={{ marginTop: '0.5rem', fontSize: '0.875rem', color: 'var(--pf-t--global--text--color--subtle)' }}>
                    Model: {msg.model_id}
                  </div>
                )}
              </div>
            </DataListContent>
          </DataListItem>
        ))}
      </DataList>

      {messages.length < total && (
        <div style={{ marginTop: '1rem', textAlign: 'center' }}>
          <Button variant="secondary" onClick={handleLoadMore} isLoading={loading}>
            Load more ({messages.length} of {total})
          </Button>
        </div>
      )}
    </div>
  );
}
