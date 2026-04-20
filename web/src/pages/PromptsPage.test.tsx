import { describe, it, expect, vi, beforeEach } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { renderWithAuth, mockUser } from '../test/helpers';
import { PromptsPage } from './PromptsPage';

const mockUseAuth = vi.fn();

vi.mock('../auth/AuthProvider', () => ({
  useAuth: () => mockUseAuth(),
}));

describe('PromptsPage', () => {
  beforeEach(() => {
    mockUseAuth.mockReturnValue({
      user: mockUser,
      loading: false,
      logout: vi.fn(),
    });
  });

  it('renders prompts page with table', async () => {
    renderWithAuth(<PromptsPage />);

    await waitFor(() => {
      expect(screen.getByRole('heading', { name: 'Prompt Templates' })).toBeInTheDocument();
    });
  });

  it('has create button', async () => {
    renderWithAuth(<PromptsPage />);

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Create' })).toBeInTheDocument();
    });
  });

  it('loads prompt list', async () => {
    renderWithAuth(<PromptsPage />);

    await waitFor(() => {
      expect(screen.getByText('Code Review')).toBeInTheDocument();
    });
  });

  it('opens create modal when Create clicked', async () => {
    const user = userEvent.setup();

    renderWithAuth(<PromptsPage />);

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Create' })).toBeInTheDocument();
    });

    await user.click(screen.getByRole('button', { name: 'Create' }));

    await waitFor(() => {
      expect(screen.getByRole('heading', { name: 'Create Prompt Template' })).toBeInTheDocument();
    });
  });

  it('renders table with commands and versions', async () => {
    renderWithAuth(<PromptsPage />);

    await waitFor(() => {
      expect(screen.getByText('/review')).toBeInTheDocument();
      expect(screen.getByText('v1')).toBeInTheDocument();
    });
  });

  it('has enable/disable toggles', async () => {
    renderWithAuth(<PromptsPage />);

    await waitFor(() => {
      const toggles = screen.queryAllByRole('switch');
      expect(toggles.length).toBeGreaterThan(0);
    });
  });

  it('shows version badges', async () => {
    renderWithAuth(<PromptsPage />);

    await waitFor(() => {
      expect(screen.getByText('v1')).toBeInTheDocument();
    });
  });

  it('displays command slugs', async () => {
    renderWithAuth(<PromptsPage />);

    await waitFor(() => {
      expect(screen.getByText('/review')).toBeInTheDocument();
    });
  });
});
