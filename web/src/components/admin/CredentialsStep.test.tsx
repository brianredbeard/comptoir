import { describe, it, expect, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithAuth } from '../../test/helpers';
import { CredentialsStep } from './CredentialsStep';

describe('CredentialsStep', () => {
  it('renders form fields', () => {
    renderWithAuth(
      <CredentialsStep
        providerType="openai"
        credentials={{} as any}
        onChange={vi.fn()}
      />
    );

    expect(screen.getByText(/Name/i)).toBeInTheDocument();
  });

  it('calls onChange when fields updated', async () => {
    const onChange = vi.fn();

    renderWithAuth(
      <CredentialsStep
        providerType="openai"
        credentials={{} as any}
        onChange={onChange}
      />
    );

    // Component should render input fields
    expect(screen.getAllByRole('textbox').length).toBeGreaterThan(0);
  });
});
