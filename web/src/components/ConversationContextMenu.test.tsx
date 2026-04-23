import { describe, it, expect, vi, beforeEach } from 'vitest';
import { screen, fireEvent } from '@testing-library/react';
import { renderWithAuth } from '../test/helpers';
import { ConversationContextMenu } from './ConversationContextMenu';
import { Conversation } from '../api/client';

const mockConversation: Conversation = {
  id: 'conv-1',
  title: 'Test Chat',
  model_id: 'default',
  created_at: '2026-04-18T00:00:00Z',
  updated_at: '2026-04-18T00:00:00Z',
};

describe('ConversationContextMenu', () => {
  const defaultProps = {
    conversation: mockConversation,
    workspaces: [],
    onUpdate: vi.fn(),
    onDelete: vi.fn(),
    onFork: vi.fn(),
  };

  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('renders menu trigger button with icon', () => {
    renderWithAuth(<ConversationContextMenu {...defaultProps} />);
    const buttons = screen.getAllByRole('button');
    expect(buttons.length).toBeGreaterThan(0);
  });

  it('renders the component without crashing', () => {
    const { container } = renderWithAuth(<ConversationContextMenu {...defaultProps} />);
    expect(container.firstChild).toBeInTheDocument();
  });

  it('opens dropdown menu when trigger is clicked', () => {
    renderWithAuth(<ConversationContextMenu {...defaultProps} />);
    const trigger = screen.getByRole('button');
    fireEvent.click(trigger);
    // Menu should be open after click
    expect(screen.getByText(/Rename/i)).toBeInTheDocument();
  });

  it('shows rename option in menu', () => {
    renderWithAuth(<ConversationContextMenu {...defaultProps} />);
    const trigger = screen.getByRole('button');
    fireEvent.click(trigger);
    expect(screen.getByText(/Rename/i)).toBeInTheDocument();
  });

  it('shows delete option in menu', () => {
    renderWithAuth(<ConversationContextMenu {...defaultProps} />);
    const trigger = screen.getByRole('button');
    fireEvent.click(trigger);
    expect(screen.getByText(/Delete/i)).toBeInTheDocument();
  });

  it('shows fork option in menu', () => {
    renderWithAuth(<ConversationContextMenu {...defaultProps} />);
    const trigger = screen.getByRole('button');
    fireEvent.click(trigger);
    expect(screen.getByText(/Fork/i)).toBeInTheDocument();
  });

  it('shows export option in menu', () => {
    renderWithAuth(<ConversationContextMenu {...defaultProps} />);
    const trigger = screen.getByRole('button');
    fireEvent.click(trigger);
    expect(screen.getByText(/Download/i)).toBeInTheDocument();
  });

  it('shows share option in menu', () => {
    renderWithAuth(<ConversationContextMenu {...defaultProps} />);
    const trigger = screen.getByRole('button');
    fireEvent.click(trigger);
    expect(screen.getByText(/Share/i)).toBeInTheDocument();
  });

  it('shows move option when workspaces available', () => {
    const propsWithWorkspaces = {
      ...defaultProps,
      workspaces: [{ id: 'ws-1', name: 'Team WS', description: '', owner_id: 'user-1', created_at: '' }],
    };
    renderWithAuth(<ConversationContextMenu {...propsWithWorkspaces} />);
    const trigger = screen.getByRole('button');
    fireEvent.click(trigger);
    expect(screen.getByText(/Move/i)).toBeInTheDocument();
  });
});
