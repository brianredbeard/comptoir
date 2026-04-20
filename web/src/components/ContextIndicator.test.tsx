import { describe, it, expect, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { renderWithAuth } from '../test/helpers';
import { ContextIndicator } from './ContextIndicator';

describe('ContextIndicator', () => {
  it('loads and displays token usage', async () => {
    renderWithAuth(<ContextIndicator conversationId="conv-1" />);

    await waitFor(() => {
      expect(screen.getByText(/1,500.*32,768 tokens/i)).toBeInTheDocument();
    });
  });

  it('shows progress bar', async () => {
    const { container } = renderWithAuth(<ContextIndicator conversationId="conv-1" />);

    await waitFor(() => {
      const progress = container.querySelector('[role="progressbar"]');
      expect(progress).toBeInTheDocument();
    });
  });

  it('calls onRefresh when usage loads', async () => {
    const onRefresh = vi.fn();

    renderWithAuth(
      <ContextIndicator
        conversationId="conv-1"
        onRefresh={onRefresh}
      />
    );

    await waitFor(() => {
      expect(onRefresh).toHaveBeenCalled();
    });
  });

  it('provides refreshUsage callback', async () => {
    const onRefreshUsage = vi.fn();

    renderWithAuth(
      <ContextIndicator
        conversationId="conv-1"
        onRefreshUsage={onRefreshUsage}
      />
    );

    await waitFor(() => {
      expect(onRefreshUsage).toHaveBeenCalledWith(expect.any(Function));
    });
  });
});
