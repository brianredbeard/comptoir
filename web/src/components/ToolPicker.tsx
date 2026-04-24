import { Menu, MenuContent, MenuItem, MenuList } from '@patternfly/react-core';
import { AvailableTool } from '../api/mcp';

interface ToolPickerProps {
  filterText: string;
  tools: AvailableTool[] | null;
  onSelect: (tool: AvailableTool) => void;
  position: { top: number; left: number; maxHeight?: number };
}

export function ToolPicker({ filterText, tools, onSelect, position }: ToolPickerProps): React.JSX.Element {
  const loading = tools === null;
  const toolList = tools ?? [];

  const filtered = toolList.filter(tool =>
    tool.name.toLowerCase().includes(filterText.toLowerCase()) ||
    tool.description.toLowerCase().includes(filterText.toLowerCase())
  );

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
          Loading tools...
        </div>
      ) : filtered.length === 0 ? (
        <div style={{ padding: '1rem', textAlign: 'center', color: '#6a6e73' }}>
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
                  <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', width: '100%' }}>
                    <span style={{ fontWeight: 600, color: '#0066cc' }}>
                      {tool.name}
                    </span>
                    <span style={{ flex: 1, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', fontSize: '0.85rem', color: '#6a6e73' }}>
                      {tool.description}
                    </span>
                    <span style={{ fontSize: '0.7rem', color: '#8a8d90', padding: '0.125rem 0.375rem', backgroundColor: '#f0f0f0', borderRadius: '3px' }}>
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
