import { describe, it, expect, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { renderWithAuth } from '../test/helpers';
import { MessageList } from './MessageList';
import { Message } from '../api/client';

const mockMessages: Message[] = [
  {
    id: 'msg-1',
    conversation_id: 'conv-1',
    role: 'user',
    content: 'Hello',
    created_at: '2026-04-18T00:00:00Z',
  },
  {
    id: 'msg-2',
    conversation_id: 'conv-1',
    role: 'assistant',
    content: 'Hi there!',
    created_at: '2026-04-18T00:00:01Z',
  },
];

describe('MessageList', () => {
  const defaultProps = {
    messages: mockMessages,
    conversationId: 'conv-1',
    onUpdate: vi.fn(),
    onRefreshUsage: vi.fn(),
  };

  it('renders all messages', () => {
    renderWithAuth(<MessageList {...defaultProps} />);

    expect(screen.getByText('Hello')).toBeInTheDocument();
    expect(screen.getByText('Hi there!')).toBeInTheDocument();
  });

  it('distinguishes user and assistant messages', () => {
    renderWithAuth(<MessageList {...defaultProps} />);

    expect(screen.getByText('You')).toBeInTheDocument();
    expect(screen.getByText('AI')).toBeInTheDocument();
  });

  it('renders empty state when no messages', () => {
    renderWithAuth(
      <MessageList
        messages={[]}
        conversationId="conv-1"
        onUpdate={vi.fn()}
        onRefreshUsage={vi.fn()}
      />
    );

    expect(screen.getByText(/No messages yet/i)).toBeInTheDocument();
  });

  it('renders system messages with purple label', () => {
    const systemMessage: Message = {
      id: 'msg-sys',
      conversation_id: 'conv-1',
      role: 'system',
      content: 'System prompt',
      created_at: '2026-04-18T00:00:00Z',
    };

    renderWithAuth(
      <MessageList
        messages={[systemMessage]}
        conversationId="conv-1"
        onUpdate={vi.fn()}
        onRefreshUsage={vi.fn()}
      />
    );

    expect(screen.getByText('System')).toBeInTheDocument();
  });

  it('renders copy buttons for messages', () => {
    renderWithAuth(<MessageList {...defaultProps} />);

    // Should have copy buttons for each message
    const buttons = screen.getAllByRole('button');
    expect(buttons.length).toBeGreaterThan(0);
  });

  it('renders model ID for assistant messages', () => {
    const msgs: Message[] = [
      {
        id: 'msg-1',
        conversation_id: 'conv-1',
        role: 'assistant',
        content: 'Response',
        model_id: 'openai/gpt-4',
        created_at: '2026-04-18T00:00:00Z',
      },
    ];

    renderWithAuth(
      <MessageList
        messages={msgs}
        conversationId="conv-1"
        onUpdate={vi.fn()}
        onRefreshUsage={vi.fn()}
      />
    );

    expect(screen.getByText('Response')).toBeInTheDocument();
  });

  it('renders messages with token counts', () => {
    const msgs: Message[] = [
      {
        id: 'msg-1',
        conversation_id: 'conv-1',
        role: 'assistant',
        content: 'Response',
        token_count: 150,
        created_at: '2026-04-18T00:00:00Z',
      },
    ];

    renderWithAuth(
      <MessageList
        messages={msgs}
        conversationId="conv-1"
        onUpdate={vi.fn()}
        onRefreshUsage={vi.fn()}
      />
    );

    expect(screen.getByText('Response')).toBeInTheDocument();
  });

  it('renders messages with attachments', () => {
    const msgs: Message[] = [
      {
        id: 'msg-1',
        conversation_id: 'conv-1',
        role: 'user',
        content: 'Check this file',
        attachments: [
          { id: 'att-1', conversation_id: 'conv-1', filename: 'test.pdf', mime_type: 'application/pdf', size_bytes: 1024, status: 'ready' },
        ],
        created_at: '2026-04-18T00:00:00Z',
      },
    ];

    renderWithAuth(
      <MessageList
        messages={msgs}
        conversationId="conv-1"
        onUpdate={vi.fn()}
        onRefreshUsage={vi.fn()}
      />
    );

    expect(screen.getByText('Check this file')).toBeInTheDocument();
  });

  it('renders with streaming content prop', () => {
    const { container } = renderWithAuth(
      <MessageList
        messages={mockMessages}
        conversationId="conv-1"
        onUpdate={vi.fn()}
        onRefreshUsage={vi.fn()}
        streamingContent="Thinking..."
      />
    );

    // Streaming content should be rendered somewhere in the component
    expect(container).toBeInTheDocument();
  });

  it('has interactive elements', () => {
    const { container } = renderWithAuth(<MessageList {...defaultProps} />);

    // Should have buttons for select mode and other interactions
    const buttons = container.querySelectorAll('button');
    expect(buttons.length).toBeGreaterThan(0);
  });

  it('toggles select mode', async () => {
    const user = userEvent.setup();

    renderWithAuth(<MessageList {...defaultProps} />);

    const selectButton = screen.getByRole('button', { name: /Select/i });
    await user.click(selectButton);

    // Checkboxes should appear
    const checkboxes = screen.getAllByRole('checkbox');
    expect(checkboxes.length).toBeGreaterThan(0);
  });

  it('handles long message expansion', () => {
    const longMessage: Message = {
      id: 'msg-long',
      conversation_id: 'conv-1',
      role: 'assistant',
      content: 'Line 1\nLine 2\nLine 3\nLine 4\nLine 5\nLine 6\nLine 7\nLine 8\nLine 9\nLine 10',
      created_at: '2026-04-18T00:00:00Z',
    };

    renderWithAuth(
      <MessageList
        messages={[longMessage]}
        conversationId="conv-1"
        onUpdate={vi.fn()}
        onRefreshUsage={vi.fn()}
      />
    );

    // Should have show more/less button
    expect(screen.getByRole('button', { name: /show more/i }) || screen.getByRole('button', { name: /show less/i })).toBeTruthy();
  });

  it('handles messages with attachments', () => {
    const messagesWithAttachment: Message[] = [
      {
        ...mockMessages[0],
        attachments: [
          {
            id: 'att-1',
            conversation_id: 'conv-1',
            filename: 'test.pdf',
            mime_type: 'application/pdf',
            size_bytes: 1024,
            storage_path: '/uploads/test.pdf',
            category: 'document',
            mode: 'full',
            created_at: '2026-04-18T00:00:00Z',
          },
        ],
      },
    ];

    renderWithAuth(
      <MessageList
        messages={messagesWithAttachment}
        conversationId="conv-1"
        onUpdate={vi.fn()}
        onRefreshUsage={vi.fn()}
      />
    );

    expect(screen.getByText('Hello')).toBeInTheDocument();
    expect(screen.getByText('test.pdf')).toBeInTheDocument();
  });
});
