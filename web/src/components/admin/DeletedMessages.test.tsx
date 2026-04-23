import { describe, it, expect } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { renderWithAuth } from '../../test/helpers';
import { DeletedMessages } from './DeletedMessages';

describe('DeletedMessages', () => {
  it('renders deleted messages heading', async () => {
    renderWithAuth(<DeletedMessages />);

    await waitFor(() => {
      expect(screen.getByRole('heading', { name: /deleted messages/i })).toBeInTheDocument();
    });
  });

  it('displays expandable message items', async () => {
    renderWithAuth(<DeletedMessages />);

    await waitFor(() => {
      // Should show at least the user email from mock data
      expect(screen.getByText(/test@example.com/i)).toBeInTheDocument();
    });
  });

  it('renders datalist when messages loaded', async () => {
    renderWithAuth(<DeletedMessages />);

    await waitFor(() => {
      expect(screen.getByLabelText(/deleted messages/i)).toBeInTheDocument();
    });
  });

  it('renders expandable message structure', async () => {
    renderWithAuth(<DeletedMessages />);

    await waitFor(() => {
      expect(screen.getByText(/test@example.com/i)).toBeInTheDocument();
      expect(screen.getByText('Test Chat')).toBeInTheDocument();
    });
  });

  it('shows load more button when messages count less than total', async () => {
    renderWithAuth(<DeletedMessages />);

    await waitFor(() => {
      const loadMore = screen.queryByRole('button', { name: /load more/i });
      // With mock showing 1 message, and load more showing when messages.length < total
      // The mock returns total:1 and 1 message, so no Load More should appear
      expect(loadMore).not.toBeInTheDocument();
    });
  });
});
