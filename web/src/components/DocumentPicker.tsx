import { Menu, MenuContent, MenuItem, MenuList, MenuGroup } from '@patternfly/react-core';
import { FileIcon, FilePdfIcon, CheckIcon } from '@patternfly/react-icons';
import { Document } from '../api/documents';
import { AvailableTool } from '../api/mcp';

interface DocumentPickerProps {
  filterText: string;
  documents: Document[] | null;
  tools?: AvailableTool[];
  onSelect: (doc: Document) => void;
  onSelectTool?: (tool: AvailableTool) => void;
  position: { top: number; left: number; maxHeight?: number };
}

function getDocIcon(mimeType: string): React.ReactNode {
  if (mimeType.includes('pdf')) return <FilePdfIcon />;
  return <FileIcon />;
}

function formatSize(bytes: number): string {
  if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(1) + ' KB';
  return (bytes / (1024 * 1024)).toFixed(1) + ' MB';
}

export function DocumentPicker({ filterText, documents, tools, onSelect, onSelectTool, position }: DocumentPickerProps): React.JSX.Element {
  const loading = documents === null;
  const docs = documents ?? [];
  const toolList = tools ?? [];

  const filteredDocs = docs.filter(doc =>
    doc.filename.toLowerCase().includes(filterText.toLowerCase())
  );

  const filteredTools = toolList.filter(tool =>
    tool.name.toLowerCase().includes(filterText.toLowerCase()) ||
    tool.description.toLowerCase().includes(filterText.toLowerCase())
  );

  const hasResults = filteredDocs.length > 0 || filteredTools.length > 0;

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
          Loading...
        </div>
      ) : !hasResults ? (
        <div style={{ padding: '1rem', textAlign: 'center', color: '#6a6e73' }}>
          No matching documents or tools
        </div>
      ) : (
        <Menu onSelect={(_e, itemId) => {
          if (typeof itemId === 'string' && itemId.startsWith('tool:')) {
            const toolName = itemId.substring(5);
            const tool = toolList.find(t => t.name === toolName);
            if (tool && onSelectTool) onSelectTool(tool);
          } else {
            const doc = docs.find(d => d.id === itemId);
            if (doc) onSelect(doc);
          }
        }}>
          <MenuContent>
            {filteredTools.length > 0 && (
              <MenuGroup label="MCP Tools">
                <MenuList>
                  {filteredTools.slice(0, 10).map(tool => (
                    <MenuItem key={`tool:${tool.name}`} itemId={`tool:${tool.name}`}>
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
              </MenuGroup>
            )}
            {filteredDocs.length > 0 && (
              <MenuGroup label={filteredTools.length > 0 ? "Documents" : undefined}>
                <MenuList>
                  {filteredDocs.map(doc => (
                    <MenuItem key={doc.id} itemId={doc.id}>
                      <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', width: '100%' }}>
                        {getDocIcon(doc.mime_type)}
                        <span style={{ flex: 1, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                          {doc.filename}
                        </span>
                        <span style={{ fontSize: '0.75rem', color: '#6a6e73' }}>
                          {formatSize(doc.size_bytes)}
                        </span>
                        {doc.status === 'ready' && <CheckIcon style={{ color: 'green' }} />}
                      </div>
                    </MenuItem>
                  ))}
                </MenuList>
              </MenuGroup>
            )}
          </MenuContent>
        </Menu>
      )}
    </div>
  );
}
