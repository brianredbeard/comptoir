import { useCallback, useEffect, useRef, useState } from 'react';
import { PageSection, Spinner, Bullseye } from '@patternfly/react-core';
import { api, Message } from '../api/client';
import { useConversations } from '../hooks/useConversations';
import { ConversationList } from '../components/ConversationList';
import { MessageList } from '../components/MessageList';
import { ChatInput } from '../components/ChatInput';
import { Layout } from '../components/Layout';

export function ChatPage() {
  const { conversations, loading: convsLoading, create, refresh } = useConversations();
  const [activeConvId, setActiveConvId] = useState<string | null>(null);
  const [messages, setMessages] = useState<Message[]>([]);
  const [sending, setSending] = useState(false);
  const messagesEndRef = useRef<HTMLDivElement>(null);

  const loadMessages = useCallback(async (convId: string) => {
    const msgs = await api.listMessages(convId);
    setMessages(msgs);
  }, []);

  useEffect(() => {
    if (activeConvId) {
      loadMessages(activeConvId);
    }
  }, [activeConvId, loadMessages]);

  useEffect(() => {
    messagesEndRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [messages]);

  const handleCreate = async () => {
    const conv = await create('New Chat', 'default');
    setActiveConvId(conv.id);
    setMessages([]);
  };

  const handleSend = async (content: string) => {
    if (!activeConvId) return;
    setSending(true);
    try {
      const msg = await api.sendMessage(activeConvId, content);
      setMessages(prev => [...prev, msg]);
      await refresh();
    } catch (err) {
      console.error('Send failed:', err);
    } finally {
      setSending(false);
    }
  };

  const sidebar = (
    <ConversationList
      conversations={conversations}
      activeId={activeConvId ?? undefined}
      onSelect={setActiveConvId}
      onCreate={handleCreate}
    />
  );

  if (convsLoading) {
    return (
      <Layout>
        <Bullseye><Spinner size="xl" /></Bullseye>
      </Layout>
    );
  }

  return (
    <Layout sidebar={sidebar}>
      <div style={{ display: 'flex', flexDirection: 'column', height: '100%' }}>
        <PageSection isFilled style={{ overflowY: 'auto', flex: 1 }}>
          {activeConvId ? (
            <>
              <MessageList messages={messages} />
              <div ref={messagesEndRef} />
            </>
          ) : (
            <Bullseye>
              <div style={{ textAlign: 'center', color: '#6a6e73' }}>
                <h2>Select a conversation or start a new chat</h2>
              </div>
            </Bullseye>
          )}
        </PageSection>
        {activeConvId && (
          <ChatInput onSend={handleSend} disabled={sending} />
        )}
      </div>
    </Layout>
  );
}
