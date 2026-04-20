import { describe, it, expect, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithAuth } from '../test/helpers';
import { DocumentPicker } from './DocumentPicker';
import { Document } from '../api/documents';

const mockDocs: Document[] = [
  {
    id: 'doc-1',
    workspace_id: 'ws-1',
    filename: 'report.pdf',
    mime_type: 'application/pdf',
    size_bytes: 2048000,
    chunk_count: 10,
    status: 'ready',
    created_at: '2026-04-18T00:00:00Z',
  },
  {
    id: 'doc-2',
    workspace_id: 'ws-1',
    filename: 'analysis.txt',
    mime_type: 'text/plain',
    size_bytes: 5120,
    chunk_count: 2,
    status: 'ready',
    created_at: '2026-04-18T00:00:00Z',
  },
];

describe('DocumentPicker', () => {
  it('shows loading state', () => {
    renderWithAuth(
      <DocumentPicker
        filterText=""
        documents={null}
        onSelect={vi.fn()}
        position={{ top: 100, left: 50 }}
      />
    );

    expect(screen.getByText('Loading documents...')).toBeInTheDocument();
  });

  it('shows empty workspace message', () => {
    renderWithAuth(
      <DocumentPicker
        filterText=""
        documents={[]}
        onSelect={vi.fn()}
        position={{ top: 100, left: 50 }}
      />
    );

    expect(screen.getByText('No documents in this workspace')).toBeInTheDocument();
  });

  it('renders document list with size', () => {
    renderWithAuth(
      <DocumentPicker
        filterText=""
        documents={mockDocs}
        onSelect={vi.fn()}
        position={{ top: 100, left: 50 }}
      />
    );

    expect(screen.getByText('report.pdf')).toBeInTheDocument();
    expect(screen.getByText('2.0 MB')).toBeInTheDocument();
    expect(screen.getByText('analysis.txt')).toBeInTheDocument();
    expect(screen.getByText('5.0 KB')).toBeInTheDocument();
  });

  it('filters by filename', () => {
    renderWithAuth(
      <DocumentPicker
        filterText="report"
        documents={mockDocs}
        onSelect={vi.fn()}
        position={{ top: 100, left: 50 }}
      />
    );

    expect(screen.getByText('report.pdf')).toBeInTheDocument();
    expect(screen.queryByText('analysis.txt')).not.toBeInTheDocument();
  });

  it('shows no matches message when filtered empty', () => {
    renderWithAuth(
      <DocumentPicker
        filterText="nonexistent"
        documents={mockDocs}
        onSelect={vi.fn()}
        position={{ top: 100, left: 50 }}
      />
    );

    expect(screen.getByText('No matching documents')).toBeInTheDocument();
  });

  it('calls onSelect when document clicked', () => {
    const onSelect = vi.fn();

    renderWithAuth(
      <DocumentPicker
        filterText=""
        documents={mockDocs}
        onSelect={onSelect}
        position={{ top: 100, left: 50 }}
      />
    );

    screen.getByText('report.pdf').click();

    expect(onSelect).toHaveBeenCalledWith(mockDocs[0]);
  });
});
