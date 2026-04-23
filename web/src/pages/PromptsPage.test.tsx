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

  it('renders prompts page heading', async () => {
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

  it('shows prompt names in the list', async () => {
    renderWithAuth(<PromptsPage />);

    await waitFor(() => {
      expect(screen.getByText('Code Review')).toBeInTheDocument();
    });
  });

  it('shows empty state when no prompt is selected', async () => {
    renderWithAuth(<PromptsPage />);

    await waitFor(() => {
      expect(screen.getByText(/Select a prompt from the list/i)).toBeInTheDocument();
    });
  });

  it('shows prompt details when a prompt is clicked', async () => {
    const user = userEvent.setup();
    renderWithAuth(<PromptsPage />);

    await waitFor(() => {
      expect(screen.getByText('Code Review')).toBeInTheDocument();
    });

    await user.click(screen.getByText('Code Review'));

    await waitFor(() => {
      // Detail panel shows version and template content
      expect(screen.getByText(/Version: v2/)).toBeInTheDocument();
      expect(screen.getByText('Review this code')).toBeInTheDocument();
    });
  });

  it('shows enabled/disabled labels in the list', async () => {
    renderWithAuth(<PromptsPage />);

    await waitFor(() => {
      expect(screen.getByText('Enabled')).toBeInTheDocument();
    });
  });

  it('has workspace filter dropdown', async () => {
    renderWithAuth(<PromptsPage />);

    await waitFor(() => {
      const dropdown = screen.getByLabelText(/workspace filter/i);
      expect(dropdown).toBeInTheDocument();
    });
  });

  it('opens inline editor when Create is clicked', async () => {
    const user = userEvent.setup();
    renderWithAuth(<PromptsPage />);

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Create' })).toBeInTheDocument();
    });

    await user.click(screen.getByRole('button', { name: 'Create' }));

    await waitFor(() => {
      // Inline editor should show in the detail panel, not a modal
      expect(screen.getByLabelText(/^Name$/i)).toBeInTheDocument();
      expect(screen.getByLabelText(/content/i)).toBeInTheDocument();
      expect(screen.getByRole('button', { name: /Save Draft/i })).toBeInTheDocument();
    });
  });

  it('shows Edit button in detail panel for existing prompt', async () => {
    const user = userEvent.setup();
    renderWithAuth(<PromptsPage />);

    await waitFor(() => {
      expect(screen.getByText('Code Review')).toBeInTheDocument();
    });

    await user.click(screen.getByText('Code Review'));

    await waitFor(() => {
      expect(screen.getByRole('button', { name: /Edit/i })).toBeInTheDocument();
    });
  });

  it('shows Delete action in detail panel', async () => {
    const user = userEvent.setup();
    renderWithAuth(<PromptsPage />);

    await waitFor(() => {
      expect(screen.getByText('Code Review')).toBeInTheDocument();
    });

    await user.click(screen.getByText('Code Review'));

    await waitFor(() => {
      expect(screen.getByRole('button', { name: /Delete/i })).toBeInTheDocument();
    });
  });

  it('shows Enable button for enabled prompt with publish language', async () => {
    const user = userEvent.setup();
    renderWithAuth(<PromptsPage />);

    await waitFor(() => {
      expect(screen.getByText('Code Review')).toBeInTheDocument();
    });

    await user.click(screen.getByText('Code Review'));

    await waitFor(() => {
      // The mock prompt is already enabled, so should show Disable option
      expect(screen.getByText(/Disable/i)).toBeInTheDocument();
    });
  });

  it('shows version history with older versions', async () => {
    const user = userEvent.setup();
    renderWithAuth(<PromptsPage />);

    await waitFor(() => {
      expect(screen.getByText('Code Review')).toBeInTheDocument();
    });

    await user.click(screen.getByText('Code Review'));

    await waitFor(() => {
      // Should show link to expand version history
      expect(screen.getByText(/1 older version/i)).toBeInTheDocument();
    });

    // Click to expand
    await user.click(screen.getByText(/1 older version/i));

    await waitFor(() => {
      expect(screen.getByText('v1')).toBeInTheDocument();
    });
  });
});
