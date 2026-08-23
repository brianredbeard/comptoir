package chat

import (
	"context"
	"errors"
	"testing"

	"github.com/pashagolub/pgxmock/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDBModelLister_ListEnabledModels(t *testing.T) {
	t.Run("formats id as provider/model and falls back to model_id for empty display name", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		lister := &DBModelLister{pool: mock}

		mock.ExpectQuery("SELECT (.+) FROM provider_models pm JOIN model_providers mp (.+) WHERE pm.is_enabled = true AND mp.is_enabled = true").
			WillReturnRows(pgxmock.NewRows([]string{"model_id", "display_name", "provider_name"}).
				AddRow("gpt-4", "GPT 4", "openai").
				AddRow("claude-3", "", "anthropic"))

		models, err := lister.ListEnabledModels(context.Background())
		require.NoError(t, err)
		require.Len(t, models, 2)

		assert.Equal(t, "openai/gpt-4", models[0].ID)
		assert.Equal(t, "GPT 4", models[0].Name)
		assert.Equal(t, "openai", models[0].Provider)

		// Empty display_name falls back to model_id for the Name.
		assert.Equal(t, "anthropic/claude-3", models[1].ID)
		assert.Equal(t, "claude-3", models[1].Name)
		assert.Equal(t, "anthropic", models[1].Provider)

		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("empty result returns no models", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		lister := &DBModelLister{pool: mock}

		mock.ExpectQuery("SELECT (.+) FROM provider_models pm JOIN model_providers mp").
			WillReturnRows(pgxmock.NewRows([]string{"model_id", "display_name", "provider_name"}))

		models, err := lister.ListEnabledModels(context.Background())
		require.NoError(t, err)
		assert.Empty(t, models)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("query error is wrapped", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		lister := &DBModelLister{pool: mock}

		mock.ExpectQuery("SELECT (.+) FROM provider_models pm JOIN model_providers mp").
			WillReturnError(errors.New("boom"))

		models, err := lister.ListEnabledModels(context.Background())
		require.Error(t, err)
		assert.Nil(t, models)
		assert.Contains(t, err.Error(), "list enabled models")
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("scan error is propagated", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		lister := &DBModelLister{pool: mock}

		// Only one column instead of three triggers a scan error.
		mock.ExpectQuery("SELECT (.+) FROM provider_models pm JOIN model_providers mp").
			WillReturnRows(pgxmock.NewRows([]string{"model_id"}).AddRow("gpt-4"))

		models, err := lister.ListEnabledModels(context.Background())
		require.Error(t, err)
		assert.Nil(t, models)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}
