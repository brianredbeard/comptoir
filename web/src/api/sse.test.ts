import { describe, it, expect, vi } from 'vitest';
import { streamMessage, regenerateMessage } from './sse';

describe('SSE API', () => {
  it.each([
    ['send', (handlers: Parameters<typeof streamMessage>[3]) => streamMessage('conv-1', 'hello', undefined, handlers)],
    ['regenerate', (handlers: Parameters<typeof regenerateMessage>[2]) => regenerateMessage('conv-1', undefined, handlers)],
  ])('keeps %s events intact across arbitrary read boundaries', async (_name, invoke) => {
    const chunks = [
      'eve', 'nt: token\n', 'data: {"content":"hel', 'lo"}\n\n',
      'event: done\n', 'data: {"model":"gpt-4","prompt_tokens":1,"completion_tokens":1,"total_tokens":2}\n\n',
    ];
    global.fetch = vi.fn(async () => ({
      ok: true,
      body: new ReadableStream({ start(controller) {
        chunks.forEach(chunk => controller.enqueue(new TextEncoder().encode(chunk)));
        controller.close();
      } }),
    } as Response));
    const onToken = vi.fn();
    const onDone = vi.fn();
    const onError = vi.fn();
    await invoke({ onToken, onDone, onError });
    expect(onToken).toHaveBeenCalledWith({ content: 'hello' });
    expect(onDone).toHaveBeenCalledTimes(1);
    expect(onError).not.toHaveBeenCalled();
  });

  it('reports a stream that closes before completion', async () => {
    global.fetch = vi.fn(async () => ({
      ok: true,
      body: new ReadableStream({ start(controller) { controller.close(); } }),
    } as Response));
    const onError = vi.fn();
    await streamMessage('conv-1', 'hello', undefined, { onToken: vi.fn(), onDone: vi.fn(), onError });
    expect(onError).toHaveBeenCalledWith(expect.objectContaining({ code: 'STREAM_ERROR' }));
  });
  it('parses token events from SSE stream', async () => {
    const mockStream = new ReadableStream({
      start(controller) {
        controller.enqueue(new TextEncoder().encode('event: token\ndata: {"content":"Hello"}\n\n'));
        controller.enqueue(new TextEncoder().encode('event: token\ndata: {"content":" world"}\n\n'));
        controller.enqueue(new TextEncoder().encode('event: done\ndata: {"model":"gpt-4","prompt_tokens":10,"completion_tokens":20,"total_tokens":30}\n\n'));
        controller.close();
      },
    });

    global.fetch = vi.fn(() =>
      Promise.resolve({
        ok: true,
        body: mockStream,
      } as Response)
    );

    const onToken = vi.fn();
    const onDone = vi.fn();
    const onError = vi.fn();

    await streamMessage('conv-1', 'test', undefined, { onToken, onDone, onError });

    expect(onToken).toHaveBeenCalledTimes(2);
    expect(onToken).toHaveBeenNthCalledWith(1, { content: 'Hello' });
    expect(onToken).toHaveBeenNthCalledWith(2, { content: ' world' });
    expect(onDone).toHaveBeenCalledWith({
      model: 'gpt-4',
      prompt_tokens: 10,
      completion_tokens: 20,
      total_tokens: 30,
    });
    expect(onError).not.toHaveBeenCalled();
  });

  it('handles error events', async () => {
    const mockStream = new ReadableStream({
      start(controller) {
        controller.enqueue(new TextEncoder().encode('event: error\ndata: {"code":"CONTEXT_LIMIT","message":"Context exceeded"}\n\n'));
        controller.close();
      },
    });

    global.fetch = vi.fn(() =>
      Promise.resolve({
        ok: true,
        body: mockStream,
      } as Response)
    );

    const onToken = vi.fn();
    const onDone = vi.fn();
    const onError = vi.fn();

    await streamMessage('conv-1', 'test', undefined, { onToken, onDone, onError });

    expect(onError).toHaveBeenCalledWith({ code: 'CONTEXT_LIMIT', message: 'Context exceeded' });
    expect(onToken).not.toHaveBeenCalled();
  });

  it('handles fetch errors', async () => {
    global.fetch = vi.fn(() =>
      Promise.resolve({
        ok: false,
        status: 500,
        json: () => Promise.resolve({ error: { code: 'INTERNAL', message: 'Server error' } }),
      } as Response)
    );

    const onError = vi.fn();

    await streamMessage('conv-1', 'test', undefined, {
      onToken: vi.fn(),
      onDone: vi.fn(),
      onError,
    });

    expect(onError).toHaveBeenCalledWith({ code: 'INTERNAL', message: 'Server error' });
  });

  describe('regenerateMessage', () => {
    it('regenerates with model_id in request body', async () => {
      const mockStream = new ReadableStream({
        start(controller) {
          controller.enqueue(new TextEncoder().encode('event: token\ndata: {"content":"Regenerated"}\n\n'));
          controller.enqueue(new TextEncoder().encode('event: done\ndata: {"model":"gpt-4","prompt_tokens":5,"completion_tokens":10,"total_tokens":15}\n\n'));
          controller.close();
        },
      });

      global.fetch = vi.fn(() =>
        Promise.resolve({
          ok: true,
          body: mockStream,
        } as Response)
      );

      const onToken = vi.fn();
      const onDone = vi.fn();
      const onError = vi.fn();

      await regenerateMessage('conv-1', 'gpt-4', { onToken, onDone, onError });

      expect(onToken).toHaveBeenCalledWith({ content: 'Regenerated' });
      expect(onDone).toHaveBeenCalledWith({
        model: 'gpt-4',
        prompt_tokens: 5,
        completion_tokens: 10,
        total_tokens: 15,
      });
      expect(onError).not.toHaveBeenCalled();
    });

    it('regenerates without model_id (uses conversation default)', async () => {
      const mockStream = new ReadableStream({
        start(controller) {
          controller.enqueue(new TextEncoder().encode('event: token\ndata: {"content":"Default"}\n\n'));
          controller.enqueue(new TextEncoder().encode('event: done\ndata: {"model":"default","prompt_tokens":3,"completion_tokens":5,"total_tokens":8}\n\n'));
          controller.close();
        },
      });

      global.fetch = vi.fn(() =>
        Promise.resolve({
          ok: true,
          body: mockStream,
        } as Response)
      );

      const onToken = vi.fn();
      const onDone = vi.fn();

      await regenerateMessage('conv-1', undefined, { onToken, onDone, onError: vi.fn() });

      expect(onToken).toHaveBeenCalledWith({ content: 'Default' });
      expect(onDone).toHaveBeenCalledWith({
        model: 'default',
        prompt_tokens: 3,
        completion_tokens: 5,
        total_tokens: 8,
      });
    });

    it('handles regeneration errors', async () => {
      global.fetch = vi.fn(() =>
        Promise.resolve({
          ok: false,
          status: 400,
          json: () => Promise.resolve({ error: { code: 'CONTEXT_LIMIT', message: 'Context exceeded' } }),
        } as Response)
      );

      const onError = vi.fn();

      await regenerateMessage('conv-1', 'gpt-4', {
        onToken: vi.fn(),
        onDone: vi.fn(),
        onError,
      });

      expect(onError).toHaveBeenCalledWith({ code: 'CONTEXT_LIMIT', message: 'Context exceeded' });
    });
  });
});
