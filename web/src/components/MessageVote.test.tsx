import { describe, it, expect, vi } from 'vitest';
import { screen, fireEvent } from '@testing-library/react';
import { renderWithAuth } from '../test/helpers';
import { MessageVote } from './MessageVote';
import { api } from '../api/client';

vi.mock('../api/client', () => ({
  api: {
    voteMessage: vi.fn(),
    removeVote: vi.fn(),
    flagMessage: vi.fn(),
  },
}));

describe('MessageVote', () => {
  const defaultProps = {
    conversationId: 'conv-1',
    messageId: 'msg-1',
    currentVote: null,
    onVoteChange: vi.fn(),
  };

  it('renders vote buttons', () => {
    renderWithAuth(<MessageVote {...defaultProps} />);

    expect(screen.getByLabelText(/thumbs up/i)).toBeInTheDocument();
    expect(screen.getByLabelText(/thumbs down/i)).toBeInTheDocument();
    expect(screen.getByLabelText(/flag/i)).toBeInTheDocument();
  });

  it('casts upvote when thumbs up clicked', async () => {
    (api.voteMessage as any).mockResolvedValue({});

    renderWithAuth(<MessageVote {...defaultProps} />);

    const upButton = screen.getByLabelText(/thumbs up/i);
    fireEvent.click(upButton);

    expect(api.voteMessage).toHaveBeenCalledWith('conv-1', 'msg-1', 'up');
  });

  it('shows category menu when thumbs down clicked', async () => {
    renderWithAuth(<MessageVote {...defaultProps} />);

    const downButton = screen.getByLabelText(/thumbs down/i);
    fireEvent.click(downButton);

    expect(screen.getByText(/inaccurate/i)).toBeInTheDocument();
    expect(screen.getByText(/harmful/i)).toBeInTheDocument();
  });
});
