import { describe, it, expect, vi, beforeEach } from 'vitest';
import { screen, waitFor } from '@testing-library/react';
import { renderWithAuth } from '../../test/helpers';
import { BudgetManager } from './BudgetManager';
import * as adminApi from '../../api/admin';

vi.mock('../../api/admin');

describe('BudgetManager', () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('renders budget list with user data', async () => {
    const mockUsers = [
      { user_id: 'u1', email: 'alice@example.com', display_name: 'Alice', monthly_budget_usd: 100.0, budget_reset_day: 1, current_spend: 45.0, percent_used: 0.45, status: 'ok' },
      { user_id: 'u2', email: 'bob@example.com', display_name: 'Bob', monthly_budget_usd: null, budget_reset_day: 1, current_spend: 0, percent_used: 0, status: 'ok' },
    ];

    vi.mocked(adminApi.listBudgets).mockResolvedValue({ users: mockUsers });

    renderWithAuth(<BudgetManager />);

    await waitFor(() => {
      expect(screen.getByText('alice@example.com')).toBeInTheDocument();
      expect(screen.getByText('bob@example.com')).toBeInTheDocument();
      expect(screen.getByText('$100.00')).toBeInTheDocument();
      expect(screen.getByText('$45.00')).toBeInTheDocument();
    });
  });

  it('displays status badges correctly', async () => {
    const mockUsers = [
      { user_id: 'u1', email: 'alice@example.com', display_name: 'Alice', monthly_budget_usd: 100.0, budget_reset_day: 1, current_spend: 85.0, percent_used: 0.85, status: 'warning' },
      { user_id: 'u2', email: 'bob@example.com', display_name: 'Bob', monthly_budget_usd: 50.0, budget_reset_day: 1, current_spend: 55.0, percent_used: 1.1, status: 'exceeded' },
    ];

    vi.mocked(adminApi.listBudgets).mockResolvedValue({ users: mockUsers });

    renderWithAuth(<BudgetManager />);

    await waitFor(() => {
      expect(screen.getByText('Warning')).toBeInTheDocument();
      expect(screen.getByText('Exceeded')).toBeInTheDocument();
    });
  });

  it('renders cost center column', async () => {
    const mockUsers = [
      { user_id: 'u1', email: 'alice@example.com', display_name: 'Alice', monthly_budget_usd: 100.0, budget_reset_day: 1, current_spend: 45.0, percent_used: 0.45, status: 'ok', default_cost_center: 'ENG-2026-AI' },
    ];

    vi.mocked(adminApi.listBudgets).mockResolvedValue({ users: mockUsers });

    renderWithAuth(<BudgetManager />);

    await waitFor(() => {
      expect(screen.getByText('Cost Center')).toBeInTheDocument();
      expect(screen.getByText('ENG-2026-AI')).toBeInTheDocument();
    });
  });

  it('shows Override button for users', async () => {
    const mockUsers = [
      { user_id: 'u1', email: 'alice@example.com', display_name: 'Alice', monthly_budget_usd: 100.0, budget_reset_day: 1, current_spend: 45.0, percent_used: 0.45, status: 'ok' },
    ];

    vi.mocked(adminApi.listBudgets).mockResolvedValue({ users: mockUsers });

    renderWithAuth(<BudgetManager />);

    await waitFor(() => {
      expect(screen.getByText('Override')).toBeInTheDocument();
    });
  });

  it('shows reset day input when editing budget', async () => {
    const mockUsers = [
      { user_id: 'u1', email: 'alice@example.com', display_name: 'Alice', monthly_budget_usd: 100.0, budget_reset_day: 15, current_spend: 45.0, percent_used: 0.45, status: 'ok' },
    ];

    vi.mocked(adminApi.listBudgets).mockResolvedValue({ users: mockUsers });
    vi.mocked(adminApi.setBudget).mockResolvedValue(undefined);

    renderWithAuth(<BudgetManager />);

    // Click Edit button to enter edit mode
    await waitFor(() => expect(screen.getByText('Edit')).toBeInTheDocument());
    screen.getByText('Edit').click();

    // Should show reset day input with value 15
    await waitFor(() => {
      const input = screen.getByLabelText('Reset Day');
      expect(input).toBeInTheDocument();
      expect(input).toHaveValue(15);
    });
  });
});
