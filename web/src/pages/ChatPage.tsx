import { useEffect, useRef, useState } from 'react';
import { PageSection, Spinner, Bullseye, Flex, FlexItem, MenuToggle, Select, SelectList, SelectOption } from '@patternfly/react-core';
import { promptsApi, PromptTemplate } from '../api/prompts';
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
  const { conversations, loading: convsLoading, create, remove, refresh } = useConversations();
  const [activeConvId, setActiveConvId] = useState<string | null>(null);
  const [selectedModel, setSelectedModel] = useState('default');
  const [prompts, setPrompts] = useState<PromptTemplate[]>([]);
  const [selectedPrompt, setSelectedPrompt] = useState<string>('');
  const [promptPickerOpen, setPromptPickerOpen] = useState(false);

  useEffect(() => { promptsApi.list().then(setPrompts).catch(console.error); }, []);

  const handleCreate = async () => {
    const systemPrompt = prompts.find(p => p.id === selectedPrompt)?.content;
    const conv = await create('New Chat', selectedModel, systemPrompt);
    setActiveConvId(conv.id);
  };

  const handleDelete = async (id: string) => {
    await remove(id);
    if (activeConvId === id) {
      setActiveConvId(null);
    }
  };

  const sidebar = (
    <ConversationList
      conversations={conversations}
      activeId={activeConvId ?? undefined}
      onSelect={setActiveConvId}
      onCreate={handleCreate}
      onDelete={handleDelete}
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
            <div style={{ marginTop: '1rem', display: 'flex', gap: '1rem', justifyContent: 'center', flexWrap: 'wrap' }}>
              <ModelPicker value={selectedModel} onChange={setSelectedModel} />
              {prompts.length > 0 && (
                <Select
                  isOpen={promptPickerOpen}
                  selected={selectedPrompt}
                  onSelect={(_e, val) => { setSelectedPrompt(val as string); setPromptPickerOpen(false); }}
                  onOpenChange={setPromptPickerOpen}
                  toggle={(ref) => (
                    <MenuToggle ref={ref} onClick={() => setPromptPickerOpen(!promptPickerOpen)} isExpanded={promptPickerOpen} style={{ minWidth: '180px' }}>
                      {selectedPrompt ? prompts.find(p => p.id === selectedPrompt)?.name : 'System prompt'}
                    </MenuToggle>
                  )}
                >
                  <SelectList>
                    <SelectOption value="">None</SelectOption>
                    {prompts.map(p => <SelectOption key={p.id} value={p.id}>{p.name} (v{p.version})</SelectOption>)}
                  </SelectList>
                </Select>
              )}
            </div>
          </div>
        </Bullseye>
      )}
    </Layout>
  );
}
