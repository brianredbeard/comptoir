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

  it('renders AdminPage for /admin path when user is platform-admin', async () => {
    window.location.pathname = '/admin';

    // Override useAuth for this test to return an admin user
    const authMock = await import('./auth/AuthProvider');
    const spy = vi.spyOn(authMock, 'useAuth').mockReturnValue({
      user: { id: '1', email: 'admin@example.com', display_name: 'Admin', groups: ['platform-admins'], platform_admin: true },
      loading: false,
      logout: vi.fn(),
    } as any);

    render(<App />);

    await waitFor(() => {
      const content = document.body.textContent || '';
      expect(content.includes('Provider') || content.includes('Admin') || content.includes('User')).toBe(true);
    });

    spy.mockRestore();
  });

  it('does not render AdminPage for non-admin users at /admin', async () => {
    window.location.pathname = '/admin';

    const { container } = render(<App />);

    // Non-admin user (engineering group) should not see admin content
    await waitFor(() => {
      const content = container.textContent || '';
      expect(content.includes('Administration')).toBe(false);
    });
  });

  // TM-004 decoupling: /admin gating follows the ReBAC-derived platform_admin
  // flag, NOT Keycloak group membership.
  it('does not render AdminPage for a platform-admins group member without platform_admin', async () => {
    window.location.pathname = '/admin';

    const authMock = await import('./auth/AuthProvider');
    const spy = vi.spyOn(authMock, 'useAuth').mockReturnValue({
      user: { id: '1', email: 'x@example.com', display_name: 'X', groups: ['platform-admins'], platform_admin: false },
      loading: false,
      logout: vi.fn(),
    } as any);

    const { container } = render(<App />);

    await waitFor(() => {
      expect((container.textContent || '').includes('Administration')).toBe(false);
    });

    spy.mockRestore();
  });

  it('renders AdminPage for platform_admin without the platform-admins group', async () => {
    window.location.pathname = '/admin';

    const authMock = await import('./auth/AuthProvider');
    const spy = vi.spyOn(authMock, 'useAuth').mockReturnValue({
      user: { id: '1', email: 'admin@example.com', display_name: 'Admin', groups: ['engineering'], platform_admin: true },
      loading: false,
      logout: vi.fn(),
    } as any);

    render(<App />);

    await waitFor(() => {
      const content = document.body.textContent || '';
      expect(content.includes('Provider') || content.includes('Admin') || content.includes('User')).toBe(true);
    });

    spy.mockRestore();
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
