package admin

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

func floatPtr(v float64) *float64 { return &v }

func TestModelStore_CreateModels(t *testing.T) {
	t.Run("inserts each model", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ModelStore{pool: mock}
		providerID := uuid.New()
		maxCtx := 8192

		mock.ExpectExec("INSERT INTO provider_models").
			WithArgs(providerID, "gpt-4o", "GPT-4o", true, &maxCtx, floatPtr(0.000003), floatPtr(0.000015)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		mock.ExpectExec("INSERT INTO provider_models").
			WithArgs(providerID, "gpt-4o-mini", "GPT-4o mini", false, (*int)(nil), (*float64)(nil), (*float64)(nil)).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))

		err = store.CreateModels(context.Background(), providerID, []ModelConfig{
			{ModelID: "gpt-4o", DisplayName: "GPT-4o", IsEnabled: true, MaxContextTokens: &maxCtx, CostPerInputToken: floatPtr(0.000003), CostPerOutputToken: floatPtr(0.000015)},
			{ModelID: "gpt-4o-mini", DisplayName: "GPT-4o mini", IsEnabled: false},
		})
		require.NoError(t, err)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("wraps error with model id", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ModelStore{pool: mock}
		providerID := uuid.New()

		mock.ExpectExec("INSERT INTO provider_models").
			WillReturnError(assert.AnError)

		err = store.CreateModels(context.Background(), providerID, []ModelConfig{
			{ModelID: "boom", DisplayName: "Boom"},
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "boom")
	})
}

func TestModelStore_ListModels(t *testing.T) {
	t.Run("returns scanned models", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ModelStore{pool: mock}
		providerID := uuid.New()
		modelUUID := uuid.New()
		now := time.Now()
		maxCtx := 8192

		mock.ExpectQuery("SELECT id, provider_id, model_id, display_name, is_enabled, max_context_tokens").
			WithArgs(providerID).
			WillReturnRows(pgxmock.NewRows([]string{
				"id", "provider_id", "model_id", "display_name", "is_enabled",
				"max_context_tokens", "cost_per_input_token", "cost_per_output_token", "created_at",
			}).AddRow(modelUUID, providerID, "gpt-4o", "GPT-4o", true, &maxCtx, floatPtr(0.000003), floatPtr(0.000015), now))

		models, err := store.ListModels(context.Background(), providerID)
		require.NoError(t, err)
		require.Len(t, models, 1)
		assert.Equal(t, modelUUID, models[0].ID)
		assert.Equal(t, "gpt-4o", models[0].ModelID)
		assert.True(t, models[0].IsEnabled)
		require.NotNil(t, models[0].MaxContextTokens)
		assert.Equal(t, 8192, *models[0].MaxContextTokens)
		require.NotNil(t, models[0].CostPerInputToken)
		assert.InDelta(t, 0.000003, *models[0].CostPerInputToken, 1e-12)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("query error", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ModelStore{pool: mock}
		mock.ExpectQuery("SELECT id, provider_id, model_id").
			WillReturnError(assert.AnError)

		_, err = store.ListModels(context.Background(), uuid.New())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "list models")
	})
}

func TestModelStore_ListEnabledModels(t *testing.T) {
	t.Run("returns enabled models", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ModelStore{pool: mock}
		maxCtx := 16384
		providerDefault := 32768

		mock.ExpectQuery("SELECT pm.model_id, pm.display_name, pm.max_context_tokens").
			WillReturnRows(pgxmock.NewRows([]string{
				"model_id", "display_name", "max_context_tokens", "provider_name", "default_max_context_tokens",
			}).AddRow("gpt-4o", "GPT-4o", &maxCtx, "openai-prod", &providerDefault))

		models, err := store.ListEnabledModels(context.Background())
		require.NoError(t, err)
		require.Len(t, models, 1)
		assert.Equal(t, "gpt-4o", models[0].ModelID)
		assert.Equal(t, "openai-prod", models[0].ProviderName)
		require.NotNil(t, models[0].MaxContextTokens)
		assert.Equal(t, 16384, *models[0].MaxContextTokens)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("query error", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ModelStore{pool: mock}
		mock.ExpectQuery("SELECT pm.model_id").WillReturnError(assert.AnError)

		_, err = store.ListEnabledModels(context.Background())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "list enabled models")
	})
}

