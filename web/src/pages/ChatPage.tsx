import { useEffect, useRef, useState } from 'react';
import { PageSection, Spinner, Bullseye, Flex, FlexItem, MenuToggle, Select, SelectList, SelectOption } from '@patternfly/react-core';
import { promptsApi, PromptTemplate } from '../api/prompts';
import { useConversations } from '../hooks/useConversations';
import { useChat } from '../hooks/useChat';
import { useHealth } from '../hooks/useHealth';
import { GroupedConversationList } from '../components/GroupedConversationList';
import { ContextIndicator } from '../components/ContextIndicator';
import { MessageList } from '../components/MessageList';
import { StreamingMessage } from '../components/StreamingMessage';
import { ChatInput } from '../components/ChatInput';
import { ModelPicker } from '../components/ModelPicker';
import { HealthBanner } from '../components/HealthBanner';
import { Layout } from '../components/Layout';
import { HelpPopover } from '../components/help/HelpPopover';

function ChatPanel({ conversationId, workspaceId, onMessagesChange, refreshUsageFn, onHasMessagesChange, prefillContent, onPrefillConsumed }: {
  conversationId: string;
  workspaceId?: string;
  onMessagesChange: () => void;
  refreshUsageFn?: () => Promise<void>;
  onHasMessagesChange?: (hasMessages: boolean) => void;
  prefillContent?: string;
  onPrefillConsumed?: () => void;
}) {
  const { messages, streamingContent, isStreaming, loadMessages, sendMessage, regenerate } = useChat({
    conversationId,
    onMessagesChange,
  });
  const messagesEndRef = useRef<HTMLDivElement>(null);

  useEffect(() => { loadMessages(); }, [loadMessages]);

  useEffect(() => {
    onHasMessagesChange?.(messages.length > 0);
  }, [messages.length, onHasMessagesChange]);

  useEffect(() => {
    messagesEndRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [messages, streamingContent]);

  const handleInsert = async (content: string, role: string): Promise<void> => {
    await fetch(`/api/v1/conversations/${conversationId}/messages/insert`, {
      method: 'POST',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ content, role }),
    });
    loadMessages();
    onMessagesChange();
  };

  return (
    <div style={{ display: 'flex', flexDirection: 'column', height: '100%' }}>
      <PageSection isFilled style={{ overflowY: 'auto', flex: 1 }}>
        <MessageList
          messages={messages}
          conversationId={conversationId}
          onUpdate={onMessagesChange}
          onRefreshUsage={refreshUsageFn}
          onRegenerate={regenerate}
          isStreaming={isStreaming}
          onSaveAsShortcut={() => {}}
        />
        <StreamingMessage content={streamingContent} isStreaming={isStreaming} />
        <div ref={messagesEndRef} />
      </PageSection>
      <ChatInput
        conversationId={conversationId}
        workspaceId={workspaceId}
        onSend={sendMessage}
        onInsert={handleInsert}
        disabled={isStreaming}
        prefillContent={prefillContent}
        onPrefillConsumed={onPrefillConsumed}
      />
    </div>
  );
}

