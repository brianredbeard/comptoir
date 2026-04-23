import { useState, useEffect } from 'react';
import { Button, TextInput, NumberInput, Label } from '@patternfly/react-core';
import { listBudgets, setBudget, createOverride, BudgetOverride } from '../../api/admin';
import { requestJson } from '../../api/client';
import { useAlerts } from '../../contexts/AlertProvider';

interface BudgetUser {
  user_id: string;
  email: string;
  display_name: string;
  monthly_budget_usd: number | null;
  budget_reset_day: number;
  current_spend: number;
  percent_used: number;
  status: 'ok' | 'warning' | 'exceeded';
  default_cost_center?: string;
  active_override?: BudgetOverride;
}

export function BudgetManager(): React.JSX.Element {
  const { addAlert } = useAlerts();
  const [users, setUsers] = useState<BudgetUser[]>([]);
  const [loading, setLoading] = useState(true);
  const [editingUserId, setEditingUserId] = useState<string | null>(null);
  const [editBudget, setEditBudget] = useState<string>('');
  const [editCostCenter, setEditCostCenter] = useState<string>('');
  const [editResetDay, setEditResetDay] = useState<number>(1);
  const [overridingUserId, setOverridingUserId] = useState<string | null>(null);
  const [overrideAmount, setOverrideAmount] = useState<string>('');
  const [overrideExpiry, setOverrideExpiry] = useState<string>('');
  const [overrideReason, setOverrideReason] = useState<string>('');

  useEffect(() => {
    loadBudgets();
  }, []);

  const loadBudgets = async (): Promise<void> => {
    setLoading(true);
    try {
      const result = await listBudgets();
      setUsers(result.users || []);
    } catch (err) {
      console.error('Failed to load budgets:', err);
      addAlert('danger', 'Failed to load budgets');
    } finally {
      setLoading(false);
    }
  };

  const handleEdit = (userId: string, currentBudget: number | null, currentCostCenter?: string, currentResetDay?: number): void => {
    setEditingUserId(userId);
    setEditBudget(currentBudget?.toString() || '');
    setEditCostCenter(currentCostCenter || '');
    setEditResetDay(currentResetDay || 1);
  };

  const handleSave = async (userId: string, resetDay: number, clearBudget?: boolean): Promise<void> => {
    const budget = clearBudget === true ? null : (editBudget ? parseFloat(editBudget) : null);
    try {
      await setBudget(userId, budget, resetDay);
      await loadBudgets();
      setEditingUserId(null);
    } catch (err) {
      console.error('Failed to set budget:', err);
      addAlert('danger', 'Failed to set budget');
    }
  };

  const handleSaveCostCenter = async (userId: string): Promise<void> => {
    try {
      await requestJson(`/admin/users/${userId}/profile`, {
        method: 'PUT',
        body: JSON.stringify({ default_cost_center: editCostCenter.trim() }),
      });
      await loadBudgets();
      setEditingUserId(null);
    } catch (err) {
      console.error('Failed to save cost center:', err);
      addAlert('danger', 'Failed to save cost center');
    }
  };

  const handleCancel = (): void => {
    setEditingUserId(null);
    setEditBudget('');
    setEditCostCenter('');
  };

  const handleOverride = (userId: string): void => {
    setOverridingUserId(userId);
    setOverrideAmount('');
    const defaultExpiry = new Date();
    defaultExpiry.setDate(defaultExpiry.getDate() + 30);
    setOverrideExpiry(defaultExpiry.toISOString().split('T')[0]);
    setOverrideReason('');
  };

  const handleSaveOverride = async (userId: string): Promise<void> => {
    const amount = parseFloat(overrideAmount);
    if (isNaN(amount) || amount <= 0) {
      addAlert('danger', 'Override amount must be greater than 0');
      return;
    }
    if (!overrideExpiry) {
      addAlert('danger', 'Expiry date is required');
      return;
    }

    try {
      const expiryISO = new Date(overrideExpiry).toISOString();
      await createOverride(userId, amount, expiryISO, overrideReason.trim());
      await loadBudgets();
      setOverridingUserId(null);
      addAlert('success', 'Budget override created');
    } catch (err) {
      console.error('Failed to create override:', err);
      addAlert('danger', 'Failed to create override');
    }
  };

  const handleCancelOverride = (): void => {
    setOverridingUserId(null);
    setOverrideAmount('');
    setOverrideExpiry('');
    setOverrideReason('');
  };

  const getStatusColor = (status: string): 'grey' | 'orange' | 'red' => {
    if (status === 'warning') return 'orange';
    if (status === 'exceeded') return 'red';
    return 'grey';
  };

  const getStatusText = (status: string): string => {
    if (status === 'warning') return 'Warning';
    if (status === 'exceeded') return 'Exceeded';
    return 'OK';
  };

  if (loading) {
    return <div>Loading...</div>;
  }

  return (
    <div>
      <h2>User Budgets</h2>

      <table style={{ width: '100%', borderCollapse: 'collapse', marginTop: '1rem' }}>
        <thead>
          <tr style={{ borderBottom: '2px solid #d2d2d2', textAlign: 'left' }}>
            <th style={{ padding: '0.5rem' }}>User</th>
            <th style={{ padding: '0.5rem' }}>Cost Center</th>
            <th style={{ padding: '0.5rem', textAlign: 'right' }}>Monthly Budget</th>
            <th style={{ padding: '0.5rem', textAlign: 'right' }}>Current Spend</th>
            <th style={{ padding: '0.5rem', textAlign: 'right' }}>% Used</th>
            <th style={{ padding: '0.5rem' }}>Status</th>
            <th style={{ padding: '0.5rem' }}>Actions</th>
          </tr>
        </thead>
        <tbody>
          {users.map((user) => (
            <tr key={user.user_id} style={{ borderBottom: '1px solid #d2d2d2' }}>
              <td style={{ padding: '0.5rem' }}>
                <div>{user.display_name}</div>
                <div style={{ fontSize: '0.85rem', color: '#6a6e73' }}>{user.email}</div>
              </td>
              <td style={{ padding: '0.5rem' }}>
                {editingUserId === user.user_id ? (
                  <div style={{ display: 'flex', gap: '0.25rem' }}>
                    <TextInput
                      value={editCostCenter}
                      onChange={(_e, v) => setEditCostCenter(v)}
                      placeholder="ENG-2026-AI"
                      style={{ width: '140px' }}
                    />
                    <Button size="sm" variant="link" onClick={() => handleSaveCostCenter(user.user_id)}>
                      Save
                    </Button>
                  </div>
                ) : (
                  user.default_cost_center || '—'
                )}
              </td>
              <td style={{ padding: '0.5rem', textAlign: 'right' }}>
                {editingUserId === user.user_id ? (
                  <div style={{ display: 'flex', flexDirection: 'column', gap: '0.5rem', alignItems: 'flex-end' }}>
                    <TextInput
                      type="number"
                      value={editBudget}
                      onChange={(_e, v) => setEditBudget(v)}
                      placeholder="No limit"
                      step="0.01"
                      style={{ width: '120px' }}
                    />
                    <div style={{ display: 'flex', gap: '0.5rem', alignItems: 'center' }}>
                      <label htmlFor={`reset-day-${user.user_id}`} style={{ fontSize: '0.85rem', whiteSpace: 'nowrap' }}>
                        Reset Day
                      </label>
                      <NumberInput
                        id={`reset-day-${user.user_id}`}
                        value={editResetDay}
                        onMinus={() => setEditResetDay(Math.max(1, editResetDay - 1))}
                        onPlus={() => setEditResetDay(Math.min(28, editResetDay + 1))}
                        onChange={(e) => {
                          const val = parseInt((e.target as HTMLInputElement).value, 10);
                          if (!isNaN(val) && val >= 1 && val <= 28) {
                            setEditResetDay(val);
                          }
                        }}
                        min={1}
                        max={28}
                        inputName={`reset-day-${user.user_id}`}
                        inputAriaLabel="Reset Day"
                        widthChars={3}
                      />
                    </div>
                  </div>
                ) : (
                  <div>
                    {user.monthly_budget_usd ? `$${user.monthly_budget_usd.toFixed(2)}` : '—'}
                    {user.active_override && (
                      <div style={{ fontSize: '0.8rem', color: '#06c' }}>
                        Override: ${user.active_override.override_usd.toFixed(2)}
                      </div>
                    )}
                  </div>
                )}
              </td>
              <td style={{ padding: '0.5rem', textAlign: 'right' }}>
                ${user.current_spend.toFixed(2)}
              </td>
              <td style={{ padding: '0.5rem', textAlign: 'right' }}>
                {user.monthly_budget_usd ? `${(user.percent_used * 100).toFixed(1)}%` : '—'}
              </td>
              <td style={{ padding: '0.5rem' }}>
                <Label color={getStatusColor(user.status)}>
                  {getStatusText(user.status)}
                </Label>
              </td>
              <td style={{ padding: '0.5rem' }}>
                {overridingUserId === user.user_id ? (
                  <div style={{ display: 'flex', flexDirection: 'column', gap: '0.5rem' }}>
                    <TextInput
                      type="number"
                      value={overrideAmount}
                      onChange={(_e, v) => setOverrideAmount(v)}
                      placeholder="Amount (USD)"
                      step="0.01"
                      style={{ width: '120px' }}
                    />
                    <input
                      type="date"
                      value={overrideExpiry}
                      onChange={(e) => setOverrideExpiry(e.target.value)}
                      style={{ width: '120px' }}
                    />
                    <TextInput
                      value={overrideReason}
                      onChange={(_e, v) => setOverrideReason(v)}
                      placeholder="Reason"
                      style={{ width: '120px' }}
                    />
                    <div style={{ display: 'flex', gap: '0.25rem' }}>
                      <Button size="sm" onClick={() => handleSaveOverride(user.user_id)}>
                        Save
                      </Button>
                      <Button size="sm" variant="link" onClick={handleCancelOverride}>
                        Cancel
                      </Button>
                    </div>
                  </div>
                ) : editingUserId === user.user_id ? (
                  <div style={{ display: 'flex', gap: '0.25rem' }}>
                    <Button size="sm" onClick={() => handleSave(user.user_id, editResetDay)}>
                      Save
                    </Button>
                    <Button size="sm" variant="link" onClick={handleCancel}>
                      Cancel
                    </Button>
                  </div>
                ) : (
                  <div style={{ display: 'flex', gap: '0.25rem' }}>
                    <Button size="sm" variant="link" onClick={() => handleEdit(user.user_id, user.monthly_budget_usd, user.default_cost_center, user.budget_reset_day)}>
                      Edit
                    </Button>
                    <Button size="sm" variant="link" onClick={() => handleOverride(user.user_id)}>
                      Override
                    </Button>
                    {user.monthly_budget_usd && (
                      <Button size="sm" variant="link" onClick={() => handleSave(user.user_id, user.budget_reset_day, true)}>
                        Clear
                      </Button>
                    )}
                  </div>
                )}
              </td>
            </tr>
          ))}
          {users.length === 0 && (
            <tr>
              <td colSpan={7} style={{ padding: '2rem', textAlign: 'center', color: '#6a6e73' }}>
                No users found
              </td>
            </tr>
          )}
        </tbody>
      </table>
    </div>
  );
}