func TestModelStore_GetModelLimit(t *testing.T) {
	cols := []string{"max_context_tokens", "default_max_context_tokens"}

	t.Run("prefers model limit", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ModelStore{pool: mock}
		modelLimit := 16384
		providerDefault := 32768
		mock.ExpectQuery("SELECT pm.max_context_tokens, mp.default_max_context_tokens").
			WithArgs("openai-prod", "gpt-4o").
			WillReturnRows(pgxmock.NewRows(cols).AddRow(&modelLimit, &providerDefault))

		limit, err := store.GetModelLimit(context.Background(), "openai-prod", "gpt-4o")
		require.NoError(t, err)
		assert.Equal(t, 16384, limit)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("falls back to provider default", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ModelStore{pool: mock}
		providerDefault := 65536
		mock.ExpectQuery("SELECT pm.max_context_tokens").
			WithArgs("openai-prod", "gpt-4o").
			WillReturnRows(pgxmock.NewRows(cols).AddRow((*int)(nil), &providerDefault))

		limit, err := store.GetModelLimit(context.Background(), "openai-prod", "gpt-4o")
		require.NoError(t, err)
		assert.Equal(t, 65536, limit)
	})

	t.Run("falls back to hardcoded default", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ModelStore{pool: mock}
		mock.ExpectQuery("SELECT pm.max_context_tokens").
			WithArgs("openai-prod", "gpt-4o").
			WillReturnRows(pgxmock.NewRows(cols).AddRow((*int)(nil), (*int)(nil)))

		limit, err := store.GetModelLimit(context.Background(), "openai-prod", "gpt-4o")
		require.NoError(t, err)
		assert.Equal(t, 32768, limit)
	})

	t.Run("query error", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ModelStore{pool: mock}
		mock.ExpectQuery("SELECT pm.max_context_tokens").
			WithArgs("openai-prod", "missing").
			WillReturnError(pgx.ErrNoRows)

		_, err = store.GetModelLimit(context.Background(), "openai-prod", "missing")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "get model limit")
	})
}

func TestModelStore_GetModel(t *testing.T) {
	cols := []string{
		"id", "provider_id", "model_id", "display_name", "is_enabled",
		"max_context_tokens", "cost_per_input_token", "cost_per_output_token", "created_at",
	}

	t.Run("found", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ModelStore{pool: mock}
		providerID := uuid.New()
		modelUUID := uuid.New()
		mock.ExpectQuery("SELECT id, provider_id, model_id, display_name, is_enabled").
			WithArgs(providerID, "gpt-4o").
			WillReturnRows(pgxmock.NewRows(cols).AddRow(
				modelUUID, providerID, "gpt-4o", "GPT-4o", true,
				(*int)(nil), (*float64)(nil), (*float64)(nil), time.Now()))

		m, err := store.GetModel(context.Background(), providerID, "gpt-4o")
		require.NoError(t, err)
		require.NotNil(t, m)
		assert.Equal(t, "gpt-4o", m.ModelID)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("not found returns nil,nil", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ModelStore{pool: mock}
		providerID := uuid.New()
		mock.ExpectQuery("SELECT id, provider_id, model_id").
			WithArgs(providerID, "missing").
			WillReturnError(pgx.ErrNoRows)

		m, err := store.GetModel(context.Background(), providerID, "missing")
		require.NoError(t, err)
		assert.Nil(t, m)
	})

	t.Run("other error is wrapped", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ModelStore{pool: mock}
		providerID := uuid.New()
		mock.ExpectQuery("SELECT id, provider_id, model_id").
			WithArgs(providerID, "gpt-4o").
			WillReturnError(assert.AnError)

		_, err = store.GetModel(context.Background(), providerID, "gpt-4o")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "get model")
	})
}

func TestModelStore_UpdateModel(t *testing.T) {
	t.Run("updates existing row", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ModelStore{pool: mock}
		providerID := uuid.New()
		maxCtx := 8192
		mock.ExpectExec("UPDATE provider_models").
			WithArgs(providerID, "gpt-4o", "GPT-4o", &maxCtx, true, floatPtr(0.000003), floatPtr(0.000015)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))

		err = store.UpdateModel(context.Background(), providerID, "gpt-4o", "GPT-4o", &maxCtx, true, floatPtr(0.000003), floatPtr(0.000015))
		require.NoError(t, err)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("no rows affected returns not found", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ModelStore{pool: mock}
		providerID := uuid.New()
		mock.ExpectExec("UPDATE provider_models").
			WithArgs(providerID, "missing", "X", (*int)(nil), true, (*float64)(nil), (*float64)(nil)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))

		err = store.UpdateModel(context.Background(), providerID, "missing", "X", nil, true, nil, nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "model not found")
	})

	t.Run("exec error is wrapped", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ModelStore{pool: mock}
		providerID := uuid.New()
		mock.ExpectExec("UPDATE provider_models").
			WillReturnError(assert.AnError)

		err = store.UpdateModel(context.Background(), providerID, "gpt-4o", "X", nil, true, nil, nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "update model")
	})
}

func TestModelStore_RefreshModels_ErrorPath(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &ModelStore{pool: mock}
	providerID := uuid.New()
	mock.ExpectExec("INSERT INTO provider_models").
		WillReturnError(assert.AnError)

	added, err := store.RefreshModels(context.Background(), providerID, []ModelConfig{
		{ModelID: "gpt-4o", DisplayName: "GPT-4o"},
	}, "openai")
	require.Error(t, err)
	assert.Equal(t, 0, added)
	assert.Contains(t, err.Error(), "refresh model")
}
