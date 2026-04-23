import { describe, it, expect } from 'vitest';
import { render, screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { PromptTestPanel } from './PromptTestPanel';
import { PromptTemplate } from '../api/prompts';

const templateWithVars: PromptTemplate = {
  id: 'p1',
  name: 'Code Review',
  command: 'review',
  content: 'Review the following {{language}} code:\n\n{{code}}',
  version: 1,
  variables: [
    { name: 'language', type: 'text', required: true },
    { name: 'code', type: 'textarea', required: true },
  ],
  is_enabled: true,
  tags: [],
  created_at: '2026-04-22T00:00:00Z',
};

const templateNoVars: PromptTemplate = {
  id: 'p2',
  name: 'Simple',
  command: 'simple',
  content: 'You are a helpful assistant.',
  version: 1,
  variables: [],
  is_enabled: true,
  tags: [],
  created_at: '2026-04-22T00:00:00Z',
};

describe('PromptTestPanel', () => {
  it('renders variable inputs for each variable', () => {
    render(<PromptTestPanel template={templateWithVars} onClose={() => {}} />);

    expect(screen.getByLabelText('language')).toBeInTheDocument();
    expect(screen.getByLabelText('code')).toBeInTheDocument();
  });

  it('shows live preview with substituted variables', async () => {
    const user = userEvent.setup();
    render(<PromptTestPanel template={templateWithVars} onClose={() => {}} />);

    const langInput = screen.getByLabelText('language');
    await user.type(langInput, 'TypeScript');

    expect(screen.getByText(/Review the following TypeScript code/)).toBeInTheDocument();
  });

  it('shows warning for missing required variables', () => {
    render(<PromptTestPanel template={templateWithVars} onClose={() => {}} />);

    // Required variables with no value should show warning
    expect(screen.getByText(/language.*required/i)).toBeInTheDocument();
  });

  it('shows raw content for template with no variables', () => {
    render(<PromptTestPanel template={templateNoVars} onClose={() => {}} />);

    expect(screen.getByText('You are a helpful assistant.')).toBeInTheDocument();
  });

  it('shows character count', () => {
    render(<PromptTestPanel template={templateNoVars} onClose={() => {}} />);

    // "You are a helpful assistant." is 28 chars
    expect(screen.getByText(/28 characters/i)).toBeInTheDocument();
  });

  it('has a close button', () => {
    render(<PromptTestPanel template={templateNoVars} onClose={() => {}} />);

    expect(screen.getByRole('button', { name: /close/i })).toBeInTheDocument();
  });
});
