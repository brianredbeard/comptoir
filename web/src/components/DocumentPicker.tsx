import { Menu, MenuContent, MenuItem, MenuList } from '@patternfly/react-core';
import { FileIcon, FilePdfIcon, CheckIcon } from '@patternfly/react-icons';
import { Document } from '../api/documents';

interface DocumentPickerProps {
  filterText: string;
  documents: Document[] | null;
  onSelect: (doc: Document) => void;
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

export function DocumentPicker({ filterText, documents, onSelect, position }: DocumentPickerProps): React.JSX.Element {
  const loading = documents === null;
  const docs = documents ?? [];

  const filtered = docs.filter(doc =>
    doc.filename.toLowerCase().includes(filterText.toLowerCase())
  );

  return (
    <div style={pickerOverlayStyle(position)}>
      {loading ? (
        <div style={{ padding: 'var(--pf-t--global--spacer--lg)', textAlign: 'center', color: 'var(--pf-t--global--text--color--subtle)' }}>
          Loading documents...
        </div>
      ) : filtered.length === 0 ? (
        <div style={{ padding: 'var(--pf-t--global--spacer--lg)', textAlign: 'center', color: 'var(--pf-t--global--text--color--subtle)' }}>
          {documents.length === 0 ? 'No documents in this workspace' : 'No matching documents'}
        </div>
      ) : (
        <Menu onSelect={(_e, itemId) => {
          const doc = docs.find(d => d.id === itemId);
          if (doc) onSelect(doc);
        }}>
          <MenuContent>
            <MenuList>
              {filtered.map(doc => (
                <MenuItem key={doc.id} itemId={doc.id}>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 'var(--pf-t--global--spacer--sm)', width: '100%' }}>
                    {getDocIcon(doc.mime_type)}
                    <span style={{ flex: 1, overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
                      {doc.filename}
                    </span>
                    <span style={{ fontSize: '0.75rem', color: 'var(--pf-t--global--text--color--subtle)' }}>
                      {formatSize(doc.size_bytes)}
                    </span>
                    {doc.status === 'ready' && <CheckIcon style={{ color: 'var(--pf-t--global--icon--color--status--success--default)' }} />}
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
