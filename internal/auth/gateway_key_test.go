package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v3"
)

type mockVaultClient struct {
	secrets  map[string]map[string]interface{}
	setError error
}

func (m *mockVaultClient) GetSecret(path string) (map[string]interface{}, error) {
	if s, ok := m.secrets[path]; ok {
		return s, nil
	}
	return nil, nil
}

func (m *mockVaultClient) SetSecret(path string, data map[string]interface{}) error {
	if m.setError != nil {
		return m.setError
	}
	if m.secrets == nil {
		m.secrets = make(map[string]map[string]interface{})
	}
	m.secrets[path] = data
	return nil
}

func TestIsGatewayKey(t *testing.T) {
	tests := []struct {
		token string
		want  bool
	}{
		{"gk_abc123", true},
		{"gk_", true},
		{"cpat_abc123", false},
		{"Bearer abc123", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := IsGatewayKey(tt.token); got != tt.want {
			t.Errorf("IsGatewayKey(%q) = %v, want %v", tt.token, got, tt.want)
		}
	}
}

func TestGatewayKeyStore_Create(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	defer mock.Close()

	vault := &mockVaultClient{}
	store := NewGatewayKeyStore(mock, vault, []byte("test-hmac-secret"))

	wsID := uuid.New()
	ownerID := uuid.New()

	mock.ExpectQuery("INSERT INTO gateway_keys").
		WithArgs(pgxmock.AnyArg(), wsID, "Test Key", "A test key", pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"created_at"}).AddRow(time.Now()))

	result, err := store.Create(context.Background(), wsID, "Test Key", "A test key", ownerID, nil, []string{"chat:read", "chat:write"})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	if !IsGatewayKey(result.Token) {
		t.Errorf("token should have gk_ prefix, got %q", result.Token)
	}
	if result.WorkspaceID != wsID {
		t.Errorf("workspace_id = %s, want %s", result.WorkspaceID, wsID)
	}
	if result.OwnerUserID == nil || *result.OwnerUserID != ownerID {
		t.Errorf("owner_user_id = %v, want %s", result.OwnerUserID, ownerID)
	}
	if result.OwnerServiceAccountID != nil {
		t.Errorf("owner_service_account_id should be nil for a user-owned key, got %v", result.OwnerServiceAccountID)
	}
	if len(result.Scopes) != 2 || result.Scopes[0] != "chat:read" || result.Scopes[1] != "chat:write" {
		t.Errorf("scopes = %v, want [chat:read chat:write]", result.Scopes)
	}

	// Vault should have one secret stored
	if len(vault.secrets) != 1 {
		t.Errorf("expected 1 vault secret, got %d", len(vault.secrets))
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unfulfilled expectations: %s", err)
	}
}

func TestGatewayKeyStore_Create_NoVault(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	defer mock.Close()

	store := NewGatewayKeyStore(mock, nil, []byte("test-hmac-secret"))

	_, err = store.Create(context.Background(), uuid.New(), "Test", "", uuid.New(), nil, nil)
	if err == nil {
		t.Fatal("expected error when Vault is nil")
	}
}

func TestGatewayKeyStore_ValidateKey(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	defer mock.Close()

	vault := &mockVaultClient{}
	store := NewGatewayKeyStore(mock, vault, []byte("test-hmac-secret"))

	// First create a key to get a valid plaintext
	wsID := uuid.New()
	ownerID := uuid.New()
	keyID := uuid.New()

	mock.ExpectQuery("INSERT INTO gateway_keys").
		WithArgs(pgxmock.AnyArg(), wsID, "Test Key", "", pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"created_at"}).AddRow(time.Now()))

	result, err := store.Create(context.Background(), wsID, "Test Key", "", ownerID, nil, []string{"chat:read"})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	// Now validate the key
	mock.ExpectQuery("SELECT id, workspace_id").
		WithArgs(pgxmock.AnyArg()). // HMAC hash
		WillReturnRows(pgxmock.NewRows([]string{
			"id", "workspace_id", "name", "description", "owner_user_id", "owner_service_account_id",
			"enabled", "created_at", "last_used_at", "expires_at", "scopes",
		}).AddRow(keyID, wsID, "Test Key", "", uptr(ownerID), nil, true, time.Now(), nil, nil, []string{"chat:read"}))

	gk, err := store.ValidateKey(context.Background(), result.Token)
	if err != nil {
		t.Fatalf("ValidateKey failed: %v", err)
	}
	if gk.ID != keyID {
		t.Errorf("key ID = %s, want %s", gk.ID, keyID)
	}
	if gk.WorkspaceID != wsID {
		t.Errorf("workspace_id = %s, want %s", gk.WorkspaceID, wsID)
	}
	if len(gk.Scopes) != 1 || gk.Scopes[0] != "chat:read" {
		t.Errorf("scopes = %v, want [chat:read]", gk.Scopes)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unfulfilled expectations: %s", err)
	}
}

