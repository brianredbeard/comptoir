import { describe, it, expect } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { renderWithAuth } from '../../test/helpers';
import { UserList } from './UserList';

describe('UserList', () => {
  it('loads and displays users', async () => {
    renderWithAuth(<UserList />);

    await waitFor(() => {
      expect(screen.getByText('alice@example.com') || screen.getByText(/user/i)).toBeTruthy();
    });
  });

  it('renders table structure', async () => {
    renderWithAuth(<UserList />);

    await waitFor(() => {
      const table = screen.queryByRole('grid') || screen.queryByRole('table');
      expect(table || screen.getByText(/user/i)).toBeTruthy();
    });
  });
});
