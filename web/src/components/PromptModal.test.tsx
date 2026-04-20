import { describe, it, expect, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { renderWithAuth } from '../test/helpers';
import { PromptModal } from './PromptModal';

describe('PromptModal', () => {
  it('renders create mode with empty form', () => {
    renderWithAuth(
      <PromptModal
        isOpen={true}
        onClose={vi.fn()}
        onSave={vi.fn()}
      />
    );

    expect(screen.getByRole('heading', { name: 'Create Prompt Template' })).toBeInTheDocument();
    expect(screen.getByText('Name')).toBeInTheDocument();
    expect(screen.getByText('Slash Command')).toBeInTheDocument();
    expect(screen.getByText('Content')).toBeInTheDocument();
  });

  it('auto-generates command from name', async () => {
    const user = userEvent.setup();

    renderWithAuth(
      <PromptModal
        isOpen={true}
        onClose={vi.fn()}
        onSave={vi.fn()}
      />
    );

    const textInputs = screen.getAllByRole('textbox');
    await user.type(textInputs[0], 'Code Review Helper'); // Name input

    await waitFor(() => {
      expect(textInputs[1]).toHaveValue('code-review-helper'); // Command input
    });
  });

  it('calls onSave with form data', async () => {
    const onSave = vi.fn();
    const user = userEvent.setup();

    renderWithAuth(
      <PromptModal
        isOpen={true}
        onClose={vi.fn()}
        onSave={onSave}
      />
    );

    const textInputs = screen.getAllByRole('textbox');
    await user.type(textInputs[0], 'Test Prompt'); // Name
    await user.type(textInputs[2], 'Test content'); // Content (index 2)

    await user.click(screen.getByRole('button', { name: /Create/i }));

    expect(onSave).toHaveBeenCalledWith(
      expect.objectContaining({
        name: 'Test Prompt',
        command: 'test-prompt',
        content: 'Test content',
      })
    );
  });

  it('calls onCancel when cancel clicked', async () => {
    const onCancel = vi.fn();
    const user = userEvent.setup();

    renderWithAuth(
      <PromptModal
        isOpen={true}
        onClose={onCancel}
        onSave={vi.fn()}
      />
    );

    await user.click(screen.getByRole('button', { name: 'Cancel' }));

    expect(onCancel).toHaveBeenCalled();
  });
});
