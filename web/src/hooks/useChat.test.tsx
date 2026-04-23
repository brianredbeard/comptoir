import { describe, it, expect, vi, beforeEach } from 'vitest';
import { renderHook, waitFor } from '@testing-library/react';
import { useChat } from './useChat';
import * as sse from '../api/sse';
import * as client from '../api/client';
import * as alertContext from '../contexts/AlertProvider';

vi.mock('../api/sse');
vi.mock('../api/client');
vi.mock('../contexts/AlertProvider');

describe('useChat', () => {
  const mockAddAlert = vi.fn();

  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(alertContext.useAlerts).mockReturnValue({ addAlert: mockAddAlert });
    vi.mocked(client.api.listMessages).mockResolvedValue([]);
    vi.mocked(client.api.renameConversation).mockResolvedValue({ title: 'test' });
  });

  it('displays warning alert when SSE warning event received', async () => {
    // Mock streamMessage to emit warning event
    vi.mocked(sse.streamMessage).mockImplementation(async (_convId, _content, _attachments, _focusedDocIds, handlers) => {
      handlers.onWarning?.({ message: 'Monthly budget 80% used ($4.00 of $5.00)' });
      handlers.onDone({
        model: 'gpt-4',
        prompt_tokens: 10,
        completion_tokens: 20,
        total_tokens: 30,
      });
    });

    const { result } = renderHook(() => useChat({ conversationId: 'conv-1' }));

    await result.current.sendMessage('test message');

    await waitFor(() => {
      expect(mockAddAlert).toHaveBeenCalledWith('warning', 'Monthly budget 80% used ($4.00 of $5.00)');
    });
  });

  it('displays warning alert during regenerate', async () => {
    vi.mocked(sse.regenerateMessage).mockImplementation(async (_convId, _modelId, handlers) => {
      handlers.onWarning?.({ message: 'Budget warning during regen' });
      handlers.onDone({
        model: 'gpt-4',
        prompt_tokens: 5,
        completion_tokens: 10,
        total_tokens: 15,
      });
    });

    const { result } = renderHook(() => useChat({ conversationId: 'conv-1' }));

    await result.current.regenerate('gpt-4');

    await waitFor(() => {
      expect(mockAddAlert).toHaveBeenCalledWith('warning', 'Budget warning during regen');
    });
  });
});
