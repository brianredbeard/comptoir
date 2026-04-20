import { describe, it, expect, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { renderWithAuth } from '../test/helpers';
import { RetryControls } from './RetryControls';

describe('RetryControls', () => {
  it('renders retry button', () => {
    renderWithAuth(
      <RetryControls
        onRetry={vi.fn()}
        onRetryWith={vi.fn()}
      />
    );

    expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument();
  });

  it('calls onRetry when retry button clicked', async () => {
    const onRetry = vi.fn();
    const user = userEvent.setup();

    renderWithAuth(
      <RetryControls
        onRetry={onRetry}
        onRetryWith={vi.fn()}
      />
    );

    await user.click(screen.getByRole('button', { name: 'Retry' }));

    expect(onRetry).toHaveBeenCalled();
  });

  it('renders retry with dropdown', () => {
    renderWithAuth(
      <RetryControls
        onRetry={vi.fn()}
        onRetryWith={vi.fn()}
      />
    );

    expect(screen.getByRole('button', { name: 'Retry with...' })).toBeInTheDocument();
  });

  it('loads and displays models in dropdown', async () => {
    const user = userEvent.setup();

    renderWithAuth(
      <RetryControls
        onRetry={vi.fn()}
        onRetryWith={vi.fn()}
      />
    );

    // Open dropdown
    await user.click(screen.getByRole('button', { name: 'Retry with...' }));

    // Models from MSW handler
    await waitFor(() => {
      expect(screen.getByText('Default Model')).toBeInTheDocument();
    });
  });

  it('calls onRetryWith when model selected', async () => {
    const onRetryWith = vi.fn();
    const user = userEvent.setup();

    renderWithAuth(
      <RetryControls
        onRetry={vi.fn()}
        onRetryWith={onRetryWith}
      />
    );

    await user.click(screen.getByRole('button', { name: 'Retry with...' }));

    await waitFor(() => {
      expect(screen.getByText('GPT-4')).toBeInTheDocument();
    });

    await user.click(screen.getByText('GPT-4'));

    expect(onRetryWith).toHaveBeenCalledWith('gpt-4');
  });

  it('disables controls when disabled prop is true', () => {
    renderWithAuth(
      <RetryControls
        onRetry={vi.fn()}
        onRetryWith={vi.fn()}
        disabled={true}
      />
    );

    expect(screen.getByRole('button', { name: 'Retry' })).toBeDisabled();
    expect(screen.getByRole('button', { name: 'Retry with...' })).toBeDisabled();
  });
});
