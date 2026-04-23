import { describe, it, expect, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithAuth } from '../test/helpers';
import { UserSettingsPopover } from './UserSettingsPopover';

describe('UserSettingsPopover', () => {
  it('renders cost center input when open', () => {
    renderWithAuth(
      <UserSettingsPopover isOpen={true} onClose={vi.fn()} />
    );

    expect(screen.getByLabelText(/Default Cost Center/i)).toBeInTheDocument();
  });

  it('has save button', () => {
    renderWithAuth(
      <UserSettingsPopover isOpen={true} onClose={vi.fn()} />
    );

    expect(screen.getByRole('button', { name: /Save/i })).toBeInTheDocument();
  });
});
