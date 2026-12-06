import { describe, it, expect, vi, beforeEach } from 'vitest';
import { act, renderHook, waitFor } from '@testing-library/react';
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
    vi.mocked(alertContext.useAlerts).mockReturnValue({ addAlert: mockAddAlert, removeAlert: vi.fn() });
    vi.mocked(client.api.listMessages).mockResolvedValue([]);
    vi.mocked(client.api.renameConversation).mockResolvedValue({ title: 'test' });
  });

  it('displays warning alert when SSE warning event received', async () => {
    vi.mocked(sse.streamMessage).mockImplementation(async (_convId, _content, _attachments, handlers, _signal?) => {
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
    vi.mocked(sse.regenerateMessage).mockImplementation(async (_convId, _modelId, handlers, _signal?) => {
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

  it('ignores a previous conversation stream after switching conversations', async () => {
    let oldHandlers: sse.SSEEventHandler | undefined;
    let release: (() => void) | undefined;
    vi.mocked(sse.streamMessage).mockImplementation(async (_id, _content, _attachments, handlers) => {
      oldHandlers = handlers;
      await new Promise<void>(resolve => { release = resolve; });
    });
    vi.mocked(client.api.listMessages).mockImplementation(async id => [{
      id: id + '-message', conversation_id: id, role: 'user', content: 'history ' + id,
      created_at: '2026-01-01T00:00:00Z',
    }]);
    const { result, rerender } = renderHook(({ id }) => useChat({ conversationId: id }), {
      initialProps: { id: 'A' },
    });
    await act(async () => { await result.current.loadMessages(); });
    let sending: Promise<void> | undefined;
    act(() => { sending = result.current.sendMessage('hello A'); });
    rerender({ id: 'B' });
    await act(async () => { await result.current.loadMessages(); });
    await act(async () => {
      oldHandlers?.onToken({ content: 'reply to A' });
      oldHandlers?.onDone({ model: 'test', prompt_tokens: 1, completion_tokens: 1, total_tokens: 2 });
      release?.();
      await sending;
    });
    expect(result.current.messages.map(message => message.conversation_id)).toEqual(['B']);
    expect(result.current.isStreaming).toBe(false);
  });

  it('ignores stale message history after switching conversations', async () => {
    let releaseA: ((messages: client.Message[]) => void) | undefined;
    vi.mocked(client.api.listMessages).mockImplementation(id => id === 'A'
      ? new Promise(resolve => { releaseA = resolve; })
      : Promise.resolve([{ id: 'B-message', conversation_id: 'B', role: 'user', content: 'B history', created_at: '2026-01-01T00:00:00Z' }]));
    const { result, rerender } = renderHook(({ id }) => useChat({ conversationId: id }), {
      initialProps: { id: 'A' },
    });
    let loadingA: Promise<void> | undefined;
    act(() => { loadingA = result.current.loadMessages(); });
    rerender({ id: 'B' });
    await act(async () => { await result.current.loadMessages(); });
    await act(async () => {
      releaseA?.([{ id: 'A-message', conversation_id: 'A', role: 'user', content: 'A history', created_at: '2026-01-01T00:00:00Z' }]);
      await loadingA;
    });
    expect(result.current.messages.map(message => message.conversation_id)).toEqual(['B']);
  });
});
