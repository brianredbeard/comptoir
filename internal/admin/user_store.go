package admin

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redhat/chatplatform/pkg/models"
)

// UserStore handles user admin queries
type UserStore struct {
	pool ModelPool // interface (not concrete pool) so tests can inject a mock
}

// NewUserStore creates a new user store for admin
func NewUserStore(pool *pgxpool.Pool) *UserStore {
	return &UserStore{pool: pool}
}

// ListUsers returns all users
func (s *UserStore) ListUsers(ctx context.Context) ([]*models.User, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, keycloak_sub, email, COALESCE(display_name, '') AS display_name, avatar_url, status, created_at, last_login_at
		FROM users ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()

	var users []*models.User
	for rows.Next() {
		u := &models.User{}
		if err := rows.Scan(&u.ID, &u.Subject, &u.Email, &u.DisplayName, &u.AvatarURL, &u.Status, &u.CreatedAt, &u.LastLoginAt); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

// UpdateStatus changes a user's status (active, suspended, deleted)
func (s *UserStore) UpdateStatus(ctx context.Context, id uuid.UUID, status string) error {
	_, err := s.pool.Exec(ctx, `UPDATE users SET status = $2 WHERE id = $1`, id, status)
	if err != nil {
		return fmt.Errorf("update user status: %w", err)
	}
	return nil
}

// DeleteUser marks a user as deleted
func (s *UserStore) DeleteUser(ctx context.Context, id uuid.UUID) error {
	return s.UpdateStatus(ctx, id, "deleted")
}

// RevokeCredentials removes credentials that are not otherwise invalidated by
// the users.status check: personal access tokens are deleted and gateway keys
// owned by the user are disabled. Existing sessions remain but are rejected by
// the auth middleware while status is non-active.
func (s *UserStore) RevokeCredentials(ctx context.Context, userID uuid.UUID) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM personal_access_tokens WHERE user_id = $1`, userID); err != nil {
		return fmt.Errorf("revoke personal access tokens: %w", err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE gateway_keys SET enabled = false WHERE owner_user_id = $1`, userID); err != nil {
		return fmt.Errorf("disable gateway keys: %w", err)
	}
	return nil
}

// GetByIDs returns a map of users by their IDs for O(1) lookup
func (s *UserStore) GetByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]*models.User, error) {
	if len(ids) == 0 {
		return make(map[uuid.UUID]*models.User), nil
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id, email, COALESCE(display_name, '') AS display_name FROM users WHERE id = ANY($1)
	`, ids)
	if err != nil {
		return nil, fmt.Errorf("get users by IDs: %w", err)
	}
	defer rows.Close()

	result := make(map[uuid.UUID]*models.User)
	for rows.Next() {
		u := &models.User{}
		if err := rows.Scan(&u.ID, &u.Email, &u.DisplayName); err != nil {
			return nil, err
		}
		result[u.ID] = u
	}
	return result, rows.Err()
}

// UpdateUserProfile updates a user's default cost center
func (s *UserStore) UpdateUserProfile(ctx context.Context, userID uuid.UUID, defaultCostCenter string) error {
	_, err := s.pool.Exec(ctx, `UPDATE users SET default_cost_center = $2 WHERE id = $1`, userID, defaultCostCenter)
	if err != nil {
		return fmt.Errorf("update user profile: %w", err)
	}
	return nil
}

// FindActiveByEmail returns the active user whose email exactly matches (case-
// insensitive), or nil if none. Unlike SearchByEmail it does no substring
// matching, so it cannot be used to enumerate the user directory (TM-003).
func (s *UserStore) FindActiveByEmail(ctx context.Context, email string) (*models.User, error) {
	u := &models.User{}
	err := s.pool.QueryRow(ctx, `
		SELECT id, keycloak_sub, email, COALESCE(display_name, '') AS display_name, avatar_url, status, created_at, last_login_at
		FROM users
		WHERE lower(email) = lower($1) AND status = 'active'
	`, email).Scan(&u.ID, &u.Subject, &u.Email, &u.DisplayName, &u.AvatarURL, &u.Status, &u.CreatedAt, &u.LastLoginAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("find user by email: %w", err)
	}
	return u, nil
}

// SearchByEmail searches for users by email (ILIKE substring match)
func (s *UserStore) SearchByEmail(ctx context.Context, query string, limit int) ([]*models.User, error) {
	if len(query) < 3 {
		return []*models.User{}, nil
	}
	if limit <= 0 || limit > 50 {
		limit = 10
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id, keycloak_sub, email, COALESCE(display_name, '') AS display_name, avatar_url, status, created_at, last_login_at
		FROM users
		WHERE email ILIKE $1 AND status = 'active'
		ORDER BY email
		LIMIT $2
	`, "%"+query+"%", limit)
	if err != nil {
		return nil, fmt.Errorf("search users: %w", err)
	}
	defer rows.Close()

	var users []*models.User
	for rows.Next() {
		u := &models.User{}
		if err := rows.Scan(&u.ID, &u.Subject, &u.Email, &u.DisplayName, &u.AvatarURL, &u.Status, &u.CreatedAt, &u.LastLoginAt); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}
