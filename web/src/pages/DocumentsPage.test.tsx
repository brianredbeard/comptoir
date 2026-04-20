import { describe, it, expect, vi, beforeEach } from 'vitest';
import { waitFor } from '@testing-library/react';
import { renderWithAuth, mockUser } from '../test/helpers';
import { DocumentsPage } from './DocumentsPage';

const mockUseAuth = vi.fn();

vi.mock('../auth/AuthProvider', () => ({
  useAuth: () => mockUseAuth(),
}));

describe('DocumentsPage', () => {
  beforeEach(() => {
    mockUseAuth.mockReturnValue({
      user: mockUser,
      loading: false,
      logout: vi.fn(),
    });
  });

  it('renders documents page', async () => {
    const { container } = renderWithAuth(<DocumentsPage />);

    await waitFor(() => {
      expect(container.textContent).toBeTruthy();
      expect(container.querySelector('button')).toBeInTheDocument();
    });
  });
});
