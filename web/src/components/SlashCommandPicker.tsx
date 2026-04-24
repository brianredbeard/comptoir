import { Menu, MenuContent, MenuItem, MenuList, MenuGroup } from '@patternfly/react-core';
import { PromptTemplate } from '../api/prompts';

interface SavedQuery {
  id: string;
  name: string;
  content: string;
}

interface SlashCommandPickerProps {
  filterText: string;
  commands: PromptTemplate[] | null;
  savedQueries?: SavedQuery[] | null;
  onSelect: (template: PromptTemplate) => void;
  onSelectSaved?: (content: string) => void;
  position: { top: number; left: number; maxHeight?: number };
}

export function SlashCommandPicker({ filterText, commands, savedQueries, onSelect, onSelectSaved, position }: SlashCommandPickerProps): React.JSX.Element {
  const loading = commands === null;
  const templates = commands ?? [];
  const queries = savedQueries ?? [];

  const showSavedQueries = filterText.toLowerCase().startsWith('saved');

  const filteredTemplates = showSavedQueries ? [] : templates.filter(t =>
    t.command && (
      t.command.includes(filterText.toLowerCase()) ||
      t.name.toLowerCase().includes(filterText.toLowerCase())
    )
  );

  const filteredQueries = showSavedQueries ? queries.filter(q =>
    q.name.toLowerCase().includes(filterText.substring(5).trim().toLowerCase())
  ) : [];

  return (
    <div
      style={{
        position: 'fixed',
        top: position.top + 'px',
        left: position.left + 'px',
        transform: 'translateY(-100%)',
        zIndex: 1000,
        minWidth: '300px',
        maxWidth: '500px',
        maxHeight: (position.maxHeight ?? 320) + 'px',
        overflowY: 'auto',
        backgroundColor: 'white',
        border: '1px solid #d2d2d2',
        borderRadius: '4px',
        boxShadow: '0 2px 8px rgba(0,0,0,0.15)',
      }}
    >
      {loading ? (
        <div style={{ padding: '1rem', textAlign: 'center', color: '#6a6e73' }}>
          Loading commands...
        </div>
      ) : showSavedQueries ? (
        filteredQueries.length === 0 ? (
          <div style={{ padding: '1rem', textAlign: 'center', color: '#6a6e73' }}>
            No saved queries
          </div>
        ) : (
          <Menu onSelect={(_e, itemId) => {
            const query = queries.find(q => q.id === itemId);
            if (query && onSelectSaved) onSelectSaved(query.content);
          }}>
            <MenuContent>
              <MenuGroup label="Saved Queries">
                <MenuList>
                  {filteredQueries.slice(0, 10).map(query => (
                    <MenuItem key={query.id} itemId={query.id}>
                      <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', width: '100%' }}>
                        <span style={{ fontWeight: 600, color: '#0066cc' }}>
                          {query.name}
                        </span>
                      </div>
                    </MenuItem>
                  ))}
                </MenuList>
              </MenuGroup>
            </MenuContent>
          </Menu>
        )
      ) : filteredTemplates.length === 0 ? (
        <div style={{ padding: '1rem', textAlign: 'center', color: '#6a6e73' }}>
          {templates.length === 0 ? 'No slash commands available' : 'No matching commands'}
        </div>
      ) : (
        <Menu onSelect={(_e, itemId) => {
          const template = templates.find(t => t.id === itemId);
          if (template) onSelect(template);
        }}>
          <MenuContent>
            <MenuList>
              {filteredTemplates.slice(0, 10).map(template => (
                <MenuItem key={template.id} itemId={template.id}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', width: '100%' }}>
                    <span style={{ fontWeight: 600, color: '#0066cc' }}>
                      /{template.command}
                    </span>
                    <span style={{ flex: 1, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                      {template.name}
                    </span>
                    <span style={{ fontSize: '0.75rem', color: '#6a6e73', padding: '0.125rem 0.5rem', backgroundColor: '#f0f0f0', borderRadius: '3px' }}>
                      v{template.version}
                    </span>
                  </div>
                </MenuItem>
              ))}
            </MenuList>
          </MenuContent>
        </Menu>
      )}
    </div>
  );
}
