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

const pickerOverlayStyle = (position: { top: number; left: number; maxHeight?: number }): React.CSSProperties => ({
  position: 'fixed',
  top: position.top + 'px',
  left: position.left + 'px',
  transform: 'translateY(-100%)',
  zIndex: 1000,
  minWidth: '300px',
  maxWidth: '500px',
  maxHeight: (position.maxHeight ?? 320) + 'px',
  overflowY: 'auto',
  backgroundColor: 'var(--pf-t--global--background--color--primary--default)',
  border: '1px solid var(--pf-t--global--border--color--default)',
  borderRadius: 'var(--pf-t--global--border--radius--small)',
  boxShadow: 'var(--pf-t--global--box-shadow--md)',
});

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
    <div style={pickerOverlayStyle(position)}>
      {loading ? (
        <div style={{ padding: 'var(--pf-t--global--spacer--lg)', textAlign: 'center', color: 'var(--pf-t--global--text--color--subtle)' }}>
          Loading commands...
        </div>
      ) : showSavedQueries ? (
        filteredQueries.length === 0 ? (
          <div style={{ padding: 'var(--pf-t--global--spacer--lg)', textAlign: 'center', color: 'var(--pf-t--global--text--color--subtle)' }}>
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
                      <div style={{ display: 'flex', alignItems: 'center', gap: 'var(--pf-t--global--spacer--sm)', width: '100%' }}>
                        <span style={{ fontWeight: 600, color: 'var(--pf-t--global--text--color--brand--default)' }}>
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
        <div style={{ padding: 'var(--pf-t--global--spacer--lg)', textAlign: 'center', color: 'var(--pf-t--global--text--color--subtle)' }}>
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
                  <div style={{ display: 'flex', alignItems: 'center', gap: 'var(--pf-t--global--spacer--sm)', width: '100%' }}>
                    <span style={{ fontWeight: 600, color: 'var(--pf-t--global--text--color--brand--default)' }}>
                      /{template.command}
                    </span>
                    <span style={{ flex: 1, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                      {template.name}
                    </span>
                    <span style={{ fontSize: '0.75rem', color: 'var(--pf-t--global--text--color--subtle)', padding: '0.125rem 0.5rem', backgroundColor: 'var(--pf-t--global--background--color--secondary--default)', borderRadius: 'var(--pf-t--global--border--radius--small)' }}>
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
