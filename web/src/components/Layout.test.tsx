import { describe, it, expect, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithAuth, mockUser, mockAdminUser } from '../test/helpers';
import { Layout } from './Layout';

const mockUseAuth = vi.fn();
const mockUseCapabilities = vi.fn();

vi.mock('../auth/AuthProvider', () => ({
  useAuth: () => mockUseAuth(),
}));

vi.mock('../contexts/CapabilitiesProvider', () => ({
  useCapabilities: () => mockUseCapabilities(),
}));

describe('Layout', () => {
  it('renders navigation links in STANDARD mode', () => {
    mockUseAuth.mockReturnValue({
      user: mockUser,
      loading: false,
      logout: vi.fn(),
    });

    mockUseCapabilities.mockReturnValue({
      capabilities: { Documents: true, Admin: true, Collaboration: true },
      loading: false,
    });

    renderWithAuth(<Layout><div>Content</div></Layout>);

    expect(screen.getByRole('link', { name: 'Chat' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Documents' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Prompts' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Tokens' })).toBeInTheDocument();
  });

  it('shows admin link for platform-admins in STANDARD mode', () => {
    mockUseAuth.mockReturnValue({
      user: mockAdminUser,
      loading: false,
      logout: vi.fn(),
    });

    mockUseCapabilities.mockReturnValue({
      capabilities: { Documents: true, Admin: true, Collaboration: true },
      loading: false,
    });

    renderWithAuth(<Layout><div>Content</div></Layout>);

    expect(screen.getByRole('link', { name: 'Admin' })).toBeInTheDocument();
  });

  it('hides admin link for non-admins', () => {
    mockUseAuth.mockReturnValue({
      user: mockUser,
      loading: false,
      logout: vi.fn(),
    });

    mockUseCapabilities.mockReturnValue({
      capabilities: { Documents: true, Admin: true, Collaboration: true },
      loading: false,
    });

    renderWithAuth(<Layout><div>Content</div></Layout>);

    expect(screen.queryByRole('link', { name: 'Admin' })).not.toBeInTheDocument();
  });

  it('hides documents link in LOCAL mode', () => {
    mockUseAuth.mockReturnValue({
      user: mockUser,
      loading: false,
      logout: vi.fn(),
    });

    mockUseCapabilities.mockReturnValue({
      capabilities: { Documents: false, Admin: false, Collaboration: false },
      loading: false,
    });

    renderWithAuth(<Layout><div>Content</div></Layout>);

    expect(screen.getByRole('link', { name: 'Chat' })).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Documents' })).not.toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Admin' })).not.toBeInTheDocument();
  });

  it('displays user name', () => {
    mockUseAuth.mockReturnValue({
      user: mockUser,
      loading: false,
      logout: vi.fn(),
    });

    mockUseCapabilities.mockReturnValue({
      capabilities: { Collaboration: true } as any,
      loading: false,
    });

    renderWithAuth(<Layout><div>Content</div></Layout>);

    expect(screen.getByText('Alice Engineer')).toBeInTheDocument();
  });

  it('renders sidebar when provided', () => {
    mockUseAuth.mockReturnValue({
      user: mockUser,
      loading: false,
      logout: vi.fn(),
    });

    mockUseCapabilities.mockReturnValue({
      capabilities: { Collaboration: true } as any,
      loading: false,
    });

    renderWithAuth(
      <Layout sidebar={<div>Sidebar content</div>}>
        <div>Main content</div>
      </Layout>
    );

    expect(screen.getByText('Sidebar content')).toBeInTheDocument();
    expect(screen.getByText('Main content')).toBeInTheDocument();
  });

  it('renders without sidebar', () => {
    mockUseAuth.mockReturnValue({
      user: mockUser,
      loading: false,
      logout: vi.fn(),
    });

    mockUseCapabilities.mockReturnValue({
      capabilities: { Collaboration: true } as any,
      loading: false,
    });

    renderWithAuth(<Layout><div>Main only</div></Layout>);

    expect(screen.getByText('Main only')).toBeInTheDocument();
  });

  it('renders sign out button', () => {
    mockUseAuth.mockReturnValue({
      user: mockUser,
      loading: false,
      logout: vi.fn(),
    });

    mockUseCapabilities.mockReturnValue({
      capabilities: { Collaboration: true } as any,
      loading: false,
    });

    renderWithAuth(<Layout><div>Content</div></Layout>);

    expect(screen.getByRole('button', { name: 'Sign out' })).toBeInTheDocument();
  });
});
