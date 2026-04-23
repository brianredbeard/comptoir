import { describe, it, expect } from 'vitest';
import { render, screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { HelpTrigger } from './HelpTrigger';

describe('HelpTrigger', () => {
  it('renders with visible text label', () => {
    render(<HelpTrigger sectionId="test" description="Test help text" label="Help" />);

    expect(screen.getByText('Help')).toBeInTheDocument();
  });

  it('opens popover on click', async () => {
    const user = userEvent.setup();
    render(<HelpTrigger sectionId="test" description="Test help text" label="Help" />);

    const trigger = screen.getByText('Help');
    await user.click(trigger);

    await screen.findByText('Test help text');
  });

  it('renders without label when not provided', () => {
    const { container } = render(<HelpTrigger sectionId="test" description="Test help text" />);

    // Should still render the icon button
    expect(container.querySelector('button')).toBeInTheDocument();
  });
});
