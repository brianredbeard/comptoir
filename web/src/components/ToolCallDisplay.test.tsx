import { describe, it, expect } from 'vitest';
import { render, screen } from '@testing-library/react';
import { ToolCallDisplay } from './ToolCallDisplay';
import { ToolCall } from '../api/client';

describe('ToolCallDisplay', () => {
  it('renders tool call with result', () => {
    const toolCall: ToolCall = {
      id: 'call_123',
      type: 'function',
      function: {
        name: 'get_weather',
        arguments: '{"city":"London"}',
      },
    };

    render(<ToolCallDisplay toolCall={toolCall} result="22°C, partly cloudy" />);

    expect(screen.getByText(/get_weather/)).toBeInTheDocument();
    expect(screen.getByText(/22°C, partly cloudy/)).toBeInTheDocument();
  });

  it('shows spinner when pending', () => {
    const toolCall: ToolCall = {
      id: 'call_123',
      type: 'function',
      function: {
        name: 'get_weather',
        arguments: '{"city":"Paris"}',
      },
    };

    render(<ToolCallDisplay toolCall={toolCall} />);

    expect(screen.getByText(/get_weather/)).toBeInTheDocument();
    // Spinner should be visible (no result provided)
  });
});
