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

	"github.com/redhat/chatplatform/internal/platform/vault"
)

// fakeVaultReader is a minimal VaultReader for testing GetCredentials.
type fakeVaultReader struct {
	data map[string]map[string]interface{}
	err  error
}

func (f *fakeVaultReader) GetSecret(path string) (map[string]interface{}, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.data[path], nil
}

func TestProviderStore_List(t *testing.T) {
	cols := []string{"id", "name", "type", "endpoint_url", "vault_path", "is_enabled", "config", "created_at"}

	t.Run("returns scanned providers", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ProviderStore{pool: mock}
		id := uuid.New()
		now := time.Now()
		cfg := json.RawMessage(`{}`)

		mock.ExpectQuery("SELECT id, name, type, endpoint_url, vault_path, is_enabled, config, created_at\\s+FROM model_providers ORDER BY name").
			WillReturnRows(pgxmock.NewRows(cols).
				AddRow(id, "openai-prod", "openai", "https://api.openai.com", "secret/openai", true, cfg, now))

		providers, err := store.List(context.Background())
		require.NoError(t, err)
		require.Len(t, providers, 1)
		assert.Equal(t, id, providers[0].ID)
		assert.Equal(t, "openai-prod", providers[0].Name)
		assert.Equal(t, "openai", providers[0].Type)
		assert.True(t, providers[0].IsEnabled)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("query error is wrapped", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ProviderStore{pool: mock}
		mock.ExpectQuery("SELECT id, name, type").WillReturnError(assert.AnError)

		_, err = store.List(context.Background())
		require.Error(t, err)
		assert.Contains(t, err.Error(), "list providers")
	})

	t.Run("scan error is returned", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ProviderStore{pool: mock}
		// Wrong column type for is_enabled (string into bool) triggers scan error.
		mock.ExpectQuery("SELECT id, name, type").
			WillReturnRows(pgxmock.NewRows(cols).
				AddRow(uuid.New(), "n", "t", "e", "v", "not-a-bool", json.RawMessage(`{}`), time.Now()))

		_, err = store.List(context.Background())
		require.Error(t, err)
	})
}

func TestProviderStore_Create(t *testing.T) {
	t.Run("inserts and scans back id/created_at", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ProviderStore{pool: mock}
		newID := uuid.New()
		now := time.Now()
		p := &ModelProvider{
			Name:        "anthropic-prod",
			Type:        "anthropic",
			EndpointURL: "https://api.anthropic.com",
			VaultPath:   "secret/anthropic",
			IsEnabled:   true,
			Config:      json.RawMessage(`{}`),
		}

		mock.ExpectQuery("INSERT INTO model_providers").
			WithArgs("anthropic-prod", "anthropic", "https://api.anthropic.com", "secret/anthropic", true, p.Config).
			WillReturnRows(pgxmock.NewRows([]string{"id", "created_at"}).AddRow(newID, now))

		err = store.Create(context.Background(), p)
		require.NoError(t, err)
		assert.Equal(t, newID, p.ID)
		assert.WithinDuration(t, now, p.CreatedAt, time.Second)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("insert error", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ProviderStore{pool: mock}
		mock.ExpectQuery("INSERT INTO model_providers").WillReturnError(assert.AnError)

		err = store.Create(context.Background(), &ModelProvider{Name: "x"})
		require.Error(t, err)
	})
}

func TestProviderStore_Update(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &ProviderStore{pool: mock}
	id := uuid.New()
	p := &ModelProvider{ID: id, Name: "n", EndpointURL: "e", VaultPath: "v", IsEnabled: false, Config: json.RawMessage(`{}`)}

	mock.ExpectExec("UPDATE model_providers SET name=\\$2, endpoint_url=\\$3, vault_path=\\$4, is_enabled=\\$5, config=\\$6 WHERE id=\\$1").
		WithArgs(id, "n", "e", "v", false, p.Config).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.Update(context.Background(), p)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestProviderStore_Delete(t *testing.T) {
	t.Run("deletes existing row", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ProviderStore{pool: mock}
		id := uuid.New()
		mock.ExpectExec("DELETE FROM model_providers WHERE id = \\$1").
			WithArgs(id).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))

		err = store.Delete(context.Background(), id)
		require.NoError(t, err)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("no rows affected returns ErrNoRows", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ProviderStore{pool: mock}
		id := uuid.New()
		mock.ExpectExec("DELETE FROM model_providers").
			WithArgs(id).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))

		err = store.Delete(context.Background(), id)
		require.ErrorIs(t, err, pgx.ErrNoRows)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("exec error", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ProviderStore{pool: mock}
		mock.ExpectExec("DELETE FROM model_providers").WillReturnError(assert.AnError)

		err = store.Delete(context.Background(), uuid.New())
		require.Error(t, err)
	})
}

