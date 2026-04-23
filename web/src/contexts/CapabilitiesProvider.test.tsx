import { describe, it, expect, beforeEach, vi, afterEach } from 'vitest';
import { render, waitFor } from '@testing-library/react';
import { CapabilitiesProvider, useCapabilities } from './CapabilitiesProvider';
import { server } from '../test/mocks/server';
import { http, HttpResponse } from 'msw';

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
    vi.useRealTimers();
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('fetches and provides LOCAL capabilities', async () => {
    server.use(
      http.get('/api/v1/capabilities', () => {
        return HttpResponse.json({
          Conversations: true,
          Prompts: true,
          Workspace: true,
          Sharing: true,
          PATs: true,
          Settings: true,
          Collaboration: false,
          Admin: true, // LOCAL mode has Admin for provider config
          Documents: false,
          RAG: false,
          MCPGovernance: false,
          UsageAnalytics: false,
          Moderation: false,
        });
      })
    );

    const { getByTestId } = render(
      <CapabilitiesProvider>
        <TestComponent />
      </CapabilitiesProvider>
    );

    await waitFor(() => {
      expect(getByTestId('conversations').textContent).toBe('true');
      expect(getByTestId('collaboration').textContent).toBe('false');
      expect(getByTestId('admin').textContent).toBe('true');
    });
  });

  it('fetches and provides STANDARD capabilities', async () => {
    // Default MSW handler already returns STANDARD capabilities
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

  it('shows error banner after retries fail', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });

    server.use(
      http.get('/api/v1/capabilities', () => {
        return new HttpResponse(null, { status: 500 });
      })
    );

    const { getByText } = render(
      <CapabilitiesProvider>
        <TestComponent />
      </CapabilitiesProvider>
    );

    // Fast-forward through retry delays (2s + 4s from attempt 1)
    await vi.advanceTimersByTimeAsync(10000);

    // Provider shows error banner instead of children after all retries fail
    await waitFor(() => {
      expect(getByText(/Unable to connect to server/i)).toBeInTheDocument();
    });

    vi.useRealTimers();
  }, 20000);
});
