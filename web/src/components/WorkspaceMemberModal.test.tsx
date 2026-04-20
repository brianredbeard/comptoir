import { describe, it, expect, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { renderWithAuth } from '../test/helpers';
import { WorkspaceMemberModal } from './WorkspaceMemberModal';

describe('WorkspaceMemberModal', () => {
  it('renders modal with workspace name', () => {
    renderWithAuth(
      <WorkspaceMemberModal
        isOpen={true}
        workspaceId="ws-1"
        workspaceName="Engineering"
        onClose={vi.fn()}
      />
    );

    expect(screen.getByText(/Engineering.*Members/i)).toBeInTheDocument();
  });

  it('renders member list or empty state', async () => {
    renderWithAuth(
      <WorkspaceMemberModal
        isOpen={true}
        workspaceId="ws-1"
        workspaceName="Engineering"
        onClose={vi.fn()}
      />
    );

    // Should show either members or "No members yet"
    await waitFor(() => {
      const hasMembers = screen.queryByText('alice@example.com');
      const hasEmptyState = screen.queryByText(/No members/i);
      expect(hasMembers || hasEmptyState).toBeTruthy();
    });
  });

  it('has close button', () => {
    renderWithAuth(
      <WorkspaceMemberModal
        isOpen={true}
        workspaceId="ws-1"
        workspaceName="Engineering"
        onClose={vi.fn()}
      />
    );

    const closeButtons = screen.getAllByRole('button', { name: 'Close' });
    expect(closeButtons.length).toBeGreaterThan(0);
  });
});
