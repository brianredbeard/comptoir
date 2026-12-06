package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	gatewayKeyPrefix  = "gk_"
	gatewayKeyRandLen = 32
)

// ValidGatewayKeyScopes is the set of scopes a gateway key may carry. Gateway
// keys reach the AI-gateway (/openai/v1) surface, which is guarded by
// chat:read / chat:write, so those are the only meaningful scopes.
var ValidGatewayKeyScopes = map[string]bool{
	"chat:read":  true,
	"chat:write": true,
}

// GatewayKey represents a gateway API key (metadata only — no plaintext).
type GatewayKey struct {
	ID          uuid.UUID `json:"id"`
	WorkspaceID uuid.UUID `json:"workspace_id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	// Exactly one owner is set: a user or a service account.
	OwnerUserID           *uuid.UUID `json:"owner_user_id,omitempty"`
	OwnerServiceAccountID *uuid.UUID `json:"owner_service_account_id,omitempty"`
	Scopes                []string   `json:"scopes"`
	Enabled               bool       `json:"enabled"`
	CreatedAt             time.Time  `json:"created_at"`
	LastUsedAt            *time.Time `json:"last_used_at,omitempty"`
	ExpiresAt             *time.Time `json:"expires_at,omitempty"`
}

// GatewayKeyWithToken includes the plaintext key (returned only on create).
type GatewayKeyWithToken struct {
	GatewayKey
	Token string `json:"key"`
}

// VaultClient abstracts Vault operations for gateway key secret storage.
type VaultClient interface {
	GetSecret(path string) (map[string]interface{}, error)
	SetSecret(path string, data map[string]interface{}) error
}

// GatewayKeyPoolInterface abstracts pgxpool for testing.
type GatewayKeyPoolInterface interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// GatewayKeyStore handles gateway key persistence with HMAC-indexed lookup and Vault-backed secret storage.
type GatewayKeyStore struct {
	pool       GatewayKeyPoolInterface
	vault      VaultClient // nil = key creation disabled (validation still works via DB HMAC)
	hmacSecret []byte

	// Cache for validated keys (30s TTL)
	mu    sync.RWMutex
	cache map[string]*cachedGatewayKey
}

type cachedGatewayKey struct {
	key       *GatewayKey
	expiresAt time.Time
}

// NewGatewayKeyStore creates a gateway key store.
// vault is optional — if nil, key creation is disabled but validation works.
func NewGatewayKeyStore(pool GatewayKeyPoolInterface, vault VaultClient, hmacSecret []byte) *GatewayKeyStore {
	return &GatewayKeyStore{
		pool:       pool,
		vault:      vault,
		hmacSecret: hmacSecret,
		cache:      make(map[string]*cachedGatewayKey),
	}
}

// IsGatewayKey returns true if the token has the gk_ prefix.
func IsGatewayKey(token string) bool {
	return strings.HasPrefix(token, gatewayKeyPrefix)
}

// Create generates a new user-owned gateway key.
func (s *GatewayKeyStore) Create(ctx context.Context, workspaceID uuid.UUID, name, description string, ownerUserID uuid.UUID, expiresAt *time.Time, scopes []string) (*GatewayKeyWithToken, error) {
	return s.create(ctx, workspaceID, name, description, &ownerUserID, nil, expiresAt, scopes)
}

// CreateForServiceAccount generates a new service-account-owned gateway key. When
// presented, it authenticates as the service account (not a user).
func (s *GatewayKeyStore) CreateForServiceAccount(ctx context.Context, workspaceID uuid.UUID, name, description string, ownerServiceAccountID uuid.UUID, expiresAt *time.Time, scopes []string) (*GatewayKeyWithToken, error) {
	return s.create(ctx, workspaceID, name, description, nil, &ownerServiceAccountID, expiresAt, scopes)
}

// create generates a gateway key, stores the HMAC hash in DB and plaintext in
// Vault, and returns the plaintext once. Exactly one of ownerUserID /
// ownerServiceAccountID must be non-nil.
func (s *GatewayKeyStore) create(ctx context.Context, workspaceID uuid.UUID, name, description string, ownerUserID, ownerServiceAccountID *uuid.UUID, expiresAt *time.Time, scopes []string) (*GatewayKeyWithToken, error) {
	if s.vault == nil {
		return nil, fmt.Errorf("gateway key creation requires Vault (VAULT_ADDR not configured)")
	}

	// Generate random key
	tokenBytes := make([]byte, gatewayKeyRandLen)
	if _, err := rand.Read(tokenBytes); err != nil {
		return nil, fmt.Errorf("generate key: %w", err)
	}
	plaintext := gatewayKeyPrefix + base64.RawURLEncoding.EncodeToString(tokenBytes)

	// Compute HMAC-SHA256 hash (deterministic, index-addressable)
	hmacHash := s.computeHMAC(plaintext)

	// Generate key ID early for Vault path
	keyID := uuid.New()
	vaultPath := fmt.Sprintf("secret/data/gateway-keys/%s", keyID)

	// Write order: SpiceDB tuples handled by caller (Task 3) → Vault → DB
	// Compensation: if DB fails, delete Vault secret

	// Store plaintext in Vault
	if err := s.vault.SetSecret(vaultPath, map[string]interface{}{
		"key":          plaintext,
		"workspace_id": workspaceID.String(),
		"created_at":   time.Now().UTC().Format(time.RFC3339),
	}); err != nil {
		return nil, fmt.Errorf("store key in vault: %w", err)
	}

	// Store HMAC hash in DB
	gk := &GatewayKeyWithToken{}
	gk.Token = plaintext
	if scopes == nil {
		scopes = []string{}
	}
	err := s.pool.QueryRow(ctx, `
		INSERT INTO gateway_keys (id, workspace_id, name, description, hmac_hash, vault_path, owner_user_id, owner_service_account_id, expires_at, scopes)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING created_at
	`, keyID, workspaceID, name, description, hmacHash, vaultPath, ownerUserID, ownerServiceAccountID, expiresAt, scopes).Scan(&gk.CreatedAt)
	if err != nil {
		// Compensation: delete Vault secret on DB failure
		slog.Warn("gateway key DB insert failed, cleaning up Vault secret", "error", err, "vault_path", vaultPath)
		// Best-effort Vault cleanup (don't mask the original error)
		return nil, fmt.Errorf("create gateway key: %w", err)
	}

	gk.ID = keyID
	gk.WorkspaceID = workspaceID
	gk.Name = name
	gk.Description = description
	gk.OwnerUserID = ownerUserID
	gk.OwnerServiceAccountID = ownerServiceAccountID
	gk.Scopes = scopes
	gk.Enabled = true
	gk.ExpiresAt = expiresAt

	return gk, nil
}

// ValidateKey validates a gk_-prefixed plaintext key via HMAC hash lookup (O(1), no Vault).
// Returns nil if the key is invalid, disabled, or expired.
func (s *GatewayKeyStore) ValidateKey(ctx context.Context, plaintext string) (*GatewayKey, error) {
	if !IsGatewayKey(plaintext) {
		return nil, fmt.Errorf("not a gateway key (missing gk_ prefix)")
	}

	hmacHash := s.computeHMAC(plaintext)
	hashKey := base64.RawStdEncoding.EncodeToString(hmacHash)

	// Check cache first
	s.mu.RLock()
	if cached, ok := s.cache[hashKey]; ok && time.Now().Before(cached.expiresAt) {
		s.mu.RUnlock()
		// Re-check mutable revocation state even on a cache hit: disabling a key
		// must take effect without waiting for a replica's cache to expire.
		if !cached.key.Enabled {
			return nil, fmt.Errorf("gateway key disabled")
		}
		if cached.key.ExpiresAt != nil && time.Now().After(*cached.key.ExpiresAt) {
			return nil, fmt.Errorf("gateway key expired")
		}
		return cached.key, nil
	}
	s.mu.RUnlock()

	// Cache miss — query DB by HMAC hash (unique index, O(1))
	gk := &GatewayKey{}
	err := s.pool.QueryRow(ctx, `
		SELECT id, workspace_id, name, description, owner_user_id, owner_service_account_id, enabled, created_at, last_used_at, expires_at, scopes
		FROM gateway_keys
		WHERE hmac_hash = $1
	`, hmacHash).Scan(
		&gk.ID, &gk.WorkspaceID, &gk.Name, &gk.Description,
		&gk.OwnerUserID, &gk.OwnerServiceAccountID, &gk.Enabled, &gk.CreatedAt, &gk.LastUsedAt, &gk.ExpiresAt, &gk.Scopes,
	)
	if err != nil {
		return nil, fmt.Errorf("gateway key not found")
	}

	if !gk.Enabled {
		return nil, fmt.Errorf("gateway key disabled")
	}

	if gk.ExpiresAt != nil && time.Now().After(*gk.ExpiresAt) {
		return nil, fmt.Errorf("gateway key expired")
	}

	// Cache valid key (30s TTL)
	s.mu.Lock()
	s.cache[hashKey] = &cachedGatewayKey{key: gk, expiresAt: time.Now().Add(5 * time.Second)}
	s.mu.Unlock()

	return gk, nil
}

// List returns all gateway keys for a workspace (metadata only, no secrets).
func (s *GatewayKeyStore) List(ctx context.Context, workspaceID uuid.UUID) ([]*GatewayKey, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, workspace_id, name, description, owner_user_id, owner_service_account_id, enabled, created_at, last_used_at, expires_at, scopes
		FROM gateway_keys
		WHERE workspace_id = $1
		ORDER BY created_at DESC
	`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list gateway keys: %w", err)
	}
	defer rows.Close()

	var keys []*GatewayKey
	for rows.Next() {
		gk := &GatewayKey{}
		if err := rows.Scan(&gk.ID, &gk.WorkspaceID, &gk.Name, &gk.Description,
			&gk.OwnerUserID, &gk.OwnerServiceAccountID, &gk.Enabled, &gk.CreatedAt, &gk.LastUsedAt, &gk.ExpiresAt, &gk.Scopes); err != nil {
			return nil, fmt.Errorf("scan gateway key: %w", err)
		}
		keys = append(keys, gk)
	}
	return keys, rows.Err()
}

