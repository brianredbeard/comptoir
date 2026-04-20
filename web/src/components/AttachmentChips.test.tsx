import { describe, it, expect, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithAuth } from '../test/helpers';
import { AttachmentChips } from './AttachmentChips';
import { Attachment } from '../api/attachments';

const mockAttachments: Attachment[] = [
  {
    id: 'att-1',
    conversation_id: 'conv-1',
    filename: 'document.pdf',
    mime_type: 'application/pdf',
    size_bytes: 2048000,
    storage_path: '/uploads/doc.pdf',
    category: 'document',
    mode: 'full',
    created_at: '2026-04-18T00:00:00Z',
  },
  {
    id: 'att-2',
    conversation_id: 'conv-1',
    filename: 'image.png',
    mime_type: 'image/png',
    size_bytes: 512000,
    storage_path: '/uploads/img.png',
    category: 'image',
    mode: 'rag',
    created_at: '2026-04-18T00:00:00Z',
  },
];

describe('AttachmentChips', () => {
  it('renders attachment filenames and sizes', () => {
    renderWithAuth(
      <AttachmentChips
        attachments={mockAttachments}
        uploading={[]}
        onRemove={vi.fn()}
        onToggleMode={vi.fn()}
      />
    );

    expect(screen.getByText('document.pdf')).toBeInTheDocument();
    expect(screen.getByText(/2\.0 MB/)).toBeInTheDocument();
    expect(screen.getByText('image.png')).toBeInTheDocument();
    expect(screen.getByText(/500\.0 KB/)).toBeInTheDocument();
  });

  it('shows mode badges for non-image attachments', () => {
    renderWithAuth(
      <AttachmentChips
        attachments={mockAttachments}
        uploading={[]}
        onRemove={vi.fn()}
        onToggleMode={vi.fn()}
      />
    );

    // First attachment is PDF (mode: 'full'), second is image (no mode toggle)
    expect(screen.getByText('Full')).toBeInTheDocument();
    // Image attachments don't show mode toggle
    const ragLabels = screen.queryAllByText('RAG');
    expect(ragLabels).toHaveLength(0);
  });

  it('calls onRemove when remove button clicked', () => {
    const onRemove = vi.fn();

    renderWithAuth(
      <AttachmentChips
        attachments={[mockAttachments[0]]}
        uploading={[]}
        onRemove={onRemove}
        onToggleMode={vi.fn()}
      />
    );

    screen.getByRole('button', { name: /remove/i }).click();

    expect(onRemove).toHaveBeenCalledWith('att-1');
  });

  it('calls onToggleMode when mode clicked', () => {
    const onToggleMode = vi.fn();

    renderWithAuth(
      <AttachmentChips
        attachments={[mockAttachments[0]]}
        uploading={[]}
        onRemove={vi.fn()}
        onToggleMode={onToggleMode}
      />
    );

    screen.getByText('Full').click();

    expect(onToggleMode).toHaveBeenCalledWith('att-1', 'rag');
  });

  it('shows uploading spinner for pending uploads', () => {
    renderWithAuth(
      <AttachmentChips
        attachments={mockAttachments}
        uploading={['att-1']} // Mark first attachment as uploading
        onRemove={vi.fn()}
        onToggleMode={vi.fn()}
      />
    );

    // Spinner should be present for uploading attachment
    expect(document.querySelector('.pf-v6-c-spinner')).toBeInTheDocument();
  });
});