func TestGatewayKeyStore_ValidateKey_Disabled(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	defer mock.Close()

	store := NewGatewayKeyStore(mock, nil, []byte("test-hmac-secret"))

	mock.ExpectQuery("SELECT id, workspace_id").
		WithArgs(pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{
			"id", "workspace_id", "name", "description", "owner_user_id", "owner_service_account_id",
			"enabled", "created_at", "last_used_at", "expires_at", "scopes",
		}).AddRow(uuid.New(), uuid.New(), "Test", "", uptr(uuid.New()), nil, false, time.Now(), nil, nil, []string{"chat:read"}))

	_, err = store.ValidateKey(context.Background(), "gk_test-token-value")
	if err == nil {
		t.Fatal("expected error for disabled key")
	}
}

func TestGatewayKeyStore_ValidateKey_Expired(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	defer mock.Close()

	store := NewGatewayKeyStore(mock, nil, []byte("test-hmac-secret"))
	pastTime := time.Now().Add(-24 * time.Hour)

	mock.ExpectQuery("SELECT id, workspace_id").
		WithArgs(pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{
			"id", "workspace_id", "name", "description", "owner_user_id", "owner_service_account_id",
			"enabled", "created_at", "last_used_at", "expires_at", "scopes",
		}).AddRow(uuid.New(), uuid.New(), "Test", "", uptr(uuid.New()), nil, true, time.Now(), nil, &pastTime, []string{"chat:read"}))

	_, err = store.ValidateKey(context.Background(), "gk_test-token-value")
	if err == nil {
		t.Fatal("expected error for expired key")
	}
}

func TestGatewayKeyStore_ValidateKey_CacheHit(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	defer mock.Close()

	vault := &mockVaultClient{}
	store := NewGatewayKeyStore(mock, vault, []byte("test-hmac-secret"))

	wsID := uuid.New()
	ownerID := uuid.New()
	keyID := uuid.New()
	token := "gk_cached-test-token"

	// First call: DB query
	mock.ExpectQuery("SELECT id, workspace_id").
		WithArgs(pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{
			"id", "workspace_id", "name", "description", "owner_user_id", "owner_service_account_id",
			"enabled", "created_at", "last_used_at", "expires_at", "scopes",
		}).AddRow(keyID, wsID, "Test", "", uptr(ownerID), nil, true, time.Now(), nil, nil, []string{"chat:read"}))

	gk1, err := store.ValidateKey(context.Background(), token)
	if err != nil {
		t.Fatalf("first validate failed: %v", err)
	}

	// Second call: should hit cache (no DB query expected)
	gk2, err := store.ValidateKey(context.Background(), token)
	if err != nil {
		t.Fatalf("second validate failed: %v", err)
	}

	if gk1.ID != gk2.ID {
		t.Errorf("cache returned different key: %s vs %s", gk1.ID, gk2.ID)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unfulfilled expectations: %s", err)
	}
}

func TestGatewayKeyStore_List(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	defer mock.Close()

	store := NewGatewayKeyStore(mock, nil, []byte("test-hmac-secret"))
	wsID := uuid.New()
	k1, k2 := uuid.New(), uuid.New()
	owner := uuid.New()

	mock.ExpectQuery("SELECT id, workspace_id, name, description").
		WithArgs(wsID).
		WillReturnRows(pgxmock.NewRows([]string{
			"id", "workspace_id", "name", "description", "owner_user_id", "owner_service_account_id",
			"enabled", "created_at", "last_used_at", "expires_at", "scopes",
		}).
			AddRow(k1, wsID, "Key 1", "first", uptr(owner), nil, true, time.Now(), nil, nil, []string{"chat:read"}).
			AddRow(k2, wsID, "Key 2", "second", uptr(owner), nil, false, time.Now(), nil, nil, []string{"chat:write"}))

	keys, err := store.List(context.Background(), wsID)
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(keys) != 2 {
		t.Fatalf("expected 2 keys, got %d", len(keys))
	}
	if keys[0].Name != "Key 1" || keys[1].Name != "Key 2" {
		t.Errorf("unexpected key names: %q, %q", keys[0].Name, keys[1].Name)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unfulfilled expectations: %s", err)
	}
}

func TestGatewayKeyStore_List_QueryError(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	defer mock.Close()

	store := NewGatewayKeyStore(mock, nil, []byte("test-hmac-secret"))
	wsID := uuid.New()

	mock.ExpectQuery("SELECT id, workspace_id, name, description").
		WithArgs(wsID).
		WillReturnError(errors.New("db down"))

	_, err = store.List(context.Background(), wsID)
	if err == nil {
		t.Fatal("expected error when query fails")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unfulfilled expectations: %s", err)
	}
}

func TestGatewayKeyStore_Revoke(t *testing.T) {
	mock, err := pgxmock.NewPool()
	if err != nil {
		t.Fatal(err)
	}
	defer mock.Close()

	store := NewGatewayKeyStore(mock, nil, []byte("test-hmac-secret"))
	keyID := uuid.New()

	mock.ExpectQuery("SELECT vault_path, hmac_hash").
		WithArgs(keyID).
		WillReturnRows(pgxmock.NewRows([]string{"vault_path", "hmac_hash"}).
			AddRow("secret/data/gateway-keys/"+keyID.String(), []byte("hash")))

	mock.ExpectExec("UPDATE gateway_keys SET enabled").
		WithArgs(keyID).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.Revoke(context.Background(), keyID)
	if err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unfulfilled expectations: %s", err)
	}
}

func uptr(u uuid.UUID) *uuid.UUID { return &u }
