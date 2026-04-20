import { describe, it, expect } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithAuth } from './helpers';
import { api } from '../api/client';

describe('Test Infrastructure Smoke Test', () => {
  it('renders a component with mocked auth context', () => {
    function TestComponent() {
      return <div>Hello from test</div>;
    }

    renderWithAuth(<TestComponent />);
    expect(screen.getByText('Hello from test')).toBeInTheDocument();
  });

  it('MSW intercepts API calls', async () => {
    const user = await api.getMe();

    expect(user).toEqual({
      id: '123e4567-e89b-12d3-a456-426614174000',
      email: 'alice@example.com',
      display_name: 'Alice Engineer',
      groups: ['engineering'],
    });
  });

  it('crypto.randomUUID works in jsdom', () => {
    const uuid = crypto.randomUUID();
    expect(uuid).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i);
  });

  it('RTL queries work with PatternFly components', () => {
    function TestButton() {
      return <button aria-label="Test action">Click me</button>;
    }

    renderWithAuth(<TestButton />);
    expect(screen.getByRole('button', { name: 'Test action' })).toBeInTheDocument();
  });
});
