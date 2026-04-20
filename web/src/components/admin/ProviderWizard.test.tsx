import { describe, it, expect, vi } from 'vitest';
import { renderWithAuth } from '../../test/helpers';
import { ProviderWizard } from './ProviderWizard';

describe('ProviderWizard', () => {
  it('renders without crashing when open', () => {
    const { container } = renderWithAuth(
      <ProviderWizard
        isOpen={true}
        onClose={vi.fn()}
        onSave={vi.fn()}
      />
    );

    expect(container).toBeInTheDocument();
  });

  it('renders nothing when closed', () => {
    const { container } = renderWithAuth(
      <ProviderWizard
        isOpen={false}
        onClose={vi.fn()}
        onSave={vi.fn()}
      />
    );

    // Modal should not render content when closed
    expect(container.textContent).toBe('');
  });
});
