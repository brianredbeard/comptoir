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

async function readSSE(reader: ReadableStreamDefaultReader<Uint8Array>, handlers: SSEEventHandler): Promise<void> {
  const decoder = new TextDecoder();
  let buffer = '';
  let eventType = '';
  let data: string[] = [];
  let finished = false;

  const dispatch = () => {
    if (data.length === 0) {
      eventType = '';
      return;
    }
    let parsed: unknown;
    try {
      parsed = JSON.parse(data.join('\n'));
    } catch {
      eventType = '';
      data = [];
      return;
    }
    switch (eventType) {
      case 'token': handlers.onToken(parsed as SSETokenEvent); break;
      case 'done': handlers.onDone(parsed as SSEDoneEvent); finished = true; break;
      case 'error': handlers.onError(parsed as SSEErrorEvent); finished = true; break;
      case 'warning': handlers.onWarning?.(parsed as SSEWarningEvent); break;
    }
    eventType = '';
    data = [];
  };

  const consumeLines = () => {
    const lines = buffer.split('\n');
    buffer = lines.pop() ?? '';
    for (const rawLine of lines) {
      const line = rawLine.endsWith('\r') ? rawLine.slice(0, -1) : rawLine;
      if (line === '') dispatch();
      else if (line.startsWith('event:')) eventType = line.slice(6).trimStart();
      else if (line.startsWith('data:')) data.push(line.slice(5).trimStart());
    }
  };

  while (true) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    consumeLines();
  }
  buffer += decoder.decode();
  consumeLines();
  if (buffer) {
    buffer += '\n';
    consumeLines();
  }
  dispatch();
  if (!finished) handlers.onError({ code: 'STREAM_ERROR', message: 'Stream ended before completion' });
}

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

  await readSSE(reader, handlers);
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

  await readSSE(reader, handlers);
}
