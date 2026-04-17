import { useCallback, useEffect, useState } from 'react';
import { api, Conversation } from '../api/client';

export function useConversations() {
  const [conversations, setConversations] = useState<Conversation[]>([]);
  const [loading, setLoading] = useState(true);

  const refresh = useCallback(async () => {
    try {
      const data = await api.listConversations();
      setConversations(data);
    } catch (err) {
      console.error('Failed to load conversations:', err);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => { refresh(); }, [refresh]);

  const create = async (title: string, modelId: string, systemPrompt?: string) => {
    const conv = await api.createConversation({ title, model_id: modelId, system_prompt: systemPrompt });
    setConversations(prev => [conv, ...prev]);
    return conv;
  };

  const remove = async (id: string) => {
    await api.deleteConversation(id);
    setConversations(prev => prev.filter(c => c.id !== id));
  };

  return { conversations, loading, refresh, create, remove };
}
