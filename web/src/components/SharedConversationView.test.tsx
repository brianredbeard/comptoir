import { describe, it, expect, vi, beforeEach } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { renderWithAuth } from '../test/helpers';
import { SharedConversationView } from './SharedConversationView';

describe('SharedConversationView', () => {
  beforeEach(() => {
    global.fetch = vi.fn();
    Object.defineProperty(window, 'location', {
      value: { pathname: '/shared/test-token-123' },
      writable: true,
    });
  });

  it('renders shared conversation when fetched successfully', async () => {
    (global.fetch as any).mockResolvedValueOnce({
      ok: true,
      json: async () => ({
        conversation: { id: 'conv-1', title: 'Test Conversation' },
        messages: [
          { id: 'msg-1', role: 'user', content: 'Hello', conversation_id: 'conv-1', created_at: '2024-01-01' },
          { id: 'msg-2', role: 'assistant', content: 'Hi there', conversation_id: 'conv-1', created_at: '2024-01-01' },
        ],
      }),
    });

    renderWithAuth(<SharedConversationView />);

    await waitFor(() => {
      expect(screen.getByText('Test Conversation')).toBeInTheDocument();
    });

    expect(screen.getByText('Hello')).toBeInTheDocument();
    expect(screen.getByText('Hi there')).toBeInTheDocument();
  });

  it('shows error when share link not found', async () => {
    (global.fetch as any).mockResolvedValueOnce({
      ok: false,
      status: 404,
    });

    renderWithAuth(<SharedConversationView />);

    await waitFor(() => {
      expect(screen.getByText(/not found or expired/i)).toBeInTheDocument();
    });
  });
});
