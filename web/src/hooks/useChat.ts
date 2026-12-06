import { useCallback, useEffect, useRef, useState } from 'react';
import { api, Message } from '../api/client';
import { streamMessage, regenerateMessage } from '../api/sse';
import { useAlerts } from '../contexts/AlertProvider';

interface UseChatOptions {
  conversationId: string;
  onMessagesChange?: () => void;
}

export function useChat({ conversationId, onMessagesChange }: UseChatOptions) {
  const { addAlert } = useAlerts();
  const [messages, setMessages] = useState<Message[]>([]);
  const [streamingContent, setStreamingContent] = useState('');
  const [isStreaming, setIsStreaming] = useState(false);
  const abortRef = useRef<AbortController | null>(null);
  const conversationRef = useRef(conversationId);
  const loadVersionRef = useRef(0);
  conversationRef.current = conversationId;

  useEffect(() => {
    setMessages([]);
    setStreamingContent('');
    setIsStreaming(false);
    return () => {
      abortRef.current?.abort();
      loadVersionRef.current++;
    };
  }, [conversationId]);

  const loadMessages = useCallback(async () => {
    const version = ++loadVersionRef.current;
    const msgs = await api.listMessages(conversationId);
    if (conversationRef.current === conversationId && loadVersionRef.current === version) {
      setMessages(msgs);
    }
  }, [conversationId]);

  const sendMessage = useCallback(async (content: string, attachmentIds?: string[]) => {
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
    const active = () => conversationRef.current === conversationId && !abort.signal.aborted;

    let fullContent = '';
    const userContent = content; // capture for auto-titling

    try {
      await streamMessage(conversationId, content, attachmentIds, {
        onToken: (event) => {
          if (!active()) return;
          fullContent += event.content;
          setStreamingContent(fullContent);
        },
        onDone: (event) => {
          if (!active()) return;
          const assistantMsg: Message = {
            id: crypto.randomUUID(),
            conversation_id: conversationId,
            role: 'assistant',
            content: fullContent,
            model_id: event.model,
            created_at: new Date().toISOString(),
          };
          setMessages(prev => {
            const updated = [...prev, assistantMsg];
            // Auto-title: rename from first user message if this is the first exchange
            if (updated.filter(m => m.role === 'user').length === 1) {
              const title = userContent.substring(0, 60) + (userContent.length > 60 ? '...' : '');
              api.renameConversation(conversationId, title).catch(() => {});
            }
            return updated;
          });
          setStreamingContent('');
          setIsStreaming(false);
          onMessagesChange?.();
        },
        onWarning: (event) => {
          if (!active()) return;
          addAlert('warning', event.message);
        },
        onError: (event) => {
          if (!active()) return;
          const message = event.code === 'MODEL_PRICING_UNCONFIGURED'
            ? 'This model is not yet available. Contact your administrator to configure pricing.'
            : (event.message || 'Stream error');
          addAlert('danger', message);
          setStreamingContent('');
          setIsStreaming(false);
          // Reload messages to get accurate state from server
          loadMessages();
        },
      }, abort.signal);
    } catch (err) {
      if (!active()) return;
      if ((err as Error).name !== 'AbortError') {
        console.error('Stream failed:', err);
      }
      setStreamingContent('');
      setIsStreaming(false);
    }
  }, [conversationId, loadMessages, onMessagesChange]);

  const regenerate = useCallback(async (modelId?: string) => {
    setIsStreaming(true);
    setStreamingContent('');

    const abort = new AbortController();
    abortRef.current = abort;
    const active = () => conversationRef.current === conversationId && !abort.signal.aborted;

    let fullContent = '';

    try {
      await regenerateMessage(conversationId, modelId, {
        onToken: (event) => {
          if (!active()) return;
          fullContent += event.content;
          setStreamingContent(fullContent);
        },
        onWarning: (event) => {
          if (!active()) return;
          addAlert('warning', event.message);
        },
        onDone: (event) => {
          if (!active()) return;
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
          if (!active()) return;
          const message = event.code === 'MODEL_PRICING_UNCONFIGURED'
            ? 'This model is not yet available. Contact your administrator to configure pricing.'
            : (event.message || 'Regenerate error');
          addAlert('danger', message);
          setStreamingContent('');
          setIsStreaming(false);
          loadMessages();
        },
      }, abort.signal);
    } catch (err) {
      if (!active()) return;
      if ((err as Error).name !== 'AbortError') {
        console.error('Regenerate failed:', err);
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
    regenerate,
    stopStreaming,
  };
}
