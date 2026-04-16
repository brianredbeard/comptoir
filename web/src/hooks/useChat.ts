import { useCallback, useRef, useState } from 'react';
import { api, Message } from '../api/client';
import { streamMessage } from '../api/sse';

interface UseChatOptions {
  conversationId: string;
  onMessagesChange?: () => void;
}

export function useChat({ conversationId, onMessagesChange }: UseChatOptions) {
  const [messages, setMessages] = useState<Message[]>([]);
  const [streamingContent, setStreamingContent] = useState('');
  const [isStreaming, setIsStreaming] = useState(false);
  const abortRef = useRef<AbortController | null>(null);

  const loadMessages = useCallback(async () => {
    const msgs = await api.listMessages(conversationId);
    setMessages(msgs);
  }, [conversationId]);

  const sendMessage = useCallback(async (content: string) => {
    // Add user message optimistically
    const userMsg: Message = {
      id: crypto.randomUUID(),
      conversation_id: conversationId,
      role: 'user',
      content,
      created_at: new Date().toISOString(),
    };
    setMessages(prev => [...prev, userMsg]);
    setIsStreaming(true);
    setStreamingContent('');

    const abort = new AbortController();
    abortRef.current = abort;

    let fullContent = '';

    try {
      await streamMessage(conversationId, content, {
        onToken: (event) => {
          fullContent += event.content;
          setStreamingContent(fullContent);
        },
        onDone: (event) => {
          const assistantMsg: Message = {
            id: crypto.randomUUID(),
            conversation_id: conversationId,
            role: 'assistant',
            content: fullContent,
            model_id: event.model,
            created_at: new Date().toISOString(),
          };
          setMessages(prev => [...prev, assistantMsg]);
          setStreamingContent('');
          setIsStreaming(false);
          onMessagesChange?.();
        },
        onError: (event) => {
          console.error('Stream error:', event);
          setStreamingContent('');
          setIsStreaming(false);
          // Reload messages to get accurate state from server
          loadMessages();
        },
      }, abort.signal);
    } catch (err) {
      if ((err as Error).name !== 'AbortError') {
        console.error('Stream failed:', err);
      }
      setStreamingContent('');
      setIsStreaming(false);
    }
  }, [conversationId, loadMessages, onMessagesChange]);

  const stopStreaming = useCallback(() => {
    abortRef.current?.abort();
    setIsStreaming(false);
    setStreamingContent('');
  }, []);

  return {
    messages,
    streamingContent,
    isStreaming,
    loadMessages,
    sendMessage,
    stopStreaming,
  };
}
