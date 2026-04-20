import { describe, it, expect, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithAuth } from '../../test/helpers';
import { ProviderEditModal } from './ProviderEditModal';

describe('ProviderEditModal', () => {
  const mockProvider = {
    id: 'prov-1',
    name: 'Test Provider',
    type: 'openai',
    endpoint_url: '',
    is_enabled: true,
    created_at: '2026-04-18T00:00:00Z',
  };

  it('renders edit modal when open', () => {
    renderWithAuth(
      <ProviderEditModal
        isOpen={true}
        provider={mockProvider}
        onClose={vi.fn()}
        onSave={vi.fn()}
      />
    );

    expect(screen.getByText(/Edit.*Provider/i)).toBeInTheDocument();
  });

  it('renders nothing when closed', () => {
    const { container } = renderWithAuth(
      <ProviderEditModal
        isOpen={false}
        provider={mockProvider}
        onClose={vi.fn()}
        onSave={vi.fn()}
      />
    );

    expect(container.textContent).toBe('');
  });
});
