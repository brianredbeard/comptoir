package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ServiceAccountRecord is the persisted registry row for a Keycloak service
// account. ID is the Keycloak subject UUID (the same identity used for SA ReBAC
// and budget tuples).
type ServiceAccountRecord struct {
	ID          uuid.UUID `json:"id"`
	ClientID    string    `json:"client_id"`
	DisplayName string    `json:"display_name"`
	CreatedAt   time.Time `json:"created_at"`
	LastSeenAt  time.Time `json:"last_seen_at"`
}

// ServiceAccountUpserter records a service account when it authenticates. The
// middleware calls this on each service-account request (best-effort).
type ServiceAccountUpserter interface {
	Upsert(ctx context.Context, id uuid.UUID, clientID, displayName string) error
}

// ServiceAccountPoolInterface abstracts pgxpool for testing.
type ServiceAccountPoolInterface interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// ServiceAccountStore persists the service-account registry.
type ServiceAccountStore struct {
	pool ServiceAccountPoolInterface
}

// NewServiceAccountStore creates a service-account store.
func NewServiceAccountStore(pool *pgxpool.Pool) *ServiceAccountStore {
	return &ServiceAccountStore{pool: pool}
}

// Upsert records or refreshes a service account, keyed on its Keycloak subject
// UUID. Mirrors UserStore.UpsertFromOIDC.
func (s *ServiceAccountStore) Upsert(ctx context.Context, id uuid.UUID, clientID, displayName string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO service_accounts (id, client_id, display_name, last_seen_at)
		VALUES ($1, $2, $3, NOW())
		ON CONFLICT (id) DO UPDATE SET
			client_id = EXCLUDED.client_id,
			display_name = EXCLUDED.display_name,
			last_seen_at = NOW()
	`, id, clientID, displayName)
	if err != nil {
		return fmt.Errorf("upsert service account: %w", err)
	}
	return nil
}

// GetByClientID resolves a service account by its Keycloak clientID (used when an
// admin mints a key for an SA by clientID).
func (s *ServiceAccountStore) GetByClientID(ctx context.Context, clientID string) (*ServiceAccountRecord, error) {
	sa := &ServiceAccountRecord{}
	err := s.pool.QueryRow(ctx, `
		SELECT id, client_id, display_name, created_at, last_seen_at
		FROM service_accounts WHERE client_id = $1
	`, clientID).Scan(&sa.ID, &sa.ClientID, &sa.DisplayName, &sa.CreatedAt, &sa.LastSeenAt)
	if err != nil {
		return nil, fmt.Errorf("get service account by client_id: %w", err)
	}
	return sa, nil
}

// List returns all known service accounts (SA directory).
func (s *ServiceAccountStore) List(ctx context.Context) ([]*ServiceAccountRecord, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, client_id, display_name, created_at, last_seen_at
		FROM service_accounts ORDER BY client_id
	`)
	if err != nil {
		return nil, fmt.Errorf("list service accounts: %w", err)
	}
	defer rows.Close()

	var out []*ServiceAccountRecord
	for rows.Next() {
		sa := &ServiceAccountRecord{}
		if err := rows.Scan(&sa.ID, &sa.ClientID, &sa.DisplayName, &sa.CreatedAt, &sa.LastSeenAt); err != nil {
			return nil, fmt.Errorf("scan service account: %w", err)
		}
		out = append(out, sa)
	}
	return out, rows.Err()
}
