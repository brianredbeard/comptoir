package usage

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func budgetConfigRow() *pgxmock.Rows {
	return pgxmock.NewRows([]string{
		"id", "scope_type", "scope_id", "period_type", "limit_usd", "reset_day",
		"over_budget_behavior", "enabled", "created_at", "updated_at",
	})
}

func TestStore_GetBudget_Found(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	scopeID := uuid.New()
	budgetID := uuid.New()
	now := time.Now()

	mock.ExpectQuery("SELECT (.+) FROM budgets").
		WithArgs("workspace", scopeID).
		WillReturnRows(budgetConfigRow().
			AddRow(budgetID, "workspace", scopeID, "monthly", 250.0, 1, "warn", true, now, now))

	got, err := store.GetBudget(context.Background(), "workspace", scopeID)
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, budgetID, got.ID)
	assert.Equal(t, "monthly", got.PeriodType)
	assert.Equal(t, 250.0, got.LimitUSD)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetBudget_NotFoundReturnsNil(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	scopeID := uuid.New()

	mock.ExpectQuery("SELECT (.+) FROM budgets").
		WithArgs("user", scopeID).
		WillReturnError(pgx.ErrNoRows)

	got, err := store.GetBudget(context.Background(), "user", scopeID)
	require.NoError(t, err)
	assert.Nil(t, got)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetBudget_QueryError(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	scopeID := uuid.New()

	mock.ExpectQuery("SELECT (.+) FROM budgets").
		WithArgs("user", scopeID).
		WillReturnError(errors.New("conn reset"))

	got, err := store.GetBudget(context.Background(), "user", scopeID)
	require.Error(t, err)
	assert.Nil(t, got)
	assert.Contains(t, err.Error(), "get budget")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetBudgetsForRequest_Empty(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	// No scopes → no query is issued, empty map returned.
	got, err := store.GetBudgetsForRequest(context.Background(), nil)
	require.NoError(t, err)
	assert.Empty(t, got)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetBudgetsForRequest_MapsByKey(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	wsID := uuid.New()
	userID := uuid.New()
	now := time.Now()

	scopes := []ScopeKey{
		{ScopeType: "workspace", ScopeID: wsID},
		{ScopeType: "user", ScopeID: userID},
	}

	mock.ExpectQuery("SELECT (.+) FROM budgets").
		WithArgs([]string{"workspace", "user"}, []uuid.UUID{wsID, userID}).
		WillReturnRows(budgetConfigRow().
			AddRow(uuid.New(), "workspace", wsID, "monthly", 100.0, 1, "fail", true, now, now).
			AddRow(uuid.New(), "user", userID, "daily", 5.0, 0, "warn", true, now, now))

	got, err := store.GetBudgetsForRequest(context.Background(), scopes)
	require.NoError(t, err)
	require.Len(t, got, 2)

	wsKey := "workspace:" + wsID.String()
	userKey := "user:" + userID.String()
	require.Contains(t, got, wsKey)
	require.Contains(t, got, userKey)
	assert.Equal(t, 100.0, got[wsKey].LimitUSD)
	assert.Equal(t, "daily", got[userKey].PeriodType)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetBudgetsForRequest_QueryError(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	scopes := []ScopeKey{{ScopeType: "user", ScopeID: uuid.New()}}

	mock.ExpectQuery("SELECT (.+) FROM budgets").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnError(errors.New("timeout"))

	got, err := store.GetBudgetsForRequest(context.Background(), scopes)
	require.Error(t, err)
	assert.Nil(t, got)
	assert.Contains(t, err.Error(), "get budgets for request")
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestStore_GetScopeSpend_QueryPerScope verifies each valid scope type routes to
// the correct WHERE clause (the switch/allowlist) and returns the summed spend.
func TestStore_GetScopeSpend_QueryPerScope(t *testing.T) {
	cases := []struct {
		scopeType string
		wantWhere string // regexp fragment unique to that scope's query
	}{
		{"user", "user_id = \\$1 AND actor_principal_type = 'user'"},
		{"workspace", "workspace_id = \\$1"},
		{"service_account", "actor_principal_type = 'service_account' AND actor_principal_id = \\$1"},
		{"integration_key", "integration_key_id = \\$1"},
		{"provider", "provider_id = \\$1"},
		{"deployment", "deployment_id = \\$1"},
	}

	for _, tc := range cases {
		t.Run(tc.scopeType, func(t *testing.T) {
			mock, err := pgxmock.NewPool()
			require.NoError(t, err)
			defer mock.Close()

			store := &Store{pool: mock}
			scopeID := uuid.New()
			periodStart := time.Now().Add(-24 * time.Hour)

			mock.ExpectQuery(tc.wantWhere).
				WithArgs(scopeID, periodStart).
				WillReturnRows(pgxmock.NewRows([]string{"coalesce"}).AddRow(12.34))

			spend, err := store.GetScopeSpend(context.Background(), tc.scopeType, scopeID, periodStart)
			require.NoError(t, err)
			assert.Equal(t, 12.34, spend)
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}

func TestStore_GetScopeSpend_UnsupportedScope(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	// Invalid scope type is rejected before any query is run.
	spend, err := store.GetScopeSpend(context.Background(), "bogus", uuid.New(), time.Now())
	require.Error(t, err)
	assert.Zero(t, spend)
	assert.Contains(t, err.Error(), "unsupported scope type")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetScopeSpend_QueryError(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	scopeID := uuid.New()
	periodStart := time.Now()

	mock.ExpectQuery("workspace_id = \\$1").
		WithArgs(scopeID, periodStart).
		WillReturnError(errors.New("db error"))

	spend, err := store.GetScopeSpend(context.Background(), "workspace", scopeID, periodStart)
	require.Error(t, err)
	assert.Zero(t, spend)
	assert.Contains(t, err.Error(), "get workspace scope spend")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetActiveOverrideAmount(t *testing.T) {
	t.Run("returns amount when active override exists", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		userID := uuid.New()

		mock.ExpectQuery("SELECT override_usd, expires_at FROM budget_overrides").
			WithArgs(userID).
			WillReturnRows(pgxmock.NewRows([]string{"override_usd", "expires_at"}).
				AddRow(175.0, time.Now().Add(48*time.Hour)))

		amount, err := store.GetActiveOverrideAmount(context.Background(), userID)
		require.NoError(t, err)
		require.NotNil(t, amount)
		assert.Equal(t, 175.0, *amount)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("returns nil when no active override", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		userID := uuid.New()

		mock.ExpectQuery("SELECT override_usd, expires_at FROM budget_overrides").
			WithArgs(userID).
			WillReturnError(pgx.ErrNoRows)

		amount, err := store.GetActiveOverrideAmount(context.Background(), userID)
		require.NoError(t, err)
		assert.Nil(t, amount)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestStore_GetUserBudget(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	userID := uuid.New()
	budget := 300.0

	// First query: users table for budget + reset day.
	mock.ExpectQuery("SELECT monthly_budget_usd, budget_reset_day FROM users").
		WithArgs(userID).
		WillReturnRows(pgxmock.NewRows([]string{"monthly_budget_usd", "budget_reset_day"}).
			AddRow(&budget, 15))

	// Second query: monthly spend aggregation.
	mock.ExpectQuery("SELECT COALESCE(.+) FROM token_usage").
		WithArgs(userID, pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"coalesce"}).AddRow(120.5))

	gotBudget, resetDay, spend, err := store.GetUserBudget(context.Background(), userID)
	require.NoError(t, err)
	require.NotNil(t, gotBudget)
	assert.Equal(t, 300.0, *gotBudget)
	assert.Equal(t, 15, resetDay)
	assert.Equal(t, 120.5, spend)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetUserBudget_UserQueryError(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	userID := uuid.New()

	mock.ExpectQuery("SELECT monthly_budget_usd, budget_reset_day FROM users").
		WithArgs(userID).
		WillReturnError(pgx.ErrNoRows)

	gotBudget, resetDay, spend, err := store.GetUserBudget(context.Background(), userID)
	require.Error(t, err)
	assert.Nil(t, gotBudget)
	assert.Zero(t, resetDay)
	assert.Zero(t, spend)
	assert.Contains(t, err.Error(), "get user budget")
	require.NoError(t, mock.ExpectationsWereMet())
}
