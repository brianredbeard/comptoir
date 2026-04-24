import { Menu, MenuContent, MenuItem, MenuList } from '@patternfly/react-core';
import { AvailableTool } from '../api/mcp';

interface ToolPickerProps {
  filterText: string;
  tools: AvailableTool[] | null;
  onSelect: (tool: AvailableTool) => void;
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

export function ToolPicker({ filterText, tools, onSelect, position }: ToolPickerProps): React.JSX.Element {
  const loading = tools === null;
  const toolList = tools ?? [];

  const filtered = toolList.filter(tool =>
    tool.name.toLowerCase().includes(filterText.toLowerCase()) ||
    tool.description.toLowerCase().includes(filterText.toLowerCase())
  );

  return (
    <div style={pickerOverlayStyle(position)}>
      {loading ? (
        <div style={{ padding: 'var(--pf-t--global--spacer--lg)', textAlign: 'center', color: 'var(--pf-t--global--text--color--subtle)' }}>
          Loading tools...
        </div>
      ) : filtered.length === 0 ? (
        <div style={{ padding: 'var(--pf-t--global--spacer--lg)', textAlign: 'center', color: 'var(--pf-t--global--text--color--subtle)' }}>
          {toolList.length === 0 ? 'No tools available' : 'No matching tools'}
        </div>
      ) : (
        <Menu onSelect={(_e, itemId) => {
          const tool = toolList.find(t => t.name === itemId);
          if (tool) onSelect(tool);
        }}>
          <MenuContent>
            <MenuList>
              {filtered.slice(0, 10).map(tool => (
                <MenuItem key={tool.name} itemId={tool.name}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 'var(--pf-t--global--spacer--sm)', width: '100%' }}>
                    <span style={{ fontWeight: 600, color: 'var(--pf-t--global--text--color--brand--default)' }}>
                      {tool.name}
                    </span>
                    <span style={{ flex: 1, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', fontSize: '0.85rem', color: 'var(--pf-t--global--text--color--subtle)' }}>
                      {tool.description}
                    </span>
                    <span style={{ fontSize: '0.7rem', color: 'var(--pf-t--global--text--color--subtle)', padding: '0.125rem 0.375rem', backgroundColor: 'var(--pf-t--global--background--color--secondary--default)', borderRadius: 'var(--pf-t--global--border--radius--small)' }}>
                      {tool.server_name}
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
