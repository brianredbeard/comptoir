import { render, screen } from '@testing-library/react';
import { describe, it, expect, beforeEach, afterEach } from 'vitest';
import { SessionExpiredModal } from './SessionExpiredModal';

describe('SessionExpiredModal', () => {
  beforeEach(() => {
    // Clear any previous listeners
    window.removeEventListener('session-expired', () => {});
  });

  afterEach(() => {
    window.removeEventListener('session-expired', () => {});
  });

  it('renders without crashing', () => {
    render(<SessionExpiredModal />);
    expect(document.body).toBeTruthy();
  });

  it('shows modal when session-expired event fires', async () => {
    render(<SessionExpiredModal />);

    // Fire the session-expired event
    window.dispatchEvent(new CustomEvent('session-expired'));

    // Modal should appear
    expect(await screen.findByText(/session has expired/i)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Sign in/i })).toBeInTheDocument();
  });
});
