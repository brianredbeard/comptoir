import { describe, it, expect, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { ChatWelcomePanel } from './ChatWelcomePanel';

const mockPrompts = [
  { id: 'p1', name: 'Report Writer', content: 'You are a report writer', version: 1, is_enabled: true, variables: [], tags: [], workspace_id: undefined, created_at: '2026-01-01T00:00:00Z' },
  { id: 'p2', name: 'Code Helper', content: 'You are a code helper', version: 1, is_enabled: true, variables: [], tags: [], workspace_id: undefined, created_at: '2026-01-01T00:00:00Z' },
];

describe('ChatWelcomePanel', () => {
  it('renders welcome heading and orientation text', () => {
    render(<ChatWelcomePanel prompts={mockPrompts} onSelectPrompt={vi.fn()} />);

    expect(screen.getByText(/Start a conversation/i)).toBeInTheDocument();
    expect(screen.getByText(/model and prompt are set in the bar above/i)).toBeInTheDocument();
  });

  it('renders prompt suggestion cards', () => {
    render(<ChatWelcomePanel prompts={mockPrompts} onSelectPrompt={vi.fn()} />);

    expect(screen.getByText('Report Writer')).toBeInTheDocument();
    expect(screen.getByText('Code Helper')).toBeInTheDocument();
  });

  it('calls onSelectPrompt when card clicked', async () => {
    const user = userEvent.setup();
    const onSelectPrompt = vi.fn();

    render(<ChatWelcomePanel prompts={mockPrompts} onSelectPrompt={onSelectPrompt} />);

    const card = screen.getByText('Report Writer');
    await user.click(card);

    expect(onSelectPrompt).toHaveBeenCalledWith('p1');
  });

  it('handles zero prompts gracefully', () => {
    render(<ChatWelcomePanel prompts={[]} onSelectPrompt={vi.fn()} />);

    expect(screen.getByText(/Type a message below to start chatting/i)).toBeInTheDocument();
  });

  it('renders help trigger in welcome panel', () => {
    render(<ChatWelcomePanel prompts={mockPrompts} onSelectPrompt={vi.fn()} />);

    expect(screen.getByText('Need help getting started?')).toBeInTheDocument();
  });
});
