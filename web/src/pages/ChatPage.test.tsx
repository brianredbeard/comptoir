import { describe, it, expect, vi, beforeEach } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { renderWithAuth, mockUser } from '../test/helpers';
import { ChatPage } from './ChatPage';

const mockUseAuth = vi.fn();

vi.mock('../auth/AuthProvider', () => ({
  useAuth: () => mockUseAuth(),
}));

describe('ChatPage', () => {
  beforeEach(() => {
    mockUseAuth.mockReturnValue({
      user: mockUser,
      loading: false,
      logout: vi.fn(),
    });
  });

  it('renders conversation sidebar', async () => {
    renderWithAuth(<ChatPage />);

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'New Chat' })).toBeInTheDocument();
    });
  });

  it('shows empty state when no conversation selected', async () => {
    renderWithAuth(<ChatPage />);

    await waitFor(() => {
      expect(screen.getByText(/Select a conversation/i)).toBeInTheDocument();
    });
  });

  it('renders model picker in empty state', async () => {
    renderWithAuth(<ChatPage />);

    await waitFor(() => {
      expect(screen.getByText(/Select a conversation/i)).toBeInTheDocument();
    });

    // Model picker should be present
    const buttons = screen.getAllByRole('button');
    expect(buttons.length).toBeGreaterThan(1);
  });
});
