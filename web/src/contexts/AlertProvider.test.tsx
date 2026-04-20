import { render, screen, waitFor } from '@testing-library/react';
import { describe, it, expect } from 'vitest';
import { AlertProvider, useAlerts } from './AlertProvider';

function TestComponent() {
  const { addAlert } = useAlerts();
  return (
    <button onClick={() => addAlert('danger', 'Test error')}>
      Trigger Alert
    </button>
  );
}

describe('AlertProvider', () => {
  it('provides addAlert function', () => {
    render(
      <AlertProvider>
        <TestComponent />
      </AlertProvider>
    );
    expect(screen.getByText('Trigger Alert')).toBeInTheDocument();
  });

  it('shows alert when addAlert is called', async () => {
    render(
      <AlertProvider>
        <TestComponent />
      </AlertProvider>
    );

    screen.getByText('Trigger Alert').click();

    await waitFor(() => {
      expect(screen.getByText('Test error')).toBeInTheDocument();
    });
  });
});
