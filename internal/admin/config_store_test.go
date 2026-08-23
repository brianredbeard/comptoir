package admin

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConfigStore_Get(t *testing.T) {
	cols := []string{"key", "value", "updated_by", "updated_at"}

	t.Run("returns scanned config", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ConfigStore{pool: mock}
		updatedBy := uuid.New()
		val := json.RawMessage(`{"foo":"bar"}`)
		now := time.Now().Format(time.RFC3339)

		mock.ExpectQuery("SELECT key, value, updated_by, updated_at::text FROM system_config WHERE key = \\$1").
			WithArgs("branding").
			WillReturnRows(pgxmock.NewRows(cols).AddRow("branding", val, &updatedBy, now))

		cfg, err := store.Get(context.Background(), "branding")
		require.NoError(t, err)
		require.NotNil(t, cfg)
		assert.Equal(t, "branding", cfg.Key)
		assert.JSONEq(t, `{"foo":"bar"}`, string(cfg.Value))
		require.NotNil(t, cfg.UpdatedBy)
		assert.Equal(t, updatedBy, *cfg.UpdatedBy)
		assert.Equal(t, now, cfg.UpdatedAt)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("no rows returns nil,nil", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ConfigStore{pool: mock}
		mock.ExpectQuery("SELECT key, value, updated_by").
			WithArgs("missing").
			WillReturnError(pgx.ErrNoRows)

		cfg, err := store.Get(context.Background(), "missing")
		require.NoError(t, err)
		assert.Nil(t, cfg)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("other error is wrapped", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ConfigStore{pool: mock}
		mock.ExpectQuery("SELECT key, value, updated_by").
			WithArgs("branding").
			WillReturnError(assert.AnError)

		_, err = store.Get(context.Background(), "branding")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "get config")
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestConfigStore_Set(t *testing.T) {
	t.Run("upserts config with args", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ConfigStore{pool: mock}
		updatedBy := uuid.New()
		val := json.RawMessage(`{"enabled":true}`)

		mock.ExpectExec("INSERT INTO system_config").
			WithArgs("feature", val, updatedBy).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))

		err = store.Set(context.Background(), "feature", val, updatedBy)
		require.NoError(t, err)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("exec error is returned", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ConfigStore{pool: mock}
		mock.ExpectExec("INSERT INTO system_config").
			WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnError(assert.AnError)

		err = store.Set(context.Background(), "feature", json.RawMessage(`1`), uuid.New())
		require.Error(t, err)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}

func TestConfigStore_Delete(t *testing.T) {
	t.Run("deletes by key", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ConfigStore{pool: mock}
		mock.ExpectExec("DELETE FROM system_config WHERE key = \\$1").
			WithArgs("feature").
			WillReturnResult(pgxmock.NewResult("DELETE", 1))

		err = store.Delete(context.Background(), "feature")
		require.NoError(t, err)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("exec error is returned", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ConfigStore{pool: mock}
		mock.ExpectExec("DELETE FROM system_config").
			WithArgs(pgxmock.AnyArg()).
			WillReturnError(assert.AnError)

		err = store.Delete(context.Background(), "feature")
		require.Error(t, err)
		require.NoError(t, mock.ExpectationsWereMet())
	})
}
