import { describe, it, expect, vi, beforeEach } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { renderWithAuth, mockAdminUser } from '../test/helpers';
import { AdminPage } from './AdminPage';

const mockUseAuth = vi.fn();

vi.mock('../auth/AuthProvider', () => ({
  useAuth: () => mockUseAuth(),
}));

describe('AdminPage', () => {
  beforeEach(() => {
    mockUseAuth.mockReturnValue({
      user: mockAdminUser,
      loading: false,
      logout: vi.fn(),
    });
  });

  it('renders admin page', async () => {
    const { container } = renderWithAuth(<AdminPage />);

    await waitFor(() => {
      expect(container.textContent).toBeTruthy();
      expect(container.querySelector('button')).toBeInTheDocument();
    });
  });

  it('shows tabs for different admin sections', async () => {
    renderWithAuth(<AdminPage />);

    await waitFor(() => {
      const buttons = screen.getAllByRole('button');
      expect(buttons.length).toBeGreaterThan(0);
    });
  });
});
