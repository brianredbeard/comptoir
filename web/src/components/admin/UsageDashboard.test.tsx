import { render, screen } from '@testing-library/react';
import { describe, it, expect, vi } from 'vitest';
import { UsageDashboard } from './UsageDashboard';

vi.mock('../../api/usage', () => ({
  usage: {
    queryByUser: vi.fn().mockResolvedValue({ data: [] }),
    queryByWorkspace: vi.fn().mockResolvedValue({ data: [] }),
    queryByCostCenter: vi.fn().mockResolvedValue({ data: [] }),
    queryByModel: vi.fn().mockResolvedValue({ data: [] }),
    exportCSV: vi.fn().mockResolvedValue('blob:mock'),
  },
}));

describe('UsageDashboard', () => {
  it('renders without crashing', () => {
    render(<UsageDashboard />);
    expect(screen.getByText(/Usage & Costs/i)).toBeInTheDocument();
  });

  it('shows export CSV button', () => {
    render(<UsageDashboard />);
    expect(screen.getByText(/Export CSV/i)).toBeInTheDocument();
  });
});
