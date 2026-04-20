import { describe, it, expect, vi } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { renderWithAuth } from '../test/helpers';
import { ModelPicker } from './ModelPicker';

describe('ModelPicker', () => {
  it('fetches and displays models', async () => {
    renderWithAuth(<ModelPicker value="default" onChange={vi.fn()} />);

    await waitFor(() => {
      expect(screen.getByText('Default Model')).toBeInTheDocument();
    });
  });

  it('shows selected model name', async () => {
    renderWithAuth(<ModelPicker value="gpt-4" onChange={vi.fn()} />);

    await waitFor(() => {
      expect(screen.getByText('GPT-4')).toBeInTheDocument();
    });
  });

  it('shows fallback when model not found', async () => {
    renderWithAuth(<ModelPicker value="unknown" onChange={vi.fn()} />);

    await waitFor(() => {
      expect(screen.getByText('unknown')).toBeInTheDocument();
    });
  });

  it('shows empty state when no models', async () => {
    renderWithAuth(<ModelPicker value="" onChange={vi.fn()} />);

    await waitFor(() => {
      expect(screen.getByText('Select model')).toBeInTheDocument();
    });
  });

  it('calls onChange when model selected', async () => {
    const onChange = vi.fn();

    renderWithAuth(<ModelPicker value="default" onChange={onChange} />);

    await waitFor(() => {
      expect(screen.getByText('Default Model')).toBeInTheDocument();
    });

    // Open the select
    screen.getByText('Default Model').click();

    await waitFor(() => {
      expect(screen.getByText('GPT-4')).toBeInTheDocument();
    });

    // Select GPT-4
    screen.getByText('GPT-4').click();

    expect(onChange).toHaveBeenCalledWith('gpt-4');
  });
});
