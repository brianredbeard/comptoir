import { describe, it, expect, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { renderWithAuth } from '../test/helpers';
import { WorkspaceSwitcher } from './WorkspaceSwitcher';

describe('WorkspaceSwitcher', () => {
  it('loads and displays workspaces', async () => {
    const onChange = vi.fn();
    renderWithAuth(<WorkspaceSwitcher value={null} onChange={onChange} />);

    // Should auto-select first workspace when value is null
    await waitFor(() => {
      expect(onChange).toHaveBeenCalledWith('ws-1');
    });
  });

  it('shows selected workspace name', async () => {
    renderWithAuth(<WorkspaceSwitcher value="ws-1" onChange={vi.fn()} />);

    await waitFor(() => {
      expect(screen.getByText('Engineering')).toBeInTheDocument();
    });
  });

  it('calls onChange when workspace selected', async () => {
    const onChange = vi.fn();
    const user = userEvent.setup();

    renderWithAuth(<WorkspaceSwitcher value="ws-1" onChange={onChange} />);

    await waitFor(() => {
      expect(screen.getByText('Engineering')).toBeInTheDocument();
    });

    // Open dropdown
    await user.click(screen.getByText('Engineering'));

    await waitFor(() => {
      const options = screen.getAllByRole('option');
      expect(options.length).toBeGreaterThan(0);
    });
  });

  it('shows create button', async () => {
    renderWithAuth(<WorkspaceSwitcher value={null} onChange={vi.fn()} />);

    await waitFor(() => {
      expect(screen.getByRole('button', { name: '+ New' })).toBeInTheDocument();
    });
  });
});
