import { describe, it, expect } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { server } from '../test/mocks/server';
import { AuthProvider, useAuth } from './AuthProvider';

function TestComponent() {
  const { user, loading } = useAuth();

  if (loading) return <div>Loading...</div>;
  if (!user) return <div>Not authenticated</div>;
  return <div>Authenticated as {user.email}</div>;
}

describe('AuthProvider', () => {
  it('shows loading state initially', () => {
    render(
      <AuthProvider>
        <TestComponent />
      </AuthProvider>
    );

    expect(screen.getByText('Loading...')).toBeInTheDocument();
  });

  it('loads authenticated user', async () => {
    render(
      <AuthProvider>
        <TestComponent />
      </AuthProvider>
    );

    await waitFor(() => {
      expect(screen.getByText('Authenticated as alice@example.com')).toBeInTheDocument();
    });
  });

  it('handles unauthenticated state', async () => {
    server.use(
      http.get('/api/v1/auth/me', () => {
        return HttpResponse.json(
          { error: { code: 'UNAUTHORIZED', message: 'Not authenticated' } },
          { status: 401 }
        );
      })
    );

    render(
      <AuthProvider>
        <TestComponent />
      </AuthProvider>
    );

    await waitFor(() => {
      expect(screen.getByText('Not authenticated')).toBeInTheDocument();
    });
  });

  it('logout redirects to logout endpoint', () => {
    delete (window as any).location;
    window.location = { href: '' } as any;

    function LogoutButton() {
      const { logout } = useAuth();
      return <button onClick={logout}>Logout</button>;
    }

    render(
      <AuthProvider>
        <LogoutButton />
      </AuthProvider>
    );

    const button = screen.getByRole('button', { name: 'Logout' });
    button.click();

    expect(window.location.href).toBe('/api/v1/auth/logout');
  });
});
