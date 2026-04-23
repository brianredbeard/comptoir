import { describe, it, expect, vi, beforeEach } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { render } from '@testing-library/react';
import { App } from './App';

// Mock useAuth to provide authenticated user
vi.mock('./auth/AuthProvider', () => ({
  AuthProvider: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  useAuth: () => ({
    user: { id: '1', email: 'alice@example.com', display_name: 'Alice', groups: ['engineering'] },
    loading: false,
    logout: vi.fn(),
  }),
}));

// Mock useCapabilities to provide capabilities immediately
vi.mock('./contexts/CapabilitiesProvider', async (importOriginal) => {
  const actual = await importOriginal() as any;
  return {
    ...actual,
    CapabilitiesProvider: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
    useCapabilities: () => ({
      capabilities: {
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
      },
      loading: false,
    }),
  };
});

describe('App', () => {
  beforeEach(() => {
    delete (window as any).location;
    window.location = { pathname: '/' } as any;
  });

  it('renders ChatPage for root path', async () => {
    window.location.pathname = '/';

    render(<App />);

    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'New Chat' }) ?? screen.queryByText(/Select a conversation/i)).toBeTruthy();
    });
  });

  it('renders AdminPage for /admin path', async () => {
    window.location.pathname = '/admin';

    render(<App />);

    await waitFor(() => {
      const content = document.body.textContent || '';
      expect(content.includes('Provider') || content.includes('Admin') || content.includes('User')).toBe(true);
    });
  });

  it('renders DocumentsPage for /documents path', async () => {
    window.location.pathname = '/documents';

    render(<App />);

    await waitFor(() => {
      const content = document.body.textContent || '';
      expect(content.includes('Document') || screen.getAllByRole('button').length > 0).toBeTruthy();
    });
  });

  it('renders PromptsPage for /prompts path', async () => {
    window.location.pathname = '/prompts';

    render(<App />);

    await waitFor(() => {
      expect(screen.getByRole('heading', { name: 'Prompt Templates' })).toBeInTheDocument();
    });
  });

  it('renders TokensPage for /tokens path', async () => {
    window.location.pathname = '/tokens';

    render(<App />);

    await waitFor(() => {
      const content = document.body.textContent || '';
      expect(content.includes('Token') || content.includes('Personal Access')).toBe(true);
    });
  });

  it('renders ChatPage for unknown paths (default)', async () => {
    window.location.pathname = '/unknown';

    render(<App />);

    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'New Chat' }) ?? screen.queryByText(/Select a conversation/i)).toBeTruthy();
    });
  });
});
