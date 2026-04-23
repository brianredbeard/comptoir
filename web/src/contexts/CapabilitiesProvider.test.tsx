import { describe, it, expect, beforeEach, vi, afterEach } from 'vitest';
import { render, waitFor } from '@testing-library/react';
import { CapabilitiesProvider, useCapabilities } from './CapabilitiesProvider';

function TestComponent() {
  const { capabilities, loading } = useCapabilities();
  if (loading) return <div>Loading...</div>;
  if (!capabilities) return <div>No capabilities</div>;
  return (
    <div>
      <span data-testid="conversations">{String(capabilities.Conversations)}</span>
      <span data-testid="collaboration">{String(capabilities.Collaboration)}</span>
      <span data-testid="admin">{String(capabilities.Admin)}</span>
    </div>
  );
}

describe('CapabilitiesProvider', () => {
  beforeEach(() => {
    global.fetch = vi.fn();
    vi.useRealTimers();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('fetches and provides LOCAL capabilities', async () => {
    const localCaps = {
      Conversations: true,
      Prompts: true,
      Workspace: true,
      Sharing: true,
      PATs: true,
      Settings: true,
      Collaboration: false,
      Admin: false,
      Documents: false,
      RAG: false,
      MCPGovernance: false,
      UsageAnalytics: false,
      Moderation: false,
    };

    (global.fetch as any).mockResolvedValueOnce({
      json: async () => localCaps,
    });

    const { getByTestId } = render(
      <CapabilitiesProvider>
        <TestComponent />
      </CapabilitiesProvider>
    );

    await waitFor(() => {
      expect(getByTestId('conversations').textContent).toBe('true');
      expect(getByTestId('collaboration').textContent).toBe('false');
      expect(getByTestId('admin').textContent).toBe('false');
    });
  });

  it('fetches and provides STANDARD capabilities', async () => {
    const standardCaps = {
      Conversations: true,
      Prompts: true,
      Workspace: true,
      Sharing: true,
      PATs: true,
      Settings: true,
      Collaboration: true,
      Admin: true,
      Documents: true,
      RAG: true,
      MCPGovernance: true,
      UsageAnalytics: true,
      Moderation: true,
    };

    (global.fetch as any).mockResolvedValueOnce({
      json: async () => standardCaps,
    });

    const { getByTestId } = render(
      <CapabilitiesProvider>
        <TestComponent />
      </CapabilitiesProvider>
    );

    await waitFor(() => {
      expect(getByTestId('conversations').textContent).toBe('true');
      expect(getByTestId('collaboration').textContent).toBe('true');
      expect(getByTestId('admin').textContent).toBe('true');
    });
  });

  it('defaults to degraded capabilities after retries fail', async () => {
    (global.fetch as any).mockRejectedValue(new Error('Network error'));

    const { getByTestId } = render(
      <CapabilitiesProvider>
        <TestComponent />
      </CapabilitiesProvider>
    );

    // Wait for retries to complete (up to 10s with exponential backoff)
    await waitFor(
      () => {
        expect(getByTestId('conversations').textContent).toBe('true');
        expect(getByTestId('collaboration').textContent).toBe('false');
        expect(getByTestId('admin').textContent).toBe('false');
      },
      { timeout: 10000 }
    );
  });
});
