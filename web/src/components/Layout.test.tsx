import { describe, it, expect, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithAuth, mockUser, mockAdminUser } from '../test/helpers';
import { Layout } from './Layout';

const mockUseAuth = vi.fn();

vi.mock('../auth/AuthProvider', () => ({
  useAuth: () => mockUseAuth(),
}));

describe('Layout', () => {
  it('renders navigation links', () => {
    mockUseAuth.mockReturnValue({
      user: mockUser,
      loading: false,
      logout: vi.fn(),
    });

    renderWithAuth(<Layout><div>Content</div></Layout>);

    expect(screen.getByRole('link', { name: 'Chat' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Documents' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Prompts' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Tokens' })).toBeInTheDocument();
  });

  it('shows admin link for platform-admins', () => {
    mockUseAuth.mockReturnValue({
      user: mockAdminUser,
      loading: false,
      logout: vi.fn(),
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

    renderWithAuth(<Layout><div>Content</div></Layout>);

    expect(screen.queryByRole('link', { name: 'Admin' })).not.toBeInTheDocument();
  });

  it('displays user name', () => {
    mockUseAuth.mockReturnValue({
      user: mockUser,
      loading: false,
      logout: vi.fn(),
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

    renderWithAuth(<Layout><div>Main only</div></Layout>);

    expect(screen.getByText('Main only')).toBeInTheDocument();
  });

  it('renders sign out button', () => {
    mockUseAuth.mockReturnValue({
      user: mockUser,
      loading: false,
      logout: vi.fn(),
    });

    renderWithAuth(<Layout><div>Content</div></Layout>);

    expect(screen.getByRole('button', { name: 'Sign out' })).toBeInTheDocument();
  });
});
