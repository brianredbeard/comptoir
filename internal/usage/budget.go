package usage

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// BudgetStatus represents budget enforcement state
type BudgetStatus int

const (
	BudgetOK BudgetStatus = iota
	BudgetWarning
	BudgetExceeded
)

// BudgetInfo contains user budget configuration
type BudgetInfo struct {
	MonthlyBudgetUSD *float64
	BudgetResetDay   int
	CurrentSpend     float64
}

// GetMonthlySpend returns total USD spent in current budget period
func (s *Store) GetMonthlySpend(ctx context.Context, userID uuid.UUID, resetDay int) (float64, error) {
	start, _ := CalculateBudgetPeriod(time.Now(), resetDay)

	var spend float64
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(cost_usd), 0) FROM token_usage
		WHERE user_id = $1 AND created_at >= $2
	`, userID, start).Scan(&spend)
	if err != nil {
		return 0, fmt.Errorf("get monthly spend: %w", err)
	}
	return spend, nil
}

// GetUserBudget fetches user budget configuration and current spend.
// Returns budget limit, reset day, and current period spend.
func (s *Store) GetUserBudget(ctx context.Context, userID uuid.UUID) (budget *float64, resetDay int, currentSpend float64, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT monthly_budget_usd, budget_reset_day FROM users WHERE id = $1
	`, userID).Scan(&budget, &resetDay)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("get user budget: %w", err)
	}

	currentSpend, err = s.GetMonthlySpend(ctx, userID, resetDay)
	if err != nil {
		return nil, 0, 0, err
	}

	return budget, resetDay, currentSpend, nil
}

// CalculateBudgetPeriod returns the start and end times for the current budget period
func CalculateBudgetPeriod(now time.Time, resetDay int) (start, end time.Time) {
	year, month, day := now.Date()
	loc := now.Location()

	if day < resetDay {
		// Current period started last month
		start = time.Date(year, month, resetDay, 0, 0, 0, 0, loc).AddDate(0, -1, 0)
		end = time.Date(year, month, resetDay, 0, 0, 0, 0, loc)
	} else {
		// Current period started this month
		start = time.Date(year, month, resetDay, 0, 0, 0, 0, loc)
		end = time.Date(year, month, resetDay, 0, 0, 0, 0, loc).AddDate(0, 1, 0)
	}
	return start, end
}

// CheckBudget determines budget status and usage percentage
func CheckBudget(spent float64, budget *float64) (status BudgetStatus, threshold float64) {
	if budget == nil || *budget <= 0 {
		return BudgetOK, 0
	}

	threshold = spent / *budget

	if threshold >= 1.0 {
		return BudgetExceeded, threshold
	}
	if threshold >= 0.8 {
		return BudgetWarning, threshold
	}
	return BudgetOK, threshold
}
