import { useState, useEffect } from 'react';
import { Title, Tooltip } from '@patternfly/react-core';
import { BookmarkIcon, TimesIcon } from '@patternfly/react-icons';
import { api } from '../api/client';

interface SavedQuery {
  id: string;
  name: string;
  content: string;
  is_pinned: boolean;
  created_at: string;
}

interface SavedQueriesListProps {
  onSelectQuery: (content: string) => void;
}

export function SavedQueriesList({ onSelectQuery }: SavedQueriesListProps): React.JSX.Element {
  const [queries, setQueries] = useState<SavedQuery[]>([]);
  const [expanded, setExpanded] = useState(true);

  useEffect(() => {
    loadQueries();
  }, []);

  const loadQueries = async (): Promise<void> => {
    try {
      const result = await api.listSavedQueries(true); // Only pinned
      setQueries(result.queries || []);
    } catch (err) {
      console.error('Failed to load saved queries:', err);
    }
  };

  const handleDelete = async (id: string): Promise<void> => {
    try {
      await api.deleteSavedQuery(id);
      await loadQueries();
    } catch (err) {
      console.error('Failed to delete query:', err);
    }
  };

  if (queries.length === 0) {
    return <></>;
  }

  return (
    <div style={{ marginTop: '1rem', padding: '0.5rem' }}>
      <div
        style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', marginBottom: '0.5rem', cursor: 'pointer' }}
        onClick={() => setExpanded(!expanded)}
      >
        <BookmarkIcon />
        <Title headingLevel="h3" size="md">Saved</Title>
      </div>

      {expanded && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: '0.25rem' }}>
          {queries.map((query) => (
            <div
              key={query.id}
              style={{
                padding: '0.5rem',
                borderRadius: '4px',
                cursor: 'pointer',
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
              }}
              onMouseEnter={(e) => {
                e.currentTarget.style.backgroundColor = 'var(--pf-t--global--background--color--secondary--default)';
                const btn = e.currentTarget.querySelector('.delete-btn') as HTMLElement;
                if (btn) btn.style.display = 'block';
              }}
              onMouseLeave={(e) => {
                e.currentTarget.style.backgroundColor = 'transparent';
                const btn = e.currentTarget.querySelector('.delete-btn') as HTMLElement;
                if (btn) btn.style.display = 'none';
              }}
              onClick={() => onSelectQuery(query.content)}
            >
              <Tooltip content={query.content}>
                <span style={{ fontSize: '0.9rem' }}>{query.name}</span>
              </Tooltip>
              <button
                className="delete-btn"
                onClick={(e) => {
                  e.stopPropagation();
                  handleDelete(query.id);
                }}
                style={{
                  display: 'none',
                  background: 'none',
                  border: 'none',
                  cursor: 'pointer',
                  padding: '4px',
                  color: 'var(--pf-t--global--text--color--subtle)',
                }}
                aria-label="Delete saved query"
              >
                <TimesIcon />
              </button>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
