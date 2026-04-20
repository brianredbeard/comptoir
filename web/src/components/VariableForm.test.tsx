import { describe, it, expect, vi } from 'vitest';
import { screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { renderWithAuth } from '../test/helpers';
import { VariableForm } from './VariableForm';
import { PromptTemplate } from '../api/prompts';

const templateWithVariables: PromptTemplate = {
  id: 'prompt-1',
  name: 'Bug Report',
  content: 'Bug in {{component}}: severity {{level}}, details: {{description}}',
  version: 1,
  variables: [
    { name: 'component', type: 'text', required: true },
    { name: 'level', type: 'select', options: ['low', 'medium', 'high', 'critical'] },
    { name: 'description', type: 'textarea' },
  ],
  is_enabled: true,
  tags: [],
  created_at: '2026-04-18T00:00:00Z',
};

describe('VariableForm', () => {
  it('renders correct input types for each variable', () => {
    renderWithAuth(
      <VariableForm
        template={templateWithVariables}
        onSubmit={vi.fn()}
        onCancel={vi.fn()}
      />
    );

    // Check for form labels
    expect(screen.getByText('component')).toBeInTheDocument();
    expect(screen.getByText('level')).toBeInTheDocument();
    expect(screen.getByText('description')).toBeInTheDocument();

    // Check that we have text inputs and a select
    const textInputs = screen.getAllByRole('textbox');
    expect(textInputs.length).toBeGreaterThanOrEqual(2); // component + description

    // Select for level
    expect(screen.getByRole('button', { name: /Select.../i })).toBeInTheDocument();
  });

  it('shows required asterisks', () => {
    renderWithAuth(
      <VariableForm
        template={templateWithVariables}
        onSubmit={vi.fn()}
        onCancel={vi.fn()}
      />
    );

    const componentLabel = screen.getByText('component').parentElement;
    expect(componentLabel?.textContent).toContain('*');
  });

  it('substitutes variables and calls onSubmit', async () => {
    const onSubmit = vi.fn();
    const user = userEvent.setup();

    renderWithAuth(
      <VariableForm
        template={templateWithVariables}
        onSubmit={onSubmit}
        onCancel={vi.fn()}
      />
    );

    const textInputs = screen.getAllByRole('textbox');
    await user.type(textInputs[0], 'LoginPage'); // component
    await user.type(textInputs[1], 'Cannot login'); // description

    await user.click(screen.getByRole('button', { name: 'Insert' }));

    expect(onSubmit).toHaveBeenCalledWith(
      expect.stringContaining('LoginPage')
    );
    expect(onSubmit).toHaveBeenCalledWith(
      expect.stringContaining('Cannot login')
    );
  });

  it('validates required fields', async () => {
    const onSubmit = vi.fn();
    const user = userEvent.setup();

    // Mock alert
    const alertSpy = vi.spyOn(window, 'alert').mockImplementation(() => {});

    renderWithAuth(
      <VariableForm
        template={templateWithVariables}
        onSubmit={onSubmit}
        onCancel={vi.fn()}
      />
    );

    // Try to submit without filling required field
    await user.click(screen.getByRole('button', { name: 'Insert' }));

    expect(alertSpy).toHaveBeenCalledWith('component is required');
    expect(onSubmit).not.toHaveBeenCalled();

    alertSpy.mockRestore();
  });

  it('leaves undefined variables unchanged', async () => {
    const templateWithUndefined: PromptTemplate = {
      ...templateWithVariables,
      content: 'Bug in {{component}}: {{undefined_var}}',
      variables: [{ name: 'component', type: 'text' }],
    };

    const onSubmit = vi.fn();
    const user = userEvent.setup();

    renderWithAuth(
      <VariableForm
        template={templateWithUndefined}
        onSubmit={onSubmit}
        onCancel={vi.fn()}
      />
    );

    const textInputs = screen.getAllByRole('textbox');
    await user.type(textInputs[0], 'LoginPage');
    await user.click(screen.getByRole('button', { name: 'Insert' }));

    expect(onSubmit).toHaveBeenCalledWith('Bug in LoginPage: {{undefined_var}}');
  });

  it('calls onCancel when cancel button clicked', async () => {
    const onCancel = vi.fn();
    const user = userEvent.setup();

    renderWithAuth(
      <VariableForm
        template={templateWithVariables}
        onSubmit={vi.fn()}
        onCancel={onCancel}
      />
    );

    await user.click(screen.getByRole('button', { name: 'Cancel' }));

    expect(onCancel).toHaveBeenCalled();
  });

  it('pre-fills default values', () => {
    const templateWithDefaults: PromptTemplate = {
      ...templateWithVariables,
      variables: [
        { name: 'component', type: 'text', default: 'DefaultComponent' },
      ],
    };

    renderWithAuth(
      <VariableForm
        template={templateWithDefaults}
        onSubmit={vi.fn()}
        onCancel={vi.fn()}
      />
    );

    const input = screen.getAllByRole('textbox')[0] as HTMLInputElement;
    expect(input.value).toBe('DefaultComponent');
  });
});