export function ChatPage() {
  const { conversations, loading: convsLoading, create, remove, refresh } = useConversations();
  const health = useHealth();
  const [activeConvId, setActiveConvId] = useState<string | null>(null);
  const [selectedModel, setSelectedModel] = useState('default');
  const [refreshUsage, setRefreshUsage] = useState<(() => Promise<void>) | null>(null);
  const [activeConvHasMessages, setActiveConvHasMessages] = useState(false);
  const [prefillContent, setPrefillContent] = useState<string>('');

  const activeConv = conversations.find(c => c.id === activeConvId);
  const workspaceId = activeConv?.workspace_id;

  const handleModelChange = (modelId: string) => {
    setSelectedModel(modelId);
    // Update existing conversation's model if one is active
    if (activeConvId) {
      fetch(`/api/v1/conversations/${activeConvId}/model`, {
        method: 'PATCH',
        credentials: 'include',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ model_id: modelId }),
      }).catch(console.error);
    }
  };
  const [prompts, setPrompts] = useState<PromptTemplate[]>([]);
  const [selectedPrompt, setSelectedPrompt] = useState<string>('');
  const [promptPickerOpen, setPromptPickerOpen] = useState(false);

  useEffect(() => { promptsApi.list().then(setPrompts).catch(console.error); }, []);

  const handleCreate = async () => {
    // Don't create a new chat if the active one has no messages yet
    if (activeConvId && !activeConvHasMessages) {
      return;
    }
    const systemPrompt = prompts.find(p => p.id === selectedPrompt)?.content;
    const conv = await create('New Chat', selectedModel, systemPrompt);
    setActiveConvId(conv.id);
    setActiveConvHasMessages(false);
  };

  const handleCreateInWorkspace = async (workspaceId: string) => {
    const systemPrompt = prompts.find(p => p.id === selectedPrompt)?.content;
    // Create conversation with workspace_id
    const resp = await fetch('/api/v1/conversations', {
      method: 'POST',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        title: 'New Chat',
        model_id: selectedModel,
        system_prompt: systemPrompt,
        workspace_id: workspaceId,
      }),
    });
    const conv = await resp.json();
    setActiveConvId(conv.id);
    refresh();
  };

  const handleDelete = async (id: string) => {
    await remove(id);
    if (activeConvId === id) {
      setActiveConvId(null);
    }
  };

  const handleDeleteWorkspace = async (workspaceId: string) => {
    if (!confirm('Delete this workspace? All conversations will be moved to each owner\'s Personal workspace. Members will lose access. This action is logged in the audit trail.')) return;
    await fetch(`/api/v1/workspaces/${workspaceId}`, {
      method: 'DELETE',
      credentials: 'include',
    });
    refresh();
  };

  const sidebar = (
    <GroupedConversationList
      conversations={conversations}
      activeId={activeConvId ?? undefined}
      onSelect={setActiveConvId}
      onCreate={handleCreate}
      onCreateInWorkspace={handleCreateInWorkspace}
      onDelete={handleDelete}
      onDeleteWorkspace={handleDeleteWorkspace}
      onUpdate={refresh}
      onFillInput={setPrefillContent}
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
      <HealthBanner db={health.db} spicedb={health.spicedb} providers={health.providers} />
      {activeConvId ? (
        <>
          <div style={{ borderBottom: '1px solid var(--pf-t--global--border--color--default)' }}>
            <Flex style={{ padding: '0.5rem 1rem', gap: '0.5rem', alignItems: 'center' }}>
              <FlexItem>
                <ModelPicker value={selectedModel} onChange={handleModelChange} />
              </FlexItem>
              <FlexItem>
                <HelpPopover
                  sectionId="models"
                  description="Switch between different AI models. Model availability depends on administrator configuration."
                />
              </FlexItem>
            </Flex>
            <ContextIndicator
              conversationId={activeConvId}
              onRefresh={refresh}
              onRefreshUsage={(fn) => setRefreshUsage(() => fn)}
            />
          </div>
          <ChatPanel
            conversationId={activeConvId}
            workspaceId={workspaceId}
            onMessagesChange={refresh}
            refreshUsageFn={refreshUsage ?? undefined}
            onHasMessagesChange={setActiveConvHasMessages}
            prefillContent={prefillContent}
            onPrefillConsumed={() => setPrefillContent('')}
          />
        </>
      ) : (
        <Bullseye>
          <div style={{ textAlign: 'center', color: 'var(--pf-t--global--text--color--subtle)' }}>
            <h2>Select a conversation or start a new chat</h2>
            <div style={{ marginTop: '1rem', display: 'flex', gap: '1rem', justifyContent: 'center', flexWrap: 'wrap' }}>
              <ModelPicker value={selectedModel} onChange={handleModelChange} />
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
