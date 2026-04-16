import { useEffect, useRef, useState } from 'react';
import { PageSection, Spinner, Bullseye, Flex, FlexItem } from '@patternfly/react-core';
import { useConversations } from '../hooks/useConversations';
import { useChat } from '../hooks/useChat';
import { ConversationList } from '../components/ConversationList';
import { MessageList } from '../components/MessageList';
import { StreamingMessage } from '../components/StreamingMessage';
import { ChatInput } from '../components/ChatInput';
import { ModelPicker } from '../components/ModelPicker';
import { Layout } from '../components/Layout';

function ChatPanel({ conversationId, onMessagesChange }: { conversationId: string; onMessagesChange: () => void }) {
  const { messages, streamingContent, isStreaming, loadMessages, sendMessage } = useChat({
    conversationId,
    onMessagesChange,
  });
  const messagesEndRef = useRef<HTMLDivElement>(null);

  useEffect(() => { loadMessages(); }, [loadMessages]);

  useEffect(() => {
    messagesEndRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [messages, streamingContent]);

  return (
    <div style={{ display: 'flex', flexDirection: 'column', height: '100%' }}>
      <PageSection isFilled style={{ overflowY: 'auto', flex: 1 }}>
        <MessageList messages={messages} />
        <StreamingMessage content={streamingContent} isStreaming={isStreaming} />
        <div ref={messagesEndRef} />
      </PageSection>
      <ChatInput onSend={sendMessage} disabled={isStreaming} />
    </div>
  );
}

export function ChatPage() {
  const { conversations, loading: convsLoading, create, refresh } = useConversations();
  const [activeConvId, setActiveConvId] = useState<string | null>(null);
  const [selectedModel, setSelectedModel] = useState('default');

  const handleCreate = async () => {
    const title = 'New Chat';
    const conv = await create(title, selectedModel);
    setActiveConvId(conv.id);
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
      {activeConvId ? (
        <>
          <Flex style={{ padding: '0.5rem 1rem', borderBottom: '1px solid #d2d2d2' }}>
            <FlexItem>
              <ModelPicker value={selectedModel} onChange={setSelectedModel} />
            </FlexItem>
          </Flex>
          <ChatPanel conversationId={activeConvId} onMessagesChange={refresh} />
        </>
      ) : (
        <Bullseye>
          <div style={{ textAlign: 'center', color: '#6a6e73' }}>
            <h2>Select a conversation or start a new chat</h2>
            <p style={{ marginTop: '1rem' }}>
              <ModelPicker value={selectedModel} onChange={setSelectedModel} />
            </p>
          </div>
        </Bullseye>
      )}
    </Layout>
  );
}
