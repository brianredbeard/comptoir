import { describe, it, expect } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/react';
import { HelpPopover } from './HelpPopover';

describe('HelpPopover', () => {
  it('renders help icon button', () => {
    render(<HelpPopover sectionId="test-section" description="Test description" />);

    const button = screen.getByRole('button', { name: 'Help' });
    expect(button).toBeInTheDocument();
  });

  it('shows popover with description when clicked', () => {
    render(<HelpPopover sectionId="models" description="This is a test description about models." />);

    const button = screen.getByRole('button', { name: 'Help' });
    fireEvent.click(button);

    expect(screen.getByText('This is a test description about models.')).toBeInTheDocument();
  });

  it('includes Learn more link with correct href', () => {
    render(<HelpPopover sectionId="prompt-templates" description="Test description" />);

    const button = screen.getByRole('button', { name: 'Help' });
    fireEvent.click(button);

    const link = screen.getByText('Learn more');
    expect(link).toBeInTheDocument();
    expect(link).toHaveAttribute('href', '/help#prompt-templates');
  });

  it('uses correct section ID in href', () => {
    render(<HelpPopover sectionId="sharing-export" description="Test" />);

    const button = screen.getByRole('button', { name: 'Help' });
    fireEvent.click(button);

    const link = screen.getByText('Learn more');
    expect(link).toHaveAttribute('href', '/help#sharing-export');
  });
});
