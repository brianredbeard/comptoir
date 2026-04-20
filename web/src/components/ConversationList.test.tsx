import { describe, it, expect, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithAuth } from '../test/helpers';
import { ConversationList } from './ConversationList';
import { Conversation } from '../api/client';

const mockConversations: Conversation[] = [
  {
    id: 'conv-1',
    title: 'First Chat',
    model_id: 'default',
    created_at: '2026-04-18T00:00:00Z',
    updated_at: '2026-04-18T00:00:00Z',
  },
  {
    id: 'conv-2',
    title: 'Second Chat',
    model_id: 'gpt-4',
    created_at: '2026-04-18T00:00:00Z',
    updated_at: '2026-04-18T00:00:00Z',
  },
];

describe('ConversationList', () => {
  it('renders conversation titles', () => {
    renderWithAuth(
      <ConversationList
        conversations={mockConversations}
        activeId={undefined}
        onSelect={vi.fn()}
        onCreate={vi.fn()}
        onDelete={vi.fn()}
      />
    );

    expect(screen.getByText('First Chat')).toBeInTheDocument();
    expect(screen.getByText('Second Chat')).toBeInTheDocument();
  });

  it('calls onSelect when conversation clicked', () => {
    const onSelect = vi.fn();

    renderWithAuth(
      <ConversationList
        conversations={mockConversations}
        activeId={undefined}
        onSelect={onSelect}
        onCreate={vi.fn()}
        onDelete={vi.fn()}
      />
    );

    screen.getByText('First Chat').click();

    expect(onSelect).toHaveBeenCalledWith('conv-1');
  });

  it('renders empty state when no conversations', () => {
    const { container } = renderWithAuth(
      <ConversationList
        conversations={[]}
        activeId={undefined}
        onSelect={vi.fn()}
        onCreate={vi.fn()}
        onDelete={vi.fn()}
      />
    );

    // Empty list should render minimal content
    expect(container.querySelector('div')).toBeInTheDocument();
  });
});
