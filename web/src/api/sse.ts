export interface SSETokenEvent {
  content: string;
}

export interface SSEDoneEvent {
  model: string;
  prompt_tokens: number;
  completion_tokens: number;
  total_tokens: number;
}

export interface SSEErrorEvent {
  code: string;
  message: string;
}

export interface SSEWarningEvent {
  message: string;
}

export type SSEEventHandler = {
  onToken: (event: SSETokenEvent) => void;
  onDone: (event: SSEDoneEvent) => void;
  onError: (event: SSEErrorEvent) => void;
  onWarning?: (event: SSEWarningEvent) => void;
};

/**
 * Regenerate the last AI message via POST and read the SSE stream.
 * Optionally switch to a different model.
 */
export async function regenerateMessage(
  conversationId: string,
  modelId: string | undefined,
  handlers: SSEEventHandler,
  signal?: AbortSignal,
): Promise<void> {
  const body: { model_id?: string } = {};
  if (modelId) {
    body.model_id = modelId;
  }

  const resp = await fetch(`/api/v1/conversations/${conversationId}/messages/regenerate`, {
    method: 'POST',
    credentials: 'include',
    headers: {
      'Content-Type': 'application/json',
      'Accept': 'text/event-stream',
    },
    body: JSON.stringify(body),
    signal,
  });

  if (!resp.ok) {
    const err = await resp.json().catch(() => ({ error: { code: 'UNKNOWN', message: resp.statusText } }));
    handlers.onError(err.error);
    return;
  }

  const reader = resp.body?.getReader();
  if (!reader) {
    handlers.onError({ code: 'STREAM_ERROR', message: 'No response body' });
    return;
  }

  const decoder = new TextDecoder();
  let buffer = '';

  while (true) {
    const { done, value } = await reader.read();
    if (done) break;

    buffer += decoder.decode(value, { stream: true });
    const lines = buffer.split('\n');
    buffer = lines.pop() || '';

    let eventType = '';
    for (const line of lines) {
      if (line.startsWith('event: ')) {
        eventType = line.slice(7).trim();
      } else if (line.startsWith('data: ')) {
        const data = line.slice(6);
        try {
          const parsed = JSON.parse(data);
          switch (eventType) {
            case 'token':
              handlers.onToken(parsed);
              break;
            case 'done':
              handlers.onDone(parsed);
              break;
            case 'error':
              handlers.onError(parsed);
              break;
            case 'warning':
              handlers.onWarning?.(parsed);
              break;
          }
        } catch {
          // Skip unparseable data
        }
        eventType = '';
      }
    }
  }
}

/**
 * Send a message via POST and read the SSE stream.
 * Uses fetch + ReadableStream because EventSource only supports GET.
 */
export async function streamMessage(
  conversationId: string,
  content: string,
  attachmentIds: string[] | undefined,
  handlers: SSEEventHandler,
  signal?: AbortSignal,
): Promise<void> {
  const body: { content: string; attachment_ids?: string[] } = { content };
  if (attachmentIds && attachmentIds.length > 0) {
    body.attachment_ids = attachmentIds;
  }

  const resp = await fetch(`/api/v1/conversations/${conversationId}/messages`, {
    method: 'POST',
    credentials: 'include',
    headers: {
      'Content-Type': 'application/json',
      'Accept': 'text/event-stream',
    },
    body: JSON.stringify(body),
    signal,
  });

  if (!resp.ok) {
    const err = await resp.json().catch(() => ({ error: { code: 'UNKNOWN', message: resp.statusText } }));
    handlers.onError(err.error);
    return;
  }

  const reader = resp.body?.getReader();
  if (!reader) {
    handlers.onError({ code: 'STREAM_ERROR', message: 'No response body' });
    return;
  }

  const decoder = new TextDecoder();
  let buffer = '';

  while (true) {
    const { done, value } = await reader.read();
    if (done) break;

    buffer += decoder.decode(value, { stream: true });
    const lines = buffer.split('\n');
    buffer = lines.pop() || '';

    let eventType = '';
    for (const line of lines) {
      if (line.startsWith('event: ')) {
        eventType = line.slice(7).trim();
      } else if (line.startsWith('data: ')) {
        const data = line.slice(6);
        try {
          const parsed = JSON.parse(data);
          switch (eventType) {
            case 'token':
              handlers.onToken(parsed);
              break;
            case 'done':
              handlers.onDone(parsed);
              break;
            case 'error':
              handlers.onError(parsed);
              break;
            case 'warning':
              handlers.onWarning?.(parsed);
              break;
          }
        } catch {
          // Skip unparseable data
        }
        eventType = '';
      }
    }
  }
}
