import { memo } from 'react';
import { Label, Button, Spinner, Flex } from '@patternfly/react-core';
import { FileIcon, FileImageIcon, FileCodeIcon, FilePdfIcon, TimesIcon } from '@patternfly/react-icons';
import { Attachment } from '../api/attachments';

interface AttachmentChipsProps {
  attachments: Attachment[];
  uploading?: string[]; // IDs of attachments currently uploading
  onRemove: (id: string) => void;
  onToggleMode?: (id: string, mode: 'full' | 'rag') => void;
}

function getCategoryIcon(category: string): React.ReactNode {
  switch (category) {
    case 'image': return <FileImageIcon />;
    case 'code': return <FileCodeIcon />;
    case 'pdf': return <FilePdfIcon />;
    default: return <FileIcon />;
  }
}

function formatSize(bytes: number): string {
  if (bytes < 1024) return bytes + ' B';
  if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(1) + ' KB';
  return (bytes / (1024 * 1024)).toFixed(1) + ' MB';
}

export const AttachmentChips = memo(function AttachmentChips({ attachments, uploading = [], onRemove, onToggleMode }: AttachmentChipsProps): React.JSX.Element {
  if (attachments.length === 0) return <></>;

  return (
    <div style={{ padding: '0.5rem 1rem', borderTop: '1px solid #d2d2d2', backgroundColor: '#f5f5f5' }}>
      <div style={{ fontSize: '0.75rem', fontWeight: 600, marginBottom: '0.25rem', color: '#6a6e73' }}>
        Attachments:
      </div>
      <Flex spaceItems={{ default: 'spaceItemsSm' }} style={{ flexWrap: 'wrap' }}>
        {attachments.map(att => {
          const isUploading = uploading.includes(att.id);
          const showModeToggle = att.category !== 'image' && !isUploading;
          const truncatedName = att.filename.length > 25
            ? att.filename.substring(0, 22) + '...'
            : att.filename;

          return (
            <div key={att.id} style={{
              display: 'flex',
              alignItems: 'center',
              gap: '0.5rem',
              padding: '0.25rem 0.5rem',
              backgroundColor: 'white',
              border: '1px solid #d2d2d2',
              borderRadius: '4px',
            }}>
              {isUploading ? <Spinner size="sm" /> : getCategoryIcon(att.category)}
              <span style={{ fontSize: '0.85rem' }}>{truncatedName}</span>
              <span style={{ fontSize: '0.75rem', color: '#6a6e73' }}>
                ({formatSize(att.size_bytes)})
              </span>
              {showModeToggle && onToggleMode && (
                <Label color={att.mode === 'full' ? 'blue' : 'purple'}>
                  <Button
                    variant="link"
                    style={{ padding: 0, fontSize: '0.75rem', color: 'inherit' }}
                    onClick={() => onToggleMode(att.id, att.mode === 'full' ? 'rag' : 'full')}
                  >
                    {att.mode === 'full' ? 'Full' : 'RAG'}
                  </Button>
                </Label>
              )}
              {!isUploading && (
                <Button
                  variant="plain"
                  size="sm"
                  icon={<TimesIcon />}
                  onClick={() => onRemove(att.id)}
                  aria-label={`Remove ${att.filename}`}
                  style={{ padding: '2px', minWidth: 'auto' }}
                />
              )}
            </div>
          );
        })}
      </Flex>
    </div>
  );
});
