import { describe, it, expect, vi } from 'vitest';
import { renderWithAuth } from '../../test/helpers';
import { TestConnectionStep } from './TestConnectionStep';

describe('TestConnectionStep', () => {
  it('renders without crashing', () => {
    const { container } = renderWithAuth(
      <TestConnectionStep
        providerType="openai"
        credentials={{ api_key: 'test' } as any}
        onResult={vi.fn()}
      />
    );

    expect(container.firstChild).toBeInTheDocument();
  });
});
