import { describe, it, expect, vi, beforeEach } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { renderWithAuth, mockAdminUser } from '../test/helpers';
import { AdminPage } from './AdminPage';

const mockUseAuth = vi.fn();

vi.mock('../auth/AuthProvider', () => ({
  useAuth: () => mockUseAuth(),
}));

describe('AdminPage', () => {
  beforeEach(() => {
    mockUseAuth.mockReturnValue({
      user: mockAdminUser,
      loading: false,
      logout: vi.fn(),
    });
  });

  it('renders admin page heading', async () => {
    renderWithAuth(<AdminPage />);

    await waitFor(() => {
      expect(screen.getByRole('heading', { name: /Administration/i })).toBeInTheDocument();
    });
  });

  it('shows overview with 3 group cards by default', async () => {
    renderWithAuth(<AdminPage />);

    await waitFor(() => {
      expect(screen.getByText(/Configure AI providers/i)).toBeInTheDocument();
      expect(screen.getByText(/Manage users, budgets/i)).toBeInTheDocument();
      expect(screen.getByText(/Review compliance/i)).toBeInTheDocument();
    });
  });

  it('shows sectioned side nav with 3 groups', async () => {
    renderWithAuth(<AdminPage />);

    await waitFor(() => {
      // Nav should have nav items for all sections
      const providers = screen.getAllByText('Providers');
      const users = screen.getAllByText('Users');
      const audit = screen.getAllByText('Audit Log');
      expect(providers.length).toBeGreaterThan(0);
      expect(users.length).toBeGreaterThan(0);
      expect(audit.length).toBeGreaterThan(0);
    });
  });

  it('navigates to Providers when Infrastructure nav item clicked', async () => {
    const user = userEvent.setup();
    renderWithAuth(<AdminPage />);

    await waitFor(() => {
      const providers = screen.getAllByText('Providers');
      expect(providers.length).toBeGreaterThan(0);
    });

    // Click the nav item (first Providers text)
    const providersLinks = screen.getAllByText('Providers');
    await user.click(providersLinks[0]);

    await waitFor(() => {
      // ProviderList renders (has specific content we can check for)
      expect(screen.getByText(/Add Provider/i)).toBeInTheDocument();
    });
  });

  it('navigates to Users when Governance nav item clicked', async () => {
    const user = userEvent.setup();
    renderWithAuth(<AdminPage />);

    await waitFor(() => {
      const users = screen.getAllByText('Users');
      expect(users.length).toBeGreaterThan(0);
    });

    // Click the nav item (first Users text)
    const usersLinks = screen.getAllByText('Users');
    await user.click(usersLinks[0]);

    await waitFor(() => {
      // UserList renders - check for table header
      const emailHeaders = screen.getAllByText(/Email/i);
      expect(emailHeaders.length).toBeGreaterThan(0);
    });
  });

  it('overview card click navigates to first section item', async () => {
    const user = userEvent.setup();
    renderWithAuth(<AdminPage />);

    await waitFor(() => {
      // Overview should be visible
      expect(screen.getByText(/Admin Overview/i)).toBeInTheDocument();
      expect(screen.getByText(/Configure AI providers and automation services/i)).toBeInTheDocument();
    });

    // Click the text inside the Infrastructure card to trigger navigation
    await user.click(screen.getByText(/Configure AI providers and automation services/i));

    await waitFor(() => {
      // Should navigate to Providers (first item in Infrastructure section)
      expect(screen.getByText(/Add Provider/i)).toBeInTheDocument();
    });
  });

  it('shows honest placeholder for MCP Servers', async () => {
    const user = userEvent.setup();
    renderWithAuth(<AdminPage />);

    await waitFor(() => {
      const mcp = screen.getAllByText('MCP Servers');
      expect(mcp.length).toBeGreaterThan(0);
    });

    await user.click(screen.getAllByText('MCP Servers')[0]);

    await waitFor(() => {
      // MCPServerManager component is now wired — expect the actual component
      expect(screen.queryByText(/Add Server/i) ?? screen.queryByText(/No MCP servers configured/i)).toBeTruthy();
    });
  });

  it('shows honest placeholder for Budgets', async () => {
    const user = userEvent.setup();
    renderWithAuth(<AdminPage />);

    await waitFor(() => {
      const budgets = screen.getAllByText('Budgets');
      expect(budgets.length).toBeGreaterThan(0);
    });

    await user.click(screen.getAllByText('Budgets')[0]);

    await waitFor(() => {
      expect(screen.getByText(/Not Yet Available/i)).toBeInTheDocument();
      expect(screen.getByText(/spending limits/i)).toBeInTheDocument();
    });
  });

  it('shows honest placeholder for Deleted Messages', async () => {
    const user = userEvent.setup();
    renderWithAuth(<AdminPage />);

    await waitFor(() => {
      const deleted = screen.getAllByText('Deleted Messages');
      expect(deleted.length).toBeGreaterThan(0);
    });

    await user.click(screen.getAllByText('Deleted Messages')[0]);

    await waitFor(() => {
      expect(screen.getByText(/Not Yet Available/i)).toBeInTheDocument();
      expect(screen.getByText(/compliance purposes/i)).toBeInTheDocument();
    });
  });

  it('renders Usage & Costs component', async () => {
    const user = userEvent.setup();
    renderWithAuth(<AdminPage />);

    await waitFor(() => {
      const usage = screen.getAllByText('Usage & Costs');
      expect(usage.length).toBeGreaterThan(0);
    });

    await user.click(screen.getAllByText('Usage & Costs')[0]);

    await waitFor(() => {
      // UsageDashboard renders (has its own h2)
      const headings = screen.getAllByRole('heading', { name: /Usage & Costs/i });
      expect(headings.length).toBeGreaterThan(0);
    });
  });

  it('renders Audit Log component', async () => {
    const user = userEvent.setup();
    renderWithAuth(<AdminPage />);

    await waitFor(() => {
      const audit = screen.getAllByText('Audit Log');
      expect(audit.length).toBeGreaterThan(0);
    });

    await user.click(screen.getAllByText('Audit Log')[0]);

    await waitFor(() => {
      // AuditLog renders (check for table headers)
      expect(screen.getByText(/Time/i)).toBeInTheDocument();
    });
  });

  it('renders Moderation component', async () => {
    const user = userEvent.setup();
    renderWithAuth(<AdminPage />);

    await waitFor(() => {
      const moderation = screen.getAllByText('Moderation');
      expect(moderation.length).toBeGreaterThan(0);
    });

    await user.click(screen.getAllByText('Moderation')[0]);

    await waitFor(() => {
      // ModerationQueue renders (has its own h2)
      expect(screen.getByRole('heading', { name: /Moderation Queue/i })).toBeInTheDocument();
    });
  });
});
