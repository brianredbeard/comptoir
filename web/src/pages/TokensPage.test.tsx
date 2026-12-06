import { describe, it, expect, vi, beforeEach } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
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

  it('renders tokens page with heading and create button', async () => {
    renderWithAuth(<TokensPage />);

    await waitFor(() => {
      expect(screen.getByRole('heading', { name: /Personal Access Tokens/i })).toBeInTheDocument();
      expect(screen.getByRole('button', { name: /Create/i })).toBeInTheDocument();
    });
  });

  it('renders token list table', async () => {
    renderWithAuth(<TokensPage />);

    await waitFor(() => {
      expect(screen.getByText('CI Token')).toBeInTheDocument();
    });
  });

  it('shows scope descriptions in create modal', async () => {
    const user = userEvent.setup();
    renderWithAuth(<TokensPage />);

    await waitFor(() => {
      expect(screen.getByRole('button', { name: /Create Token/i })).toBeInTheDocument();
    });

    await user.click(screen.getByRole('button', { name: /Create Token/i }));

    await waitFor(() => {
      expect(screen.getByText(/Read conversations, messages, prompts, and feedback/i)).toBeInTheDocument();
      expect(screen.getByText(/Send messages and mutate conversation-/i)).toBeInTheDocument();
      expect(screen.getByText(/View system settings, users, and audit logs/i)).toBeInTheDocument();
      expect(screen.getByText(/Modify system settings, manage users and providers/i)).toBeInTheDocument();
    });
  });

  it('shows least-privilege note in create modal', async () => {
    const user = userEvent.setup();
    renderWithAuth(<TokensPage />);

    await waitFor(() => {
      expect(screen.getByRole('button', { name: /Create Token/i })).toBeInTheDocument();
    });

    await user.click(screen.getByRole('button', { name: /Create Token/i }));

    await waitFor(() => {
      expect(screen.getByText(/Choose only the access this token needs/i)).toBeInTheDocument();
    });
  });

  it('shows revoke confirmation modal', async () => {
    const user = userEvent.setup();
    renderWithAuth(<TokensPage />);

    await waitFor(() => {
      expect(screen.getByText('CI Token')).toBeInTheDocument();
    });

    await user.click(screen.getByRole('button', { name: /Revoke/i }));

    await waitFor(() => {
      expect(screen.getByText(/will stop working immediately/i)).toBeInTheDocument();
      expect(screen.getByText(/cannot be restored/i)).toBeInTheDocument();
    });
  });
});