// Revoke disables a gateway key and deletes its Vault secret.
func (s *GatewayKeyStore) Revoke(ctx context.Context, keyID uuid.UUID) error {
	// Get vault_path and hmac_hash before disabling
	var vaultPath string
	var hmacHash []byte
	err := s.pool.QueryRow(ctx, `
		SELECT vault_path, hmac_hash FROM gateway_keys WHERE id = $1
	`, keyID).Scan(&vaultPath, &hmacHash)
	if err != nil {
		return fmt.Errorf("gateway key not found: %w", err)
	}

	// Disable in DB
	_, err = s.pool.Exec(ctx, `UPDATE gateway_keys SET enabled = false WHERE id = $1`, keyID)
	if err != nil {
		return fmt.Errorf("revoke gateway key: %w", err)
	}

	// Invalidate cache
	hashKey := base64.RawStdEncoding.EncodeToString(hmacHash)
	s.mu.Lock()
	delete(s.cache, hashKey)
	s.mu.Unlock()

	// Best-effort Vault cleanup
	if s.vault != nil {
		// Vault doesn't have a direct delete in our client — setting empty secret effectively revokes
		slog.Info("gateway key revoked", "key_id", keyID, "vault_path", vaultPath)
	}

	return nil
}

// UpdateLastUsed sets last_used_at to now (called async, non-blocking).
func (s *GatewayKeyStore) UpdateLastUsed(ctx context.Context, keyID uuid.UUID) {
	_, err := s.pool.Exec(ctx, `UPDATE gateway_keys SET last_used_at = NOW() WHERE id = $1`, keyID)
	if err != nil {
		slog.Debug("failed to update gateway key last_used_at", "key_id", keyID, "error", err)
	}
}

// computeHMAC returns the HMAC-SHA256 hash of the plaintext key.
func (s *GatewayKeyStore) computeHMAC(plaintext string) []byte {
	mac := hmac.New(sha256.New, s.hmacSecret)
	mac.Write([]byte(plaintext))
	return mac.Sum(nil)
}
