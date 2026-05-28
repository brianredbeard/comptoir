package usage

import (
	"context"
	"testing"
	"time"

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

	// Mock chargeback metadata resolution
	testCostCenter := "TEST-CC"
	mock.ExpectQuery("SELECT ws.name, COALESCE").
		WithArgs(userID, workspaceID).
		WillReturnRows(pgxmock.NewRows([]string{"name", "cost_center"}).
			AddRow("Test Workspace", &testCostCenter))

	// Mock INSERT with calculated cost and actor metadata (21 args: +deployment_id, +integration_key_id, +chargeback_tags)
	expectedCost := float64(100)*inputRate + float64(200)*outputRate
	mock.ExpectExec("INSERT INTO token_usage").
		WithArgs(pgxmock.AnyArg(), &workspaceID, &workspaceID, "Test Workspace", providerID, "gpt-4o", pgxmock.AnyArg(), pgxmock.AnyArg(), 100, 200, expectedCost, &testCostCenter, "user", userID.String(), "unknown", (*uuid.UUID)(nil), (*uuid.UUID)(nil), pgxmock.AnyArg(), (*uuid.UUID)(nil), (*uuid.UUID)(nil), pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	err = store.Record(context.Background(), userID, &workspaceID, "TestProvider", "gpt-4o", uuid.New(), uuid.New(), 100, 200)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRecordUsage_PersistsActorAndBillingMetadata(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	userID := uuid.New()
	workspaceID := uuid.New()
	providerID := uuid.New()
	inputRate := 0.00001
	outputRate := 0.00002

	// Mock LookupCostRates
	rateRows := pgxmock.NewRows([]string{"cost_per_input_token", "cost_per_output_token", "id"}).
		AddRow(&inputRate, &outputRate, providerID)
	mock.ExpectQuery("SELECT (.+) FROM provider_models").
		WithArgs("Provider", "model-x").
		WillReturnRows(rateRows)

	// Mock chargeback metadata
	costCenter := "CC-123"
	mock.ExpectQuery("SELECT ws.name, COALESCE").
		WithArgs(userID, workspaceID).
		WillReturnRows(pgxmock.NewRows([]string{"name", "cost_center"}).
			AddRow("Test Workspace", &costCenter))

	// Mock INSERT - now includes actor metadata (21 args: +deployment_id, +integration_key_id, +chargeback_tags)
	expectedCost := float64(50)*inputRate + float64(75)*outputRate
	mock.ExpectExec("INSERT INTO token_usage").
		WithArgs(
			pgxmock.AnyArg(), &workspaceID, &workspaceID, "Test Workspace", providerID, "model-x",
			pgxmock.AnyArg(), pgxmock.AnyArg(), 50, 75, expectedCost, &costCenter,
			"user", "auth0|user123", "session", // actor metadata
			(*uuid.UUID)(nil), (*uuid.UUID)(nil), // offering/family IDs (nil for legacy tests)
			pgxmock.AnyArg(),                     // Phase 8B: route_metadata
			(*uuid.UUID)(nil), (*uuid.UUID)(nil), // Phase 8: deployment_id, integration_key_id
			pgxmock.AnyArg(),                     // Phase 8: chargeback_tags
		).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	actorMeta := ActorMetadata{
		PrincipalType: "user",
		PrincipalID:   "auth0|user123",
		AuthMethod:    "session",
	}

	err = store.RecordWithActor(context.Background(), userID, &workspaceID, "Provider", "model-x", uuid.New(), uuid.New(), 50, 75, actorMeta, nil, nil, nil, nil, nil)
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

func TestUsageStore_ListAllUserBudgets(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	userID1 := uuid.New()
	userID2 := uuid.New()
	budget1 := 100.0
	budget2 := 50.0

	rows := pgxmock.NewRows([]string{"id", "email", "display_name", "monthly_budget_usd", "budget_reset_day", "default_cost_center", "current_spend"}).
		AddRow(userID1, "alice@example.com", "Alice", &budget1, 1, nil, 45.0).
		AddRow(userID2, "bob@example.com", "Bob", &budget2, 15, nil, 10.0)

	mock.ExpectQuery("SELECT (.+) FROM users").WillReturnRows(rows)

	users, err := store.ListAllUserBudgets(context.Background())
	require.NoError(t, err)
	assert.Len(t, users, 2)
	assert.Equal(t, "alice@example.com", users[0].Email)
	assert.Equal(t, 100.0, *users[0].MonthlyBudget)
	assert.Equal(t, 45.0, users[0].CurrentSpend)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestUsageStore_SetUserBudget(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	userID := uuid.New()
	budget := 200.0

	mock.ExpectExec("UPDATE users SET monthly_budget_usd").
		WithArgs(&budget, 15, userID).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.SetUserBudget(context.Background(), userID, &budget, 15)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestUsageStore_CreateOverride(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	userID := uuid.New()
	grantedBy := uuid.New()
	overrideUSD := 200.0
	expiresAt := time.Now().Add(30 * 24 * time.Hour)

	mock.ExpectExec("INSERT INTO budget_overrides").
		WithArgs(userID, overrideUSD, pgxmock.AnyArg(), &grantedBy, "Quarterly spike").
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	err = store.CreateOverride(context.Background(), userID, overrideUSD, expiresAt, &grantedBy, "Quarterly spike")
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestUsageStore_GetActiveOverride(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	userID := uuid.New()

	t.Run("returns active override", func(t *testing.T) {
		overrideUSD := 150.0
		expiresAt := time.Now().Add(10 * 24 * time.Hour)

		rows := pgxmock.NewRows([]string{"override_usd", "expires_at"}).
			AddRow(overrideUSD, expiresAt)

		mock.ExpectQuery("SELECT override_usd, expires_at FROM budget_overrides").
			WithArgs(userID).
			WillReturnRows(rows)

		result, err := store.GetActiveOverride(context.Background(), userID)
		require.NoError(t, err)
		assert.NotNil(t, result)
		assert.Equal(t, overrideUSD, result.OverrideUSD)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("returns nil when no active override", func(t *testing.T) {
		mock.ExpectQuery("SELECT override_usd, expires_at FROM budget_overrides").
			WithArgs(userID).
			WillReturnError(pgx.ErrNoRows)

		result, err := store.GetActiveOverride(context.Background(), userID)
		require.NoError(t, err)
		assert.Nil(t, result)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestUsageStore_Record_SnapshotsWorkspaceMetadata(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	userID := uuid.New()
	workspaceID := uuid.New()
	providerID := uuid.New()
	inputRate := 0.00001
	outputRate := 0.00002

	mock.ExpectQuery("SELECT (.+) FROM provider_models").
		WithArgs("TestProvider", "gpt-4o").
		WillReturnRows(pgxmock.NewRows([]string{"cost_per_input_token", "cost_per_output_token", "id"}).
			AddRow(&inputRate, &outputRate, providerID))

	costCenter := "ENG-2026-AI"
	mock.ExpectQuery("SELECT ws.name, COALESCE").
		WithArgs(userID, workspaceID).
		WillReturnRows(pgxmock.NewRows([]string{"name", "cost_center"}).
			AddRow("Engineering", &costCenter))

	mock.ExpectExec("INSERT INTO token_usage").
		WithArgs(
			pgxmock.AnyArg(),
			&workspaceID,
			&workspaceID,
			"Engineering",
			providerID,
			"gpt-4o",
			pgxmock.AnyArg(),
			pgxmock.AnyArg(),
			100,
			200,
			0.005,
			&costCenter,
			"user",
			userID.String(),
			"unknown",
			(*uuid.UUID)(nil), (*uuid.UUID)(nil), // offering/family IDs
			pgxmock.AnyArg(),                     // Phase 8B: route_metadata
			(*uuid.UUID)(nil), (*uuid.UUID)(nil), // Phase 8: deployment_id, integration_key_id
			pgxmock.AnyArg(),                     // Phase 8: chargeback_tags
		).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	err = store.Record(context.Background(), userID, &workspaceID, "TestProvider", "gpt-4o", uuid.New(), uuid.New(), 100, 200)
	require.NoError(t, err)
}

func TestUsageStore_Record_UsesUserDefaultCostCenterForPersonalChats(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	userID := uuid.New()
	providerID := uuid.New()
	inputRate := 0.0
	outputRate := 0.0

	mock.ExpectQuery("SELECT (.+) FROM provider_models (.+) WHERE pm.model_id").
		WithArgs("tinyllama:latest").
		WillReturnRows(pgxmock.NewRows([]string{"cost_per_input_token", "cost_per_output_token", "id"}).
			AddRow(&inputRate, &outputRate, providerID))

	userCostCenter := "USER-OPS"
	mock.ExpectQuery("SELECT NULLIF\\(BTRIM\\(default_cost_center\\), ''\\)").
		WithArgs(userID).
		WillReturnRows(pgxmock.NewRows([]string{"default_cost_center"}).
			AddRow(&userCostCenter))

	var nilWorkspaceID *uuid.UUID
	mock.ExpectExec("INSERT INTO token_usage").
		WithArgs(
			pgxmock.AnyArg(),
			nilWorkspaceID,
			nilWorkspaceID,
			"Personal",
			providerID,
			"tinyllama:latest",
			pgxmock.AnyArg(),
			pgxmock.AnyArg(),
			10,
			20,
			0.0,
			&userCostCenter,
			"user",
			userID.String(),
			"unknown",
			(*uuid.UUID)(nil), (*uuid.UUID)(nil), // offering/family IDs
			pgxmock.AnyArg(),                     // Phase 8B: route_metadata
			(*uuid.UUID)(nil), (*uuid.UUID)(nil), // Phase 8: deployment_id, integration_key_id
			pgxmock.AnyArg(),                     // Phase 8: chargeback_tags
		).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	err = store.Record(context.Background(), userID, nil, "", "tinyllama:latest", uuid.New(), uuid.New(), 10, 20)
	require.NoError(t, err)
}

func TestUsageStore_ValidatePricing_ReturnsErrorWhenRatesMissing(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	mock.ExpectQuery("SELECT (.+) FROM provider_models").
		WithArgs("openai", "gpt-4o").
		WillReturnRows(pgxmock.NewRows([]string{"cost_per_input_token", "cost_per_output_token", "id"}).
			AddRow(nil, nil, uuid.New()))

	err = store.ValidatePricing(context.Background(), "openai/gpt-4o")
	require.ErrorIs(t, err, ErrPricingNotConfigured)
}

func TestRecordWithActor_DualWrite(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	userID := uuid.New()
	workspaceID := uuid.New()
	providerID := uuid.New()
	offeringID := uuid.New()
	familyID := uuid.New()
	inputRate := 0.00001
	outputRate := 0.00002

	// Mock LookupCostRates
	rateRows := pgxmock.NewRows([]string{"cost_per_input_token", "cost_per_output_token", "id"}).
		AddRow(&inputRate, &outputRate, providerID)
	mock.ExpectQuery("SELECT (.+) FROM provider_models").
		WithArgs("openai", "gpt-4o").
		WillReturnRows(rateRows)

	// Mock chargeback metadata
	costCenter := "CC-DUAL"
	mock.ExpectQuery("SELECT ws.name, COALESCE").
		WithArgs(userID, workspaceID).
		WillReturnRows(pgxmock.NewRows([]string{"name", "cost_center"}).
			AddRow("Dual Write Workspace", &costCenter))

	// Mock INSERT — now with 21 columns (+deployment_id, +integration_key_id, +chargeback_tags)
	expectedCost := float64(100)*inputRate + float64(200)*outputRate
	mock.ExpectExec("INSERT INTO token_usage").
		WithArgs(
			pgxmock.AnyArg(), &workspaceID, &workspaceID, "Dual Write Workspace", providerID, "gpt-4o",
			pgxmock.AnyArg(), pgxmock.AnyArg(), 100, 200, expectedCost, &costCenter,
			"user", userID.String(), "session",
			&offeringID, &familyID, // UUID fields
			pgxmock.AnyArg(),       // Phase 8B: route_metadata JSONB (nil in this test)
			(*uuid.UUID)(nil), (*uuid.UUID)(nil), // Phase 8: deployment_id, integration_key_id
			pgxmock.AnyArg(),                     // Phase 8: chargeback_tags
		).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	actorMeta := ActorMetadata{
		PrincipalType: "user",
		PrincipalID:   userID.String(),
		AuthMethod:    "session",
	}

	err = store.RecordWithActor(context.Background(), userID, &workspaceID, "openai", "gpt-4o", uuid.New(), uuid.New(), 100, 200, actorMeta, &offeringID, &familyID, nil, nil, nil)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestRecordWithActor_PassthroughNilIDs(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	userID := uuid.New()
	workspaceID := uuid.New()
	providerID := uuid.New()

	// Mock LookupCostRates
	mock.ExpectQuery("SELECT (.+) FROM provider_models").
		WithArgs("customProvider", "customModel").
		WillReturnRows(pgxmock.NewRows([]string{"cost_per_input_token", "cost_per_output_token", "id"}).
			AddRow(nil, nil, providerID))

	// Mock chargeback metadata
	mock.ExpectQuery("SELECT ws.name, COALESCE").
		WithArgs(userID, workspaceID).
		WillReturnRows(pgxmock.NewRows([]string{"name", "cost_center"}).
			AddRow("Passthrough Workspace", nil))

	// Mock INSERT — nil offering/family IDs for passthrough
	mock.ExpectExec("INSERT INTO token_usage").
		WithArgs(
			pgxmock.AnyArg(), &workspaceID, &workspaceID, "Passthrough Workspace", providerID, "customModel",
			pgxmock.AnyArg(), pgxmock.AnyArg(), 10, 5, 0.0, (*string)(nil),
			"user", userID.String(), "pat",
			(*uuid.UUID)(nil), (*uuid.UUID)(nil), // nil UUID fields for passthrough
			pgxmock.AnyArg(),                     // Phase 8B: route_metadata (nil in this test)
			(*uuid.UUID)(nil), (*uuid.UUID)(nil), // Phase 8: deployment_id, integration_key_id
			pgxmock.AnyArg(),                     // Phase 8: chargeback_tags
		).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	actorMeta := ActorMetadata{
		PrincipalType: "user",
		PrincipalID:   userID.String(),
		AuthMethod:    "pat",
	}

	err = store.RecordWithActor(context.Background(), userID, &workspaceID, "customProvider", "customModel", uuid.New(), uuid.New(), 10, 5, actorMeta, nil, nil, nil, nil, nil)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

