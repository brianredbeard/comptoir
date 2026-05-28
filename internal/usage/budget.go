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
// Deprecated: Use CalculateBudgetPeriodTyped for multi-scope budgets with configurable period types.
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

// CalculateBudgetPeriodTyped returns the start and end times for the current budget period
// with configurable period type (daily, weekly, monthly). All periods use UTC to avoid DST edge cases.
func CalculateBudgetPeriodTyped(now time.Time, periodType string, resetDay int) (start, end time.Time) {
	// Convert to UTC for all period calculations
	nowUTC := now.UTC()
	year, month, day := nowUTC.Date()

	switch periodType {
	case "daily":
		// Period starts at midnight UTC today
		start = time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
		end = start.AddDate(0, 0, 1)
		return start, end

	case "weekly":
		// Period starts on reset_day (1=Monday..7=Sunday) of the current week
		currentWeekday := int(nowUTC.Weekday())
		if currentWeekday == 0 {
			currentWeekday = 7 // Sunday = 7 (Go's time.Weekday uses 0=Sunday, we use 1=Mon..7=Sun)
		}

		// Days since last reset_day
		daysSinceReset := (currentWeekday - resetDay + 7) % 7
		if currentWeekday == resetDay {
			daysSinceReset = 0 // Today is the reset day
		}

		start = time.Date(year, month, day, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -daysSinceReset)
		end = start.AddDate(0, 0, 7)
		return start, end

	case "monthly":
		// Monthly period logic: same as CalculateBudgetPeriod but in UTC
		if day < resetDay {
			// Current period started last month
			start = time.Date(year, month, resetDay, 0, 0, 0, 0, time.UTC).AddDate(0, -1, 0)
			end = time.Date(year, month, resetDay, 0, 0, 0, 0, time.UTC)
		} else {
			// Current period started this month
			start = time.Date(year, month, resetDay, 0, 0, 0, 0, time.UTC)
			end = time.Date(year, month, resetDay, 0, 0, 0, 0, time.UTC).AddDate(0, 1, 0)
		}
		return start, end

	default:
		// Fallback: daily
		start = time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
		end = start.AddDate(0, 0, 1)
		return start, end
	}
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
