package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redhat/chatplatform/pkg/models"
)

// UserStoreInterface defines the contract for user operations used by middleware
type UserStoreInterface interface {
	GetByID(ctx context.Context, id uuid.UUID) (*models.User, error)
	GetBySub(ctx context.Context, sub string) (*models.User, error)
	UpsertFromOIDC(ctx context.Context, sub, email, displayName string) (*models.User, error)
}

// UserPoolInterface abstracts pgxpool for testing
type UserPoolInterface interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// UserStore handles user persistence
type UserStore struct {
	pool UserPoolInterface
}

// NewUserStore creates a new user store
func NewUserStore(pool *pgxpool.Pool) *UserStore {
	return &UserStore{pool: pool}
}

// UpsertFromOIDC creates or updates a user from OIDC claims
func (s *UserStore) UpsertFromOIDC(ctx context.Context, sub, email, displayName string) (*models.User, error) {
	now := time.Now()
	user := &models.User{}

	err := s.pool.QueryRow(ctx, `
		INSERT INTO users (keycloak_sub, email, display_name, last_login_at)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (keycloak_sub) DO UPDATE SET
			email = EXCLUDED.email,
			display_name = EXCLUDED.display_name,
			last_login_at = EXCLUDED.last_login_at
		RETURNING id, keycloak_sub, email, display_name, avatar_url, status, created_at, last_login_at
	`, sub, email, displayName, now).Scan(
		&user.ID, &user.Subject, &user.Email, &user.DisplayName,
		&user.AvatarURL, &user.Status, &user.CreatedAt, &user.LastLoginAt,
	)
	if err != nil {
		return nil, fmt.Errorf("upsert user: %w", err)
	}

	return user, nil
}

// IsActive reports whether a user row may authenticate. Legacy rows/tests may
// have an empty status; only an explicit suspended/deleted status is rejected.
func IsActive(user *models.User) bool {
	return user != nil && (user.Status == "" || user.Status == "active")
}

// GetByID retrieves a user by UUID
func (s *UserStore) GetByID(ctx context.Context, id uuid.UUID) (*models.User, error) {
	user := &models.User{}
	err := s.pool.QueryRow(ctx, `
		SELECT id, keycloak_sub, email, display_name, avatar_url, status, created_at, last_login_at
		FROM users WHERE id = $1
	`, id).Scan(
		&user.ID, &user.Subject, &user.Email, &user.DisplayName,
		&user.AvatarURL, &user.Status, &user.CreatedAt, &user.LastLoginAt,
	)
	if err != nil {
		return nil, fmt.Errorf("get user by id: %w", err)
	}
	return user, nil
}

// GetBySub retrieves a user by Keycloak subject
func (s *UserStore) GetBySub(ctx context.Context, sub string) (*models.User, error) {
	user := &models.User{}
	err := s.pool.QueryRow(ctx, `
		SELECT id, keycloak_sub, email, display_name, avatar_url, status, created_at, last_login_at
		FROM users WHERE keycloak_sub = $1
	`, sub).Scan(
		&user.ID, &user.Subject, &user.Email, &user.DisplayName,
		&user.AvatarURL, &user.Status, &user.CreatedAt, &user.LastLoginAt,
	)
	if err != nil {
		return nil, fmt.Errorf("get user by sub: %w", err)
	}

	return user, nil
}
