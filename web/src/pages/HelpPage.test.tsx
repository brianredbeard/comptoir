import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen } from '@testing-library/react';
import { HelpPage } from './HelpPage';

// Mock useAuth hook
vi.mock('../auth/AuthProvider', () => ({
  useAuth: vi.fn(),
}));

import { useAuth } from '../auth/AuthProvider';
const mockedUseAuth = vi.mocked(useAuth);

describe('HelpPage', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('renders page title', () => {
    mockedUseAuth.mockReturnValue({
      user: { id: '1', email: 'test@example.com', display_name: 'Test', groups: [] },
      loading: false,
      logout: vi.fn(),
    });

    render(<HelpPage />);

    expect(screen.getByText('Help & Documentation')).toBeInTheDocument();
  });

  it('renders core sections for regular user', () => {
    mockedUseAuth.mockReturnValue({
      user: { id: '1', email: 'test@example.com', display_name: 'Test', groups: [] },
      loading: false,
      logout: vi.fn(),
    });

    const { container } = render(<HelpPage />);

    // Check for section Cards by ID
    expect(container.querySelector('#getting-started')).toBeInTheDocument();
    expect(container.querySelector('#conversations')).toBeInTheDocument();
    expect(container.querySelector('#models')).toBeInTheDocument();
  });

  it('hides admin content for non-admin user', () => {
    mockedUseAuth.mockReturnValue({
      user: { id: '1', email: 'test@example.com', display_name: 'Test', groups: ['engineering'] },
      loading: false,
      logout: vi.fn(),
    });

    const { container } = render(<HelpPage />);

    const adminCard = container.querySelector('#administration');
    expect(adminCard).not.toBeInTheDocument();
  });

  it('shows admin content for admin user', () => {
    mockedUseAuth.mockReturnValue({
      user: { id: '1', email: 'admin@example.com', display_name: 'Admin', groups: ['platform-admins'], platform_admin: true },
      loading: false,
      logout: vi.fn(),
    });

    const { container } = render(<HelpPage />);

    const adminCard = container.querySelector('#administration');
    expect(adminCard).toBeInTheDocument();
  });

  // TM-004 decoupling: admin content follows the ReBAC-derived platform_admin
  // flag, NOT Keycloak group membership.
  it('hides admin content for a platform-admins group member without platform_admin', () => {
    mockedUseAuth.mockReturnValue({
      user: { id: '1', email: 'x@example.com', display_name: 'X', groups: ['platform-admins'], platform_admin: false },
      loading: false,
      logout: vi.fn(),
    });

    const { container } = render(<HelpPage />);

    expect(container.querySelector('#administration')).not.toBeInTheDocument();
  });

  it('shows admin content for platform_admin without the platform-admins group', () => {
    mockedUseAuth.mockReturnValue({
      user: { id: '1', email: 'x@example.com', display_name: 'X', groups: ['engineering'], platform_admin: true },
      loading: false,
      logout: vi.fn(),
    });

    const { container } = render(<HelpPage />);

    expect(container.querySelector('#administration')).toBeInTheDocument();
  });

  it('renders FAQ section', () => {
    mockedUseAuth.mockReturnValue({
      user: { id: '1', email: 'test@example.com', display_name: 'Test', groups: [] },
      loading: false,
      logout: vi.fn(),
    });

    render(<HelpPage />);

    expect(screen.getByText('Frequently Asked Questions')).toBeInTheDocument();
  });
});
