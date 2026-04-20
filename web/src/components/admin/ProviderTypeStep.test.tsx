import { describe, it, expect, vi } from 'vitest';
import { renderWithAuth } from '../../test/helpers';
import { ProviderTypeStep } from './ProviderTypeStep';

describe('ProviderTypeStep', () => {
  it('renders without crashing', () => {
    const { container } = renderWithAuth(
      <ProviderTypeStep
        selected={null}
        onSelect={vi.fn()}
      />
    );

    expect(container.firstChild).toBeInTheDocument();
  });

  it('displays provider types', () => {
    const { container } = renderWithAuth(
      <ProviderTypeStep
        selected={null}
        onSelect={vi.fn()}
      />
    );

    // Should render provider type cards
    expect(container.textContent).toContain('OpenAI');
  });
});
