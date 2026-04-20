import { describe, it, expect, vi, beforeEach } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { renderWithAuth } from '../../test/helpers';
import { ModerationQueue } from './ModerationQueue';
import * as adminApi from '../../api/admin';

vi.mock('../../api/admin', () => ({
  listFlags: vi.fn(),
  resolveFlag: vi.fn(),
}));

describe('ModerationQueue', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    (adminApi.listFlags as any).mockResolvedValue({ flags: [] });
  });

  it('renders moderation queue heading', async () => {
    renderWithAuth(<ModerationQueue />);

    await waitFor(() => {
      expect(screen.getByText('Moderation Queue')).toBeInTheDocument();
    });
  });
});
