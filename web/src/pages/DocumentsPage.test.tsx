import { describe, it, expect, vi, beforeEach } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { renderWithAuth, mockUser } from '../test/helpers';
import { DocumentsPage } from './DocumentsPage';

const mockUseAuth = vi.fn();
const mockUseHealth = vi.fn();

vi.mock('../auth/AuthProvider', () => ({
  useAuth: () => mockUseAuth(),
}));

vi.mock('../hooks/useHealth', () => ({
  useHealth: () => mockUseHealth(),
}));

describe('DocumentsPage', () => {
  beforeEach(() => {
    mockUseAuth.mockReturnValue({
      user: mockUser,
      loading: false,
      logout: vi.fn(),
    });
    mockUseHealth.mockReturnValue({
      db: 'ok',
      spicedb: 'ok',
      providers: 'ok',
      rag: 'ok',
    });
  });

  it('renders documents page', async () => {
    const { container } = renderWithAuth(<DocumentsPage />);

    await waitFor(() => {
      expect(container.textContent).toBeTruthy();
      expect(container.querySelector('button')).toBeInTheDocument();
    });
  });

  it('shows guided sections layout with explainer text', async () => {
    renderWithAuth(<DocumentsPage />);

    await waitFor(() => {
      expect(screen.getByText(/Documents add knowledge to your workspace/i)).toBeInTheDocument();
    });
  });

  it('shows all four sections: workspace, upload, readiness, usage', async () => {
    renderWithAuth(<DocumentsPage />);

    await waitFor(() => {
      expect(screen.getByText(/Choose Workspace/i)).toBeInTheDocument();
      expect(screen.getByText(/Upload Documents/i)).toBeInTheDocument();
      expect(screen.getByText(/Document Readiness/i)).toBeInTheDocument();
      expect(screen.getByText(/How to Use Ready Documents/i)).toBeInTheDocument();
    });
  });

  it('shows status legend with all five status values', async () => {
    renderWithAuth(<DocumentsPage />);

    await waitFor(() => {
      expect(screen.getByText(/Queued:/i)).toBeInTheDocument();
      expect(screen.getByText(/Processing:/i)).toBeInTheDocument();
      expect(screen.getByText(/Ready:/i)).toBeInTheDocument();
      expect(screen.getByText(/Failed:/i)).toBeInTheDocument();
      expect(screen.getByText(/Unavailable:/i)).toBeInTheDocument();
    });
  });

  it('shows usage note mentioning automatic context and # focus', async () => {
    renderWithAuth(<DocumentsPage />);

    await waitFor(() => {
      expect(screen.getByText(/automatically available as context/i)).toBeInTheDocument();
      expect(screen.getByText(/focus on specific documents/i)).toBeInTheDocument();
    });
  });

  it('shows warning alert when RAG service is unavailable', async () => {
    mockUseHealth.mockReturnValue({
      db: 'ok',
      spicedb: 'ok',
      providers: 'ok',
      rag: 'unavailable',
    });

    renderWithAuth(<DocumentsPage />);

    await waitFor(() => {
      expect(screen.getByText(/Document indexing is not available/i)).toBeInTheDocument();
      expect(screen.getByText(/knowledge service is not configured/i)).toBeInTheDocument();
    });
  });

  it('shows danger alert when RAG service has an error', async () => {
    mockUseHealth.mockReturnValue({
      db: 'ok',
      spicedb: 'ok',
      providers: 'ok',
      rag: 'error',
    });

    renderWithAuth(<DocumentsPage />);

    await waitFor(() => {
      expect(screen.getByText(/Document indexing service error/i)).toBeInTheDocument();
      expect(screen.getByText(/experiencing issues/i)).toBeInTheDocument();
    });
  });
});
