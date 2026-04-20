import { describe, it, expect, vi, beforeEach } from 'vitest';
import { waitFor } from '@testing-library/react';
import { renderWithAuth, mockUser } from '../test/helpers';
import { TokensPage } from './TokensPage';

const mockUseAuth = vi.fn();

vi.mock('../auth/AuthProvider', () => ({
  useAuth: () => mockUseAuth(),
}));

describe('TokensPage', () => {
  beforeEach(() => {
    mockUseAuth.mockReturnValue({
      user: mockUser,
      loading: false,
      logout: vi.fn(),
    });
  });

  it('renders tokens page', async () => {
    const { container } = renderWithAuth(<TokensPage />);

    await waitFor(() => {
      expect(container.textContent).toBeTruthy();
      expect(container.querySelector('button')).toBeInTheDocument();
    });
  });

  it('loads token list', async () => {
    const { container } = renderWithAuth(<TokensPage />);

    await waitFor(() => {
      const text = container.textContent || '';
      expect(text.includes('Token') || text.includes('CI') || text.includes('Create')).toBe(true);
    });
  });
});
