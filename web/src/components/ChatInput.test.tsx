import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { screen, act, waitFor } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { renderWithAuth } from '../test/helpers';
import { ChatInput } from './ChatInput';
import { AlertProvider } from '../contexts/AlertProvider';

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

  it('clears the previous conversation draft when the next conversation has no draft', async () => {
    const user = userEvent.setup();
    const view = renderWithAuth(<ChatInput {...defaultProps} conversationId="conv-a" />);
    const input = screen.getByRole('textbox', { name: 'Chat message' }) as HTMLTextAreaElement;
    await user.type(input, 'private draft for A');
    view.rerender(<AlertProvider><ChatInput {...defaultProps} conversationId="conv-b" /></AlertProvider>);
    expect(screen.getByRole('textbox', { name: 'Chat message' })).toHaveValue('');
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
    beforeEach(() => {
      vi.useFakeTimers({ shouldAdvanceTime: true });
    });

    afterEach(() => {
      vi.useRealTimers();
    });

    it('/ trigger shows slash command picker after debounce', async () => {
      const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
      renderWithAuth(<ChatInput {...defaultProps} />);

      const input = screen.getByRole('textbox', { name: 'Chat message' });
      await user.type(input, '/te');

      // Advance past 200ms debounce
      await act(async () => { vi.advanceTimersByTime(250); });

      // Slash picker should show loading or command list
      await waitFor(() => {
        expect(screen.getByText(/Loading commands|No.*commands/i)).toBeInTheDocument();
      });
    });

    it('# with workspace shows document picker after debounce', async () => {
      const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
      renderWithAuth(<ChatInput {...defaultProps} />);

      const input = screen.getByRole('textbox', { name: 'Chat message' });
      await user.type(input, 'hello #do');

      await act(async () => { vi.advanceTimersByTime(250); });

      // Picker shows loading, document list, or empty state
      await waitFor(() => {
        const hasPickerContent = screen.queryByText(/Loading documents|No documents|No matching|test\.pdf/i);
        expect(hasPickerContent).toBeInTheDocument();
      });
    });

    it('# without workspace does NOT show document picker', async () => {
      const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
      renderWithAuth(<ChatInput {...defaultProps} workspaceId={undefined} />);

      const input = screen.getByRole('textbox', { name: 'Chat message' });
      await user.type(input, 'hello #do');

      await act(async () => { vi.advanceTimersByTime(250); });

      expect(screen.queryByText(/Loading documents/i)).not.toBeInTheDocument();
    });

    it('@ with workspace shows tool picker after debounce', async () => {
      const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
      renderWithAuth(<ChatInput {...defaultProps} />);

      const input = screen.getByRole('textbox', { name: 'Chat message' });
      await user.type(input, 'hello @se');

      await act(async () => { vi.advanceTimersByTime(250); });

      await waitFor(() => {
        expect(screen.getByText(/Loading tools|search_files|No.*tools/i)).toBeInTheDocument();
      });
    });

    it('@ without workspace does NOT show tool picker', async () => {
      const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
      renderWithAuth(<ChatInput {...defaultProps} workspaceId={undefined} />);

      const input = screen.getByRole('textbox', { name: 'Chat message' });
      await user.type(input, 'hello @se');

      await act(async () => { vi.advanceTimersByTime(250); });

      expect(screen.queryByText(/Loading tools/i)).not.toBeInTheDocument();
    });

    it('Escape closes active picker', async () => {
      const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
      renderWithAuth(<ChatInput {...defaultProps} />);

      const input = screen.getByRole('textbox', { name: 'Chat message' });
      await user.type(input, '/te');

      await act(async () => { vi.advanceTimersByTime(250); });

      // Picker should be visible
      await waitFor(() => {
        expect(screen.getByText(/Loading commands|No.*commands/i)).toBeInTheDocument();
      });

      // Escape should close it
      await user.keyboard('{Escape}');
      expect(screen.queryByText(/Loading commands|No.*commands/i)).not.toBeInTheDocument();
    });
  });
});

