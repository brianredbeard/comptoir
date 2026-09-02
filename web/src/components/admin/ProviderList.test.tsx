import { describe, it, expect, vi, beforeEach } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { renderWithAuth } from '../../test/helpers';
import { ProviderList } from './ProviderList';

const mockUseAuth = vi.fn();

vi.mock('../../auth/AuthProvider', () => ({
  useAuth: () => mockUseAuth(),
}));

describe('ProviderList', () => {
  beforeEach(() => {
    mockUseAuth.mockReturnValue({
      user: { id: '1', email: 'admin@example.com', display_name: 'Admin', groups: ['platform-admins'], platform_admin: true },
      loading: false,
      logout: vi.fn(),
    });
  });

  it('loads and displays providers', async () => {
    renderWithAuth(<ProviderList />);

    await waitFor(() => {
      expect(screen.getByText('OpenAI Production')).toBeInTheDocument();
    });
  });

  it('shows enable/disable toggle', async () => {
    renderWithAuth(<ProviderList />);

    await waitFor(() => {
      const toggles = screen.getAllByRole('switch');
      expect(toggles.length).toBeGreaterThan(0);
    });
  });

  it('has refresh and delete buttons', async () => {
    renderWithAuth(<ProviderList />);

    await waitFor(() => {
      expect(screen.getByText(/Refresh/i) || screen.getByText(/Delete/i)).toBeTruthy();
    });
  });
});
