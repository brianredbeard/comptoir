import { useState } from 'react';
import { Button } from '@patternfly/react-core';
import { FileIcon, FileImageIcon, FileCodeIcon, FilePdfIcon, DownloadIcon } from '@patternfly/react-icons';
import { Attachment } from '../api/attachments';

interface AttachmentDisplayProps {
  attachments: Attachment[];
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

function getAttachmentUrl(att: Attachment): string {
  // Authenticated, conversation-authorized download endpoint. A same-origin
  // browser GET (img src / anchor href) carries the session cookie, so no
  // fetch/blob is needed. The legacy public /public/uploads/ path is gone.
  if (att.conversation_id && att.id) {
    return `/api/v1/conversations/${att.conversation_id}/attachments/${att.id}/download`;
  }
  return '';
}

export function AttachmentDisplay({ attachments }: AttachmentDisplayProps): React.JSX.Element {
  const [fullSizeImage, setFullSizeImage] = useState<string | null>(null);

  if (attachments.length === 0) return <></>;

  const images = attachments.filter(a => a.category === 'image');
  const nonImages = attachments.filter(a => a.category !== 'image');

  return (
    <div style={{ marginTop: '0.5rem' }}>
      {/* Inline image previews */}
      {images.map(img => (
        <div key={img.id} style={{ marginBottom: '0.5rem' }}>
          <img
            src={getAttachmentUrl(img)}
            alt={img.filename}
            loading="lazy"
            style={{
              maxWidth: '400px',
              maxHeight: '300px',
              borderRadius: '4px',
              cursor: 'pointer',
              border: '1px solid var(--pf-t--global--border--color--default)',
            }}
            onClick={() => window.open(getAttachmentUrl(img), '_blank')}
          />
        </div>
      ))}

      {/* Non-image attachment metadata strip */}
      {nonImages.length > 0 && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: '0.25rem', marginTop: '0.5rem' }}>
          {nonImages.map(att => (
            <div
              key={att.id}
              style={{
                display: 'flex',
                alignItems: 'center',
                gap: '0.5rem',
                padding: '0.5rem',
                backgroundColor: 'var(--pf-t--global--background--color--secondary--default)',
                border: '1px solid var(--pf-t--global--border--color--default)',
                borderRadius: '4px',
                fontSize: '0.85rem',
              }}
            >
              {getCategoryIcon(att.category)}
              <span style={{ flex: 1, fontWeight: 500 }}>{att.filename}</span>
              <span style={{ color: 'var(--pf-t--global--text--color--subtle)' }}>{formatSize(att.size_bytes)}</span>
              <Button
                variant="link"
                size="sm"
                icon={<DownloadIcon />}
                component="a"
                href={getAttachmentUrl(att)}
                target="_blank"
                download={att.filename}
              >
                Download
              </Button>
            </div>
          ))}
        </div>
      )}

      {/* Full-size image modal (optional future enhancement) */}
      {fullSizeImage && (
        <div
          style={{
            position: 'fixed',
            top: 0,
            left: 0,
            right: 0,
            bottom: 0,
            backgroundColor: 'rgba(0,0,0,0.8)',
            zIndex: 1000,
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'center',
          }}
          onClick={() => setFullSizeImage(null)}
        >
          <img src={fullSizeImage} alt="Full size" style={{ maxWidth: '90%', maxHeight: '90%' }} />
        </div>
      )}
    </div>
  );
}