func TestProviderStore_GetByID(t *testing.T) {
	cols := []string{"id", "name", "type", "endpoint_url", "vault_path", "is_enabled", "config", "created_at"}

	t.Run("found", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ProviderStore{pool: mock}
		id := uuid.New()
		mock.ExpectQuery("SELECT id, name, type, endpoint_url, vault_path, is_enabled, config, created_at\\s+FROM model_providers WHERE id = \\$1").
			WithArgs(id).
			WillReturnRows(pgxmock.NewRows(cols).AddRow(id, "openai", "openai", "e", "v", true, json.RawMessage(`{}`), time.Now()))

		p, err := store.GetByID(context.Background(), id)
		require.NoError(t, err)
		require.NotNil(t, p)
		assert.Equal(t, id, p.ID)
		assert.Equal(t, "openai", p.Name)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("not found error propagated", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ProviderStore{pool: mock}
		id := uuid.New()
		mock.ExpectQuery("SELECT id, name, type").WithArgs(id).WillReturnError(pgx.ErrNoRows)

		_, err = store.GetByID(context.Background(), id)
		require.ErrorIs(t, err, pgx.ErrNoRows)
	})
}

func TestProviderStore_GetByName(t *testing.T) {
	cols := []string{
		"id", "name", "type", "endpoint_url", "vault_path", "is_enabled",
		"config", "created_at", "default_max_context_tokens", "auth_method",
	}

	t.Run("found with extra columns", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ProviderStore{pool: mock}
		id := uuid.New()
		maxCtx := 128000
		mock.ExpectQuery("SELECT id, name, type, endpoint_url, vault_path, is_enabled, config, created_at,\\s+default_max_context_tokens, auth_method\\s+FROM model_providers WHERE name = \\$1").
			WithArgs("openai-prod").
			WillReturnRows(pgxmock.NewRows(cols).AddRow(
				id, "openai-prod", "openai", "e", "v", true, json.RawMessage(`{}`), time.Now(), &maxCtx, "api_key"))

		p, err := store.GetByName(context.Background(), "openai-prod")
		require.NoError(t, err)
		require.NotNil(t, p)
		assert.Equal(t, "openai-prod", p.Name)
		require.NotNil(t, p.DefaultMaxContextTokens)
		assert.Equal(t, 128000, *p.DefaultMaxContextTokens)
		assert.Equal(t, "api_key", p.AuthMethod)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("not found error propagated", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ProviderStore{pool: mock}
		mock.ExpectQuery("SELECT id, name, type").WithArgs("missing").WillReturnError(pgx.ErrNoRows)

		_, err = store.GetByName(context.Background(), "missing")
		require.ErrorIs(t, err, pgx.ErrNoRows)
	})
}

