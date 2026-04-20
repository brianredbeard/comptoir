import { describe, it, expect, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { renderWithAuth } from '../test/helpers';
import { VariableEditor } from './VariableEditor';
import { PromptVariable } from '../api/prompts';

describe('VariableEditor', () => {
  it('renders empty state with add button', () => {
    renderWithAuth(
      <VariableEditor
        variables={[]}
        onChange={vi.fn()}
      />
    );

    expect(screen.getByRole('button', { name: 'Add Variable' })).toBeInTheDocument();
  });

  it('renders existing variables', () => {
    const variables: PromptVariable[] = [
      { name: 'title', type: 'text', required: true },
      { name: 'level', type: 'select', options: ['low', 'high'] },
    ];

    renderWithAuth(
      <VariableEditor
        variables={variables}
        onChange={vi.fn()}
      />
    );

    // Check that the variables are rendered (2 Name labels, 2 Type labels)
    const nameLabels = screen.getAllByText('Name');
    expect(nameLabels.length).toBeGreaterThanOrEqual(2);

    const allInputs = screen.getAllByRole('textbox');
    expect(allInputs.length).toBeGreaterThanOrEqual(2);
  });

  it('calls onChange when variable added', async () => {
    const onChange = vi.fn();
    const user = userEvent.setup();

    renderWithAuth(
      <VariableEditor
        variables={[]}
        onChange={onChange}
      />
    );

    await user.click(screen.getByRole('button', { name: 'Add Variable' }));

    expect(onChange).toHaveBeenCalledWith([
      { name: '', type: 'text', required: false },
    ]);
  });

  it('calls onChange when variable removed', async () => {
    const onChange = vi.fn();
    const user = userEvent.setup();
    const variables: PromptVariable[] = [
      { name: 'test', type: 'text' },
    ];

    renderWithAuth(
      <VariableEditor
        variables={variables}
        onChange={onChange}
      />
    );

    await user.click(screen.getByRole('button', { name: 'Remove variable' }));

    expect(onChange).toHaveBeenCalledWith([]);
  });

  it('renders type selector and other fields', () => {
    const variables: PromptVariable[] = [
      { name: 'test_var', type: 'text' },
    ];

    renderWithAuth(
      <VariableEditor
        variables={variables}
        onChange={vi.fn()}
      />
    );

    // Check for core field labels
    expect(screen.getByText('Name')).toBeInTheDocument();
    expect(screen.getByText('Type')).toBeInTheDocument();
    expect(screen.getByText('Required')).toBeInTheDocument();
  });
});
