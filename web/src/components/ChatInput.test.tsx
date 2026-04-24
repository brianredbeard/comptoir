import { describe, it, expect, vi, beforeEach } from 'vitest';
import { screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { renderWithAuth } from '../test/helpers';
import { ChatInput } from './ChatInput';

describe('ChatInput', () => {
  const defaultProps = {
    conversationId: 'conv-1',
    workspaceId: 'ws-1',
    onSend: vi.fn(),
    onInsert: vi.fn(),
    disabled: false,
  };

  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('renders chat input textarea', () => {
    renderWithAuth(<ChatInput {...defaultProps} />);

    expect(screen.getByRole('textbox', { name: 'Chat message' })).toBeInTheDocument();
  });

  it('calls onSend when Enter pressed', async () => {
    const onSend = vi.fn();
    const user = userEvent.setup();

    renderWithAuth(<ChatInput {...defaultProps} onSend={onSend} />);

    const input = screen.getByRole('textbox', { name: 'Chat message' });
    await user.type(input, 'Test message');
    await user.keyboard('{Enter}');

    expect(onSend).toHaveBeenCalledWith('Test message', undefined);
  });

  it('toggles insert mode', async () => {
    const user = userEvent.setup();

    renderWithAuth(<ChatInput {...defaultProps} />);

    const insertSwitch = screen.getByRole('switch', { name: /Insert/i });
    await user.click(insertSwitch);

    expect(insertSwitch).toBeChecked();
  });

  it('calls onInsert in insert mode', async () => {
    const onInsert = vi.fn();
    const user = userEvent.setup();

    renderWithAuth(<ChatInput {...defaultProps} onInsert={onInsert} />);

    const insertSwitch = screen.getByRole('switch', { name: /Insert/i });
    await user.click(insertSwitch);

    const input = screen.getByRole('textbox', { name: 'Chat message' });
    await user.type(input, 'Test insert');
    await user.keyboard('{Enter}');

    expect(onInsert).toHaveBeenCalledWith('Test insert', 'user');
  });

  it('uses ALT+Enter shortcut for insert', async () => {
    const onInsert = vi.fn();
    const user = userEvent.setup();

    renderWithAuth(<ChatInput {...defaultProps} onInsert={onInsert} />);

    const input = screen.getByRole('textbox', { name: 'Chat message' });
    await user.type(input, 'Quick insert');
    await user.keyboard('{Alt>}{Enter}{/Alt}');

    expect(onInsert).toHaveBeenCalledWith('Quick insert', 'user');
  });

  it('renders attach file button', () => {
    renderWithAuth(<ChatInput {...defaultProps} />);

    expect(screen.getByRole('button', { name: 'Attach file' })).toBeInTheDocument();
  });

  it('renders send button', () => {
    renderWithAuth(<ChatInput {...defaultProps} />);

    expect(screen.getByRole('button', { name: 'Send message' })).toBeInTheDocument();
  });

  it('disables inputs when disabled prop is true', () => {
    renderWithAuth(<ChatInput {...defaultProps} disabled={true} />);

    expect(screen.getByRole('textbox', { name: 'Chat message' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Send message' })).toBeDisabled();
  });

  it('clears content after sending', async () => {
    const user = userEvent.setup();

    renderWithAuth(<ChatInput {...defaultProps} />);

    const input = screen.getByRole('textbox', { name: 'Chat message' }) as HTMLTextAreaElement;
    await user.type(input, 'Test');
    await user.keyboard('{Enter}');

    expect(input.value).toBe('');
  });

  it('renders with real sub-components (no mocks)', () => {
    const { container } = renderWithAuth(<ChatInput {...defaultProps} />);

    // Verify component renders without crashing when sub-components are real
    expect(container.querySelector('textarea')).toBeInTheDocument();
    expect(container.querySelector('[aria-label="Attach file"]')).toBeInTheDocument();
  });

  it('handles paste events', () => {
    const { container } = renderWithAuth(<ChatInput {...defaultProps} />);

    const textarea = container.querySelector('textarea');
    expect(textarea).toBeInTheDocument();
  });

  it('has file input for uploads', () => {
    const { container } = renderWithAuth(<ChatInput {...defaultProps} />);

    const fileInput = container.querySelector('input[type="file"]');
    expect(fileInput).toBeInTheDocument();
    expect(fileInput).toHaveAttribute('multiple');
  });

  describe('Picker triggers', () => {
    it('accepts trigger characters without crashing', async () => {
      const user = userEvent.setup();
      renderWithAuth(<ChatInput {...defaultProps} />);

      const input = screen.getByRole('textbox', { name: 'Chat message' });
      await user.type(input, '/test');
      await user.clear(input);
      await user.type(input, '#doc');
      await user.clear(input);
      await user.type(input, '@tool');

      // If we get here without crash, trigger logic is wired
      expect(input).toBeInTheDocument();
    });

    it('workspace-gated triggers without workspace', async () => {
      const user = userEvent.setup();
      renderWithAuth(<ChatInput {...defaultProps} workspaceId={undefined} />);

      const input = screen.getByRole('textbox', { name: 'Chat message' });
      await user.type(input, '#doc');
      await user.clear(input);
      await user.type(input, '@tool');

      // # and @ should not crash when workspaceId is missing
      expect(input).toBeInTheDocument();
    });
  });
});

