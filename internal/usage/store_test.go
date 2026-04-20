package usage

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUsageStore_Record(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	userID := uuid.New()
	workspaceID := uuid.New()
	providerID := uuid.New()
	inputRate := 0.00001
	outputRate := 0.00002

	// Mock LookupCostRates call
	rateRows := pgxmock.NewRows([]string{"cost_per_input_token", "cost_per_output_token", "id"}).
		AddRow(&inputRate, &outputRate, providerID)
	mock.ExpectQuery("SELECT (.+) FROM provider_models").
		WithArgs("TestProvider", "gpt-4o").
		WillReturnRows(rateRows)

	// Mock INSERT with calculated cost
	expectedCost := float64(100)*inputRate + float64(200)*outputRate
	mock.ExpectExec("INSERT INTO token_usage").
		WithArgs(userID, &workspaceID, providerID, "gpt-4o", pgxmock.AnyArg(), pgxmock.AnyArg(), 100, 200, expectedCost, "ENG-2026-AI").
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	err = store.Record(context.Background(), userID, &workspaceID, "TestProvider", "gpt-4o", uuid.New(), uuid.New(), 100, 200, "ENG-2026-AI")
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestUsageStore_LookupCostRates_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	providerID := uuid.New()
	inputRate := 0.00001
	outputRate := 0.00002

	rows := pgxmock.NewRows([]string{"cost_per_input_token", "cost_per_output_token", "id"}).
		AddRow(&inputRate, &outputRate, providerID)

	mock.ExpectQuery("SELECT (.+) FROM provider_models").
		WithArgs("TestProvider", "test-model").
		WillReturnRows(rows)

	inRate, outRate, pid, err := store.LookupCostRates(context.Background(), "TestProvider", "test-model")
	require.NoError(t, err)
	assert.NotNil(t, inRate)
	assert.NotNil(t, outRate)
	assert.Equal(t, inputRate, *inRate)
	assert.Equal(t, outputRate, *outRate)
	assert.Equal(t, providerID, pid)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestUsageStore_LookupCostRates_NullRates(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	providerID := uuid.New()

	rows := pgxmock.NewRows([]string{"cost_per_input_token", "cost_per_output_token", "id"}).
		AddRow(nil, nil, providerID)

	mock.ExpectQuery("SELECT (.+) FROM provider_models").
		WithArgs("FreeProvider", "free-model").
		WillReturnRows(rows)

	inRate, outRate, pid, err := store.LookupCostRates(context.Background(), "FreeProvider", "free-model")
	require.NoError(t, err)
	assert.Nil(t, inRate)
	assert.Nil(t, outRate)
	assert.Equal(t, providerID, pid)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestUsageStore_LookupCostRates_FallbackByModelID(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	providerID := uuid.New()
	inputRate := 0.00005

	// First query by provider name fails (wrong provider name like "models")
	mock.ExpectQuery("SELECT (.+) FROM provider_models (.+) WHERE mp.name").
		WithArgs("models", "gemini-2.5-flash").
		WillReturnError(pgx.ErrNoRows)

	// Fallback query by model_id alone succeeds
	fallbackRows := pgxmock.NewRows([]string{"cost_per_input_token", "cost_per_output_token", "id"}).
		AddRow(&inputRate, nil, providerID)
	mock.ExpectQuery("SELECT (.+) FROM provider_models (.+) WHERE pm.model_id").
		WithArgs("gemini-2.5-flash").
		WillReturnRows(fallbackRows)

	inRate, _, pid, err := store.LookupCostRates(context.Background(), "models", "gemini-2.5-flash")
	require.NoError(t, err)
	assert.NotNil(t, inRate)
	assert.Equal(t, providerID, pid)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestUsageStore_LookupCostRates_EmptyProviderFallback(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	providerID := uuid.New()

	// Empty provider name skips first query, goes straight to fallback
	rows := pgxmock.NewRows([]string{"cost_per_input_token", "cost_per_output_token", "id"}).
		AddRow(nil, nil, providerID)
	mock.ExpectQuery("SELECT (.+) FROM provider_models (.+) WHERE pm.model_id").
		WithArgs("tinyllama:latest").
		WillReturnRows(rows)

	_, _, pid, err := store.LookupCostRates(context.Background(), "", "tinyllama:latest")
	require.NoError(t, err)
	assert.Equal(t, providerID, pid)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestSplitModelID(t *testing.T) {
	t.Run("splits provider/model correctly", func(t *testing.T) {
		provider, model, err := SplitModelID("openai/gpt-4")
		require.NoError(t, err)
		assert.Equal(t, "openai", provider)
		assert.Equal(t, "gpt-4", model)
	})

	t.Run("handles provider with multiple slashes", func(t *testing.T) {
		provider, model, err := SplitModelID("anthropic/claude-3/sonnet")
		require.NoError(t, err)
		assert.Equal(t, "anthropic", provider)
		assert.Equal(t, "claude-3/sonnet", model)
	})

	t.Run("returns error for no-prefix model", func(t *testing.T) {
		_, _, err := SplitModelID("gpt-4")
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "invalid model ID format")
	})

	t.Run("returns error for empty string", func(t *testing.T) {
		_, _, err := SplitModelID("")
		assert.Error(t, err)
	})
}

func TestUsageStore_GetMonthlySpend(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	userID := uuid.New()

	rows := pgxmock.NewRows([]string{"coalesce"}).AddRow(42.50)

	mock.ExpectQuery("SELECT COALESCE").
		WithArgs(userID, pgxmock.AnyArg()).
		WillReturnRows(rows)

	spend, err := store.GetMonthlySpend(context.Background(), userID, 1)
	require.NoError(t, err)
	assert.Equal(t, 42.50, spend)
	require.NoError(t, mock.ExpectationsWereMet())
}
