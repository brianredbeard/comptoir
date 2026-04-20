import { describe, it, expect } from 'vitest';
import { screen } from '@testing-library/react';
import { renderWithAuth } from '../test/helpers';
import { StreamingMessage } from './StreamingMessage';

describe('StreamingMessage', () => {
  it('renders nothing when no content and not streaming', () => {
    const { container } = renderWithAuth(
      <StreamingMessage content="" isStreaming={false} />
    );

    expect(container.firstChild).toBeNull();
  });

  it('renders spinner when streaming with no content', () => {
    renderWithAuth(<StreamingMessage content="" isStreaming={true} />);

    expect(screen.getByText('AI')).toBeInTheDocument();
    // PatternFly Spinner has specific ARIA attributes
    expect(document.querySelector('.pf-v6-c-spinner')).toBeInTheDocument();
  });

  it('renders markdown content', () => {
    renderWithAuth(
      <StreamingMessage content="**Bold text** and `code`" isStreaming={false} />
    );

    expect(screen.getByText('AI')).toBeInTheDocument();
    expect(screen.getByText('Bold text')).toBeInTheDocument();
    expect(screen.getByText('code')).toBeInTheDocument();
  });

  it('shows blinking cursor when streaming with content', () => {
    const { container } = renderWithAuth(
      <StreamingMessage content="Partial response" isStreaming={true} />
    );

    expect(screen.getByText('Partial response')).toBeInTheDocument();
    // Check for blinking cursor span
    const cursor = container.querySelector('span[style*="animation"]');
    expect(cursor).toBeInTheDocument();
    expect(cursor?.textContent).toBe('|');
  });

  it('does not show cursor when not streaming', () => {
    const { container } = renderWithAuth(
      <StreamingMessage content="Complete response" isStreaming={false} />
    );

    expect(screen.getByText('Complete response')).toBeInTheDocument();
    const cursor = container.querySelector('span[style*="animation"]');
    expect(cursor).not.toBeInTheDocument();
  });
});
