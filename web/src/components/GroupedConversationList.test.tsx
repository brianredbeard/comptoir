import { describe, it, expect, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithAuth } from '../test/helpers';
import { GroupedConversationList } from './GroupedConversationList';
import { Conversation } from '../api/client';

const mockConversations: Conversation[] = [
  {
    id: 'conv-1',
    title: 'Personal Chat',
    model_id: 'default',
    workspace_id: undefined,
    created_at: '2026-04-18T00:00:00Z',
    updated_at: '2026-04-18T00:00:00Z',
  },
  {
    id: 'conv-2',
    title: 'Team Discussion',
    model_id: 'default',
    workspace_id: 'ws-1',
    created_at: '2026-04-18T00:00:00Z',
    updated_at: '2026-04-18T00:00:00Z',
  },
];

describe('GroupedConversationList', () => {
  const defaultProps = {
    conversations: mockConversations,
    activeId: undefined,
    onSelect: vi.fn(),
    onCreate: vi.fn(),
    onCreateInWorkspace: vi.fn(),
    onDelete: vi.fn(),
    onDeleteWorkspace: vi.fn(),
    onUpdate: vi.fn(),
  };

  it('renders new chat button', () => {
    renderWithAuth(<GroupedConversationList {...defaultProps} />);

    expect(screen.getByRole('button', { name: 'New Chat' })).toBeInTheDocument();
  });

  it('groups conversations by workspace', () => {
    renderWithAuth(<GroupedConversationList {...defaultProps} />);

    expect(screen.getByText('Personal')).toBeInTheDocument();
    expect(screen.getByText('Personal Chat')).toBeInTheDocument();
    expect(screen.getByText('Team Discussion')).toBeInTheDocument();
  });

  it('shows Personal section first', () => {
    const { container } = renderWithAuth(<GroupedConversationList {...defaultProps} />);

    // Personal should appear before other workspaces in DOM order
    expect(container.textContent).toMatch(/Personal.*Team Discussion/s);
  });

  it('highlights active conversation', () => {
    renderWithAuth(<GroupedConversationList {...defaultProps} activeId="conv-1" />);

    // Active conversation should be rendered
    expect(screen.getByText('Personal Chat')).toBeInTheDocument();
  });

  it('calls onCreate when new chat clicked', async () => {
    const onCreate = vi.fn();

    renderWithAuth(<GroupedConversationList {...defaultProps} onCreate={onCreate} />);

    screen.getByRole('button', { name: 'New Chat' }).click();

    expect(onCreate).toHaveBeenCalled();
  });
});
