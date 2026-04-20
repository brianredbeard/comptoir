import { describe, it, expect } from 'vitest';
import { screen } from '@testing-library/react';
import { render } from '@testing-library/react';
import { LoginPage } from './LoginPage';

describe('LoginPage', () => {
  it('renders sign-in button', () => {
    render(<LoginPage />);

    expect(screen.getByRole('button', { name: 'Sign in with Keycloak' })).toBeInTheDocument();
  });

  it('displays platform heading', () => {
    render(<LoginPage />);

    expect(screen.getByRole('heading', { name: 'Chat Platform' })).toBeInTheDocument();
  });

  it('displays tagline', () => {
    render(<LoginPage />);

    expect(screen.getByText(/Enterprise AI chat powered by Red Hat/i)).toBeInTheDocument();
  });
});
