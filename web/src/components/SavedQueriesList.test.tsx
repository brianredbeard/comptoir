import { describe, it, expect, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { renderWithAuth } from '../test/helpers';
import { SavedQueriesList } from './SavedQueriesList';

vi.mock('../api/client', () => ({
  api: {
    listSavedQueries: vi.fn().mockResolvedValue({
      queries: [
        { id: '1', name: 'Code Review', content: 'Review this code', is_pinned: true, created_at: '2024-01-01' },
      ],
    }),
    deleteSavedQuery: vi.fn(),
  },
}));

describe('SavedQueriesList', () => {
  it('renders saved queries', async () => {
    renderWithAuth(<SavedQueriesList onSelectQuery={() => {}} />);

    await waitFor(() => {
      expect(screen.getByText('Code Review')).toBeInTheDocument();
    });
  });
});
