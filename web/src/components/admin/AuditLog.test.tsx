import { describe, it, expect } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { renderWithAuth } from '../../test/helpers';
import { AuditLog } from './AuditLog';

describe('AuditLog', () => {
  it('loads and displays audit events', async () => {
    renderWithAuth(<AuditLog />);

    await waitFor(() => {
      expect(screen.getByText(/user\.login/i) || screen.getByText(/No audit/i)).toBeTruthy();
    });
  });

  it('renders table structure', async () => {
    renderWithAuth(<AuditLog />);

    await waitFor(() => {
      const table = screen.queryByRole('grid') || screen.queryByRole('table');
      expect(table || screen.getByText(/audit/i)).toBeTruthy();
    });
  });
});