func TestProviderStore_CreateFull(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &ProviderStore{pool: mock}
	newID := uuid.New()
	now := time.Now()
	maxCtx := 200000
	creds := []byte("encrypted-blob")
	p := &ModelProvider{
		Name:                    "anthropic",
		Type:                    "anthropic",
		EndpointURL:             "https://api.anthropic.com",
		VaultPath:               "secret/anthropic",
		IsEnabled:               true,
		Config:                  json.RawMessage(`{}`),
		DefaultMaxContextTokens: &maxCtx,
		AuthMethod:              "api_key",
	}

	mock.ExpectQuery("INSERT INTO model_providers").
		WithArgs("anthropic", "anthropic", "https://api.anthropic.com", "secret/anthropic", true, p.Config, &maxCtx, creds, "api_key").
		WillReturnRows(pgxmock.NewRows([]string{"id", "created_at"}).AddRow(newID, now))

	err = store.CreateFull(context.Background(), p, creds)
	require.NoError(t, err)
	assert.Equal(t, newID, p.ID)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestProviderStore_UpdateProvider(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &ProviderStore{pool: mock}
	id := uuid.New()
	maxCtx := 64000
	p := &ModelProvider{
		ID:                      id,
		Name:                    "n",
		EndpointURL:             "e",
		IsEnabled:               true,
		Config:                  json.RawMessage(`{}`),
		DefaultMaxContextTokens: &maxCtx,
		AuthMethod:              "oauth",
	}

	mock.ExpectExec("UPDATE model_providers\\s+SET name=\\$2, endpoint_url=\\$3, is_enabled=\\$4, config=\\$5,\\s+default_max_context_tokens=\\$6, auth_method=\\$7\\s+WHERE id=\\$1").
		WithArgs(id, "n", "e", true, p.Config, &maxCtx, "oauth").
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.UpdateProvider(context.Background(), p)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestProviderStore_UpdateCredentials(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &ProviderStore{pool: mock}
	id := uuid.New()
	creds := []byte("new-blob")

	mock.ExpectExec("UPDATE model_providers SET vault_path=\\$2, encrypted_credentials=\\$3 WHERE id=\\$1").
		WithArgs(id, "secret/new", creds).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.UpdateCredentials(context.Background(), id, "secret/new", creds)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestProviderStore_SetEnabled(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &ProviderStore{pool: mock}
	id := uuid.New()

	mock.ExpectExec("UPDATE model_providers SET is_enabled=\\$2 WHERE id=\\$1").
		WithArgs(id, false).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.SetEnabled(context.Background(), id, false)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestProviderStore_GetCredentials(t *testing.T) {
	cols := []string{"vault_path", "encrypted_credentials"}

	t.Run("reads from vault when available", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ProviderStore{pool: mock}
		id := uuid.New()
		mock.ExpectQuery("SELECT vault_path, encrypted_credentials FROM model_providers WHERE id=\\$1").
			WithArgs(id).
			WillReturnRows(pgxmock.NewRows(cols).AddRow("secret/openai", []byte(nil)))

		vr := &fakeVaultReader{data: map[string]map[string]interface{}{
			"secret/openai": {"api_key": "sk-123", "org": "acme", "ignored": 42},
		}}

		creds, err := store.GetCredentials(context.Background(), id, vr)
		require.NoError(t, err)
		assert.Equal(t, "sk-123", creds["api_key"])
		assert.Equal(t, "acme", creds["org"])
		// non-string values are skipped
		_, ok := creds["ignored"]
		assert.False(t, ok)
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("falls back to encrypted DB when vault empty", func(t *testing.T) {
		// Set encryption key so vault.Encrypt/Decrypt work.
		t.Setenv("CHATPLATFORM_ENCRYPTION_KEY", "0000000000000000000000000000000000000000000000000000000000000000")

		plaintext, err := json.Marshal(map[string]string{"api_key": "sk-db"})
		require.NoError(t, err)
		encrypted, err := vault.Encrypt(plaintext)
		require.NoError(t, err)

		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ProviderStore{pool: mock}
		id := uuid.New()
		mock.ExpectQuery("SELECT vault_path, encrypted_credentials").
			WithArgs(id).
			WillReturnRows(pgxmock.NewRows(cols).AddRow("", encrypted))

		creds, err := store.GetCredentials(context.Background(), id, nil)
		require.NoError(t, err)
		assert.Equal(t, "sk-db", creds["api_key"])
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("no credentials found", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ProviderStore{pool: mock}
		id := uuid.New()
		mock.ExpectQuery("SELECT vault_path, encrypted_credentials").
			WithArgs(id).
			WillReturnRows(pgxmock.NewRows(cols).AddRow("", []byte(nil)))

		_, err = store.GetCredentials(context.Background(), id, nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "no credentials found")
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("query error is wrapped", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ProviderStore{pool: mock}
		id := uuid.New()
		mock.ExpectQuery("SELECT vault_path, encrypted_credentials").
			WithArgs(id).
			WillReturnError(assert.AnError)

		_, err = store.GetCredentials(context.Background(), id, nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "get provider")
	})

	t.Run("vault error falls through to db fallback", func(t *testing.T) {
		t.Setenv("CHATPLATFORM_ENCRYPTION_KEY", "0000000000000000000000000000000000000000000000000000000000000000")

		plaintext, err := json.Marshal(map[string]string{"api_key": "sk-fallback"})
		require.NoError(t, err)
		encrypted, err := vault.Encrypt(plaintext)
		require.NoError(t, err)

		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &ProviderStore{pool: mock}
		id := uuid.New()
		mock.ExpectQuery("SELECT vault_path, encrypted_credentials").
			WithArgs(id).
			WillReturnRows(pgxmock.NewRows(cols).AddRow("secret/broken", encrypted))

		vr := &fakeVaultReader{err: assert.AnError}

		creds, err := store.GetCredentials(context.Background(), id, vr)
		require.NoError(t, err)
		assert.Equal(t, "sk-fallback", creds["api_key"])
		require.NoError(t, mock.ExpectationsWereMet())
	})
}
