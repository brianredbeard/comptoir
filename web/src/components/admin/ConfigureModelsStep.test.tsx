import { describe, it, expect, vi } from 'vitest';
import { renderWithAuth } from '../../test/helpers';
import { ConfigureModelsStep } from './ConfigureModelsStep';

describe('ConfigureModelsStep', () => {
  const mockModels: any[] = [
    { id: 'gpt-4', name: 'GPT-4', enabled: false, displayName: 'GPT-4', maxContextTokens: undefined },
    { id: 'gpt-3.5', name: 'GPT-3.5 Turbo', enabled: false, displayName: 'GPT-3.5', maxContextTokens: undefined },
  ];

  it('renders without crashing', () => {
    const { container } = renderWithAuth(
      <ConfigureModelsStep
        models={mockModels}
        defaultContextLimit={32768}
        onModelsChange={vi.fn()}
        onDefaultContextChange={vi.fn()}
        providerType="openai"
      />
    );

    expect(container.firstChild).toBeInTheDocument();
  });
});
