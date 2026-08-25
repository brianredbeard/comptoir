package usage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestCalculateBudgetPeriod(t *testing.T) {
	tests := []struct {
		name      string
		now       time.Time
		resetDay  int
		wantStart time.Time
		wantEnd   time.Time
	}{
		{
			name:      "Mid-month with reset day 1",
			now:       time.Date(2026, 4, 19, 12, 0, 0, 0, time.UTC),
			resetDay:  1,
			wantStart: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC),
			wantEnd:   time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			name:      "On reset day",
			now:       time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC),
			resetDay:  1,
			wantStart: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC),
			wantEnd:   time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			name:      "Before reset day",
			now:       time.Date(2026, 4, 10, 12, 0, 0, 0, time.UTC),
			resetDay:  15,
			wantStart: time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC),
			wantEnd:   time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC),
		},
		{
			name:      "After reset day",
			now:       time.Date(2026, 4, 20, 12, 0, 0, 0, time.UTC),
			resetDay:  15,
			wantStart: time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC),
			wantEnd:   time.Date(2026, 5, 15, 0, 0, 0, 0, time.UTC),
		},
		{
			name:      "January before reset day - should use previous December",
			now:       time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC),
			resetDay:  15,
			wantStart: time.Date(2025, 12, 15, 0, 0, 0, 0, time.UTC),
			wantEnd:   time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start, end := CalculateBudgetPeriod(tt.now, tt.resetDay)
			assert.Equal(t, tt.wantStart, start)
			assert.Equal(t, tt.wantEnd, end)
		})
	}
}

func TestCheckBudget(t *testing.T) {
	tests := []struct {
		name          string
		spent         float64
		budget        *float64
		wantStatus    BudgetStatus
		wantThreshold float64
	}{
		{
			name:          "No budget set - always OK",
			spent:         100.0,
			budget:        nil,
			wantStatus:    BudgetOK,
			wantThreshold: 0,
		},
		{
			name:          "Under 80% - OK",
			spent:         7.5,
			budget:        floatPtr(10.0),
			wantStatus:    BudgetOK,
			wantThreshold: 0.75,
		},
		{
			name:          "At 80% - WARNING",
			spent:         8.0,
			budget:        floatPtr(10.0),
			wantStatus:    BudgetWarning,
			wantThreshold: 0.80,
		},
		{
			name:          "At 95% - WARNING",
			spent:         9.5,
			budget:        floatPtr(10.0),
			wantStatus:    BudgetWarning,
			wantThreshold: 0.95,
		},
		{
			name:          "At 100% - EXCEEDED",
			spent:         10.0,
			budget:        floatPtr(10.0),
			wantStatus:    BudgetExceeded,
			wantThreshold: 1.0,
		},
		{
			name:          "Over 100% - EXCEEDED",
			spent:         12.0,
			budget:        floatPtr(10.0),
			wantStatus:    BudgetExceeded,
			wantThreshold: 1.2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, threshold := CheckBudget(tt.spent, tt.budget)
			assert.Equal(t, tt.wantStatus, status)
			assert.InDelta(t, tt.wantThreshold, threshold, 0.001)
		})
	}
}

func floatPtr(v float64) *float64 {
	return &v
}
