import { describe, it, expect } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithAuth } from '../test/helpers';
import { AttachmentDisplay } from './AttachmentDisplay';
import { Attachment } from '../api/attachments';

const imageAttachment: Attachment = {
  id: 'att-img',
  conversation_id: 'conv-1',
  filename: 'screenshot.png',
  mime_type: 'image/png',
  size_bytes: 102400,
  storage_path: '/uploads/screenshot.png',
  category: 'image',
  mode: 'full',
  created_at: '2026-04-18T00:00:00Z',
  url: '/public/uploads/screenshot.png',
};

const documentAttachment: Attachment = {
  id: 'att-doc',
  conversation_id: 'conv-1',
  filename: 'report.pdf',
  mime_type: 'application/pdf',
  size_bytes: 2048000,
  storage_path: '/uploads/report.pdf',
  category: 'document',
  mode: 'full',
  created_at: '2026-04-18T00:00:00Z',
  url: '/public/uploads/report.pdf',
};

describe('AttachmentDisplay', () => {
  it('renders inline image preview', () => {
    renderWithAuth(<AttachmentDisplay attachments={[imageAttachment]} />);

    const img = screen.getByRole('img', { name: 'screenshot.png' });
    expect(img).toBeInTheDocument();
    expect(img).toHaveAttribute('src', '/api/v1/conversations/conv-1/attachments/att-img/download');
  });

  it('renders non-image as metadata strip with download link', () => {
    renderWithAuth(<AttachmentDisplay attachments={[documentAttachment]} />);

    expect(screen.getByText('report.pdf')).toBeInTheDocument();
    expect(screen.getByText('2.0 MB')).toBeInTheDocument();

    const link = screen.getByRole('link', { name: /download/i });
    expect(link).toHaveAttribute('href', '/api/v1/conversations/conv-1/attachments/att-doc/download');
  });

  it('handles empty attachments array', () => {
    const { container } = renderWithAuth(<AttachmentDisplay attachments={[]} />);

    expect(container.firstChild).toBeNull();
  });

  it('handles empty attachments gracefully', () => {
    const { container } = renderWithAuth(<AttachmentDisplay attachments={[]} />);

    // Component should render nothing for empty array
    expect(container.querySelector('[style*="padding"]')).not.toBeInTheDocument();
  });

  it('renders multiple attachments', () => {
    renderWithAuth(<AttachmentDisplay attachments={[imageAttachment, documentAttachment]} />);

    expect(screen.getByRole('img', { name: 'screenshot.png' })).toBeInTheDocument();
    expect(screen.getByText('report.pdf')).toBeInTheDocument();
  });
});
