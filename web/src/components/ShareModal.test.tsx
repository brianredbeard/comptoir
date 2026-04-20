import { describe, it, expect, vi } from 'vitest';
import { screen, fireEvent, waitFor } from '@testing-library/react';
import { renderWithAuth } from '../test/helpers';
import { ShareModal } from './ShareModal';
import { api } from '../api/client';

vi.mock('../api/client', () => ({
  api: {
    shareConversation: vi.fn(),
    listShares: vi.fn(),
    revokeShare: vi.fn(),
  },
}));

describe('ShareModal', () => {
  it('renders with visibility options', () => {
    renderWithAuth(
      <ShareModal
        conversationId="conv-123"
        isOpen={true}
        onClose={() => {}}
      />
    );

    expect(screen.getByText(/share conversation/i)).toBeInTheDocument();
    expect(screen.getByLabelText(/public/i)).toBeInTheDocument();
    expect(screen.getByLabelText(/login required/i)).toBeInTheDocument();
  });

  it('creates share link when button clicked', async () => {
    (api.shareConversation as any).mockResolvedValue({
      link: { token: 'test-token-123', visibility: 'public' },
    });

    renderWithAuth(
      <ShareModal
        conversationId="conv-123"
        isOpen={true}
        onClose={() => {}}
      />
    );

    const createButton = screen.getByText(/create link/i);
    fireEvent.click(createButton);

    await waitFor(() => {
      expect(api.shareConversation).toHaveBeenCalled();
    });

    // Link should be displayed
    await waitFor(() => {
      expect(screen.getByLabelText(/share link/i)).toBeInTheDocument();
    });
  });
});
