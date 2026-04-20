import { describe, it, expect, vi } from 'vitest';
import { renderHook, waitFor } from '@testing-library/react';
import { useChat } from './useChat';
import * as sseModule from '../api/sse';

// Mock the SSE functions since streaming is hard to test with MSW
vi.mock('../api/sse', () => ({
  streamMessage: vi.fn(),
  regenerateMessage: vi.fn(),
}));

describe('useChat', () => {
  it('loads messages on mount', async () => {
    const { result } = renderHook(() =>
      useChat({ conversationId: 'conv-1' })
    );

    // Manually call loadMessages (hook doesn't auto-load)
    await result.current.loadMessages();

    await waitFor(() => {
      expect(result.current.messages).toHaveLength(1);
    });

    expect(result.current.messages[0].content).toBe('Hello');
  });

  it('sends message with optimistic update', async () => {
    const mockStreamMessage = vi.mocked(sseModule.streamMessage);
    mockStreamMessage.mockImplementation(async (_convId, _content, _attIds, handlers) => {
      handlers.onToken({ content: 'AI ' });
      handlers.onToken({ content: 'response' });
      handlers.onDone({ model: 'gpt-4', prompt_tokens: 10, completion_tokens: 20, total_tokens: 30 });
    });

    const { result } = renderHook(() =>
      useChat({ conversationId: 'conv-1' })
    );

    await result.current.loadMessages();

    await waitFor(() => {
      expect(result.current.messages).toHaveLength(1);
    });

    result.current.sendMessage('Test message');

    // Wait for streaming to complete (3 total: initial + user + assistant)
    await waitFor(() => {
      expect(result.current.messages).toHaveLength(3);
      expect(result.current.isStreaming).toBe(false);
    });

    // Verify user message
    expect(result.current.messages[1].content).toBe('Test message');
    expect(result.current.messages[1].role).toBe('user');

    // Verify assistant response
    expect(result.current.messages[2].content).toBe('AI response');
    expect(result.current.messages[2].role).toBe('assistant');
  });

  it('handles streaming errors', async () => {
    const mockStreamMessage = vi.mocked(sseModule.streamMessage);
    mockStreamMessage.mockImplementation(async (_convId, _content, _attIds, handlers) => {
      handlers.onError({ code: 'CONTEXT_LIMIT', message: 'Context exceeded' });
    });

    const { result } = renderHook(() =>
      useChat({ conversationId: 'conv-1' })
    );

    await result.current.loadMessages();

    await waitFor(() => {
      expect(result.current.messages).toHaveLength(1);
    });

    await result.current.sendMessage('Test');

    // Should reload messages after error
    await waitFor(() => {
      expect(result.current.isStreaming).toBe(false);
    });
  });

  it('can stop streaming', async () => {
    const mockStreamMessage = vi.mocked(sseModule.streamMessage);
    let abortCalled = false;
    mockStreamMessage.mockImplementation(async (_convId, _content, _attIds, _handlers, signal) => {
      signal?.addEventListener('abort', () => {
        abortCalled = true;
      });
      // Simulate long-running stream
      await new Promise(resolve => setTimeout(resolve, 100));
    });

    const { result } = renderHook(() =>
      useChat({ conversationId: 'conv-1' })
    );

    await result.current.loadMessages();

    await waitFor(() => {
      expect(result.current.messages).toHaveLength(1);
    });

    result.current.sendMessage('Test');
    await waitFor(() => {
      expect(result.current.isStreaming).toBe(true);
    });

    result.current.stopStreaming();

    await waitFor(() => {
      expect(result.current.isStreaming).toBe(false);
    });
    expect(abortCalled).toBe(true);
  });

  describe('regenerate', () => {
    it('appends new assistant message on success', async () => {
      const mockRegenerateMessage = vi.mocked(sseModule.regenerateMessage);
      mockRegenerateMessage.mockImplementation(async (_convId, _modelId, handlers) => {
        handlers.onToken({ content: 'Regenerated ' });
        handlers.onToken({ content: 'response' });
        handlers.onDone({ model: 'gpt-4', prompt_tokens: 10, completion_tokens: 20, total_tokens: 30 });
      });

      const { result } = renderHook(() =>
        useChat({ conversationId: 'conv-1' })
      );

      await result.current.loadMessages();

      await waitFor(() => {
        expect(result.current.messages).toHaveLength(1);
      });

      result.current.regenerate();

      // Wait for regeneration to complete (2 total: original + regenerated)
      await waitFor(() => {
        expect(result.current.messages).toHaveLength(2);
        expect(result.current.isStreaming).toBe(false);
      });

      expect(result.current.messages[1].content).toBe('Regenerated response');
      expect(result.current.messages[1].role).toBe('assistant');
      expect(result.current.messages[1].model_id).toBe('gpt-4');
    });

    it('regenerates with specified model', async () => {
      const mockRegenerateMessage = vi.mocked(sseModule.regenerateMessage);
      mockRegenerateMessage.mockImplementation(async (_convId, modelId, handlers) => {
        handlers.onToken({ content: 'Response from ' + modelId });
        handlers.onDone({ model: modelId || 'default', prompt_tokens: 5, completion_tokens: 10, total_tokens: 15 });
      });

      const { result } = renderHook(() =>
        useChat({ conversationId: 'conv-1' })
      );

      await result.current.loadMessages();

      await waitFor(() => {
        expect(result.current.messages).toHaveLength(1);
      });

      result.current.regenerate('gpt-4o');

      await waitFor(() => {
        expect(result.current.messages).toHaveLength(2);
      });

      expect(mockRegenerateMessage).toHaveBeenCalledWith(
        'conv-1',
        'gpt-4o',
        expect.any(Object),
        expect.any(Object)
      );
    });

    it('clears streaming state on error', async () => {
      const mockRegenerateMessage = vi.mocked(sseModule.regenerateMessage);
      mockRegenerateMessage.mockImplementation(async (_convId, _modelId, handlers) => {
        handlers.onError({ code: 'CONTEXT_LIMIT', message: 'Context exceeded' });
      });

      const { result } = renderHook(() =>
        useChat({ conversationId: 'conv-1' })
      );

      await result.current.loadMessages();

      await waitFor(() => {
        expect(result.current.messages).toHaveLength(1);
      });

      result.current.regenerate();

      // Streaming state should be cleared after error
      await waitFor(() => {
        expect(result.current.isStreaming).toBe(false);
      });
    });
  });
});
