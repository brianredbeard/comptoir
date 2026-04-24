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
  Label,
  TextArea,
} from '@patternfly/react-core';
import { listFlags, resolveFlag } from '../../api/admin';

interface Flag {
  id: string;
  message_id: string;
  message_content: string;
  conversation_id: string;
  conversation_title: string;
  reporter_email: string;
  model_id: string;
  status: string;
  reason?: string;
  created_at: string;
}

export function ModerationQueue(): React.JSX.Element {
  const [flags, setFlags] = useState<Flag[]>([]);
  const [loading, setLoading] = useState(true);
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const [resolveNotes, setResolveNotes] = useState<Record<string, string>>({});
  const [statusFilter, setStatusFilter] = useState('pending');

  useEffect(() => {
    loadFlags();
  }, [statusFilter]);

  const loadFlags = async (): Promise<void> => {
    setLoading(true);
    try {
      const result = await listFlags(statusFilter);
      setFlags(result.flags || []);
    } catch (err) {
      console.error('Failed to load flags:', err);
    } finally {
      setLoading(false);
    }
  };

  const handleResolve = async (flagId: string, status: string): Promise<void> => {
    try {
      await resolveFlag(flagId, status, resolveNotes[flagId]);
      await loadFlags();
    } catch (err) {
      console.error('Failed to resolve flag:', err);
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

  if (loading) {
    return <div>Loading...</div>;
  }

  return (
    <div>
      <h2>Moderation Queue</h2>

      <div style={{ marginBottom: '1rem', display: 'flex', gap: '0.5rem' }}>
        <Label color={statusFilter === 'pending' ? 'blue' : 'grey'} onClick={() => setStatusFilter('pending')} style={{ cursor: 'pointer' }}>
          Pending
        </Label>
        <Label color={statusFilter === 'dismissed' ? 'blue' : 'grey'} onClick={() => setStatusFilter('dismissed')} style={{ cursor: 'pointer' }}>
          Dismissed
        </Label>
        <Label color={statusFilter === 'acknowledged' ? 'blue' : 'grey'} onClick={() => setStatusFilter('acknowledged')} style={{ cursor: 'pointer' }}>
          Acknowledged
        </Label>
        <Label color={statusFilter === 'escalated' ? 'blue' : 'grey'} onClick={() => setStatusFilter('escalated')} style={{ cursor: 'pointer' }}>
          Escalated
        </Label>
      </div>

      {flags.length === 0 && <div>No flagged messages</div>}

      <DataList aria-label="Moderation queue">
        {flags.map((flag) => (
          <DataListItem key={flag.id} isExpanded={expanded.has(flag.id)} aria-labelledby={`flag-${flag.id}`}>
            <DataListItemRow>
              <DataListToggle
                onClick={() => toggleExpand(flag.id)}
                isExpanded={expanded.has(flag.id)}
                id={`toggle-${flag.id}`}
                aria-controls={`expand-${flag.id}`}
              />
              <DataListItemCells
                dataListCells={[
                  <DataListCell key="content">
                    <strong>{flag.conversation_title}</strong>
                    <div style={{ fontSize: '0.9rem', color: 'var(--pf-t--global--text--color--subtle)', marginTop: '0.25rem' }}>
                      {flag.message_content.substring(0, 100)}...
                    </div>
                    <div style={{ fontSize: '0.85rem', color: 'var(--pf-t--global--text--color--subtle)', marginTop: '0.25rem' }}>
                      Reported by {flag.reporter_email} • {flag.model_id}
                    </div>
                  </DataListCell>,
                  <DataListCell key="status">
                    <Label color="orange">{flag.status}</Label>
                  </DataListCell>,
                ]}
              />
            </DataListItemRow>
            <DataListContent
              aria-label="Moderation details"
              id={`expand-${flag.id}`}
              isHidden={!expanded.has(flag.id)}
            >
              {flag.reason && (
                <div style={{ marginBottom: '1rem' }}>
                  <strong>Reason:</strong> {flag.reason}
                </div>
              )}
              <div style={{ marginBottom: '1rem' }}>
                <TextArea
                  value={resolveNotes[flag.id] || ''}
                  onChange={(_e, val) => setResolveNotes({ ...resolveNotes, [flag.id]: val })}
                  placeholder="Resolution note (optional)"
                  rows={3}
                />
              </div>
              <div style={{ display: 'flex', gap: '0.5rem' }}>
                <Button variant="secondary" onClick={() => handleResolve(flag.id, 'dismissed')}>
                  Dismiss
                </Button>
                <Button variant="primary" onClick={() => handleResolve(flag.id, 'acknowledged')}>
                  Acknowledge
                </Button>
                <Button variant="danger" onClick={() => handleResolve(flag.id, 'escalated')}>
                  Escalate
                </Button>
              </div>
            </DataListContent>
          </DataListItem>
        ))}
      </DataList>
    </div>
  );
}
