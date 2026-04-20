package saved

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redhat/chatplatform/pkg/models"
)

// PoolInterface abstracts pgxpool for testing
type PoolInterface interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Store handles saved_queries table persistence
type Store struct {
	pool PoolInterface
}

// NewStore creates a new saved queries store
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Create inserts a new saved query
func (s *Store) Create(ctx context.Context, query *models.SavedQuery) error {
	q := `
		INSERT INTO saved_queries (user_id, name, content, is_pinned)
		VALUES ($1, $2, $3, $4)
		RETURNING id, created_at
	`
	err := s.pool.QueryRow(
		ctx,
		q,
		query.UserID,
		query.Name,
		query.Content,
		query.IsPinned,
	).Scan(&query.ID, &query.CreatedAt)
	if err != nil {
		return fmt.Errorf("creating saved query: %w", err)
	}
	return nil
}

// ListByUser returns all saved queries for a user
func (s *Store) ListByUser(ctx context.Context, userID uuid.UUID) ([]*models.SavedQuery, error) {
	q := `
		SELECT id, user_id, name, content, is_pinned, created_at
		FROM saved_queries
		WHERE user_id = $1
		ORDER BY created_at DESC
	`
	rows, err := s.pool.Query(ctx, q, userID)
	if err != nil {
		return nil, fmt.Errorf("listing saved queries: %w", err)
	}
	defer rows.Close()

	var queries []*models.SavedQuery
	for rows.Next() {
		query := &models.SavedQuery{}
		err := rows.Scan(
			&query.ID,
			&query.UserID,
			&query.Name,
			&query.Content,
			&query.IsPinned,
			&query.CreatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scanning saved query: %w", err)
		}
		queries = append(queries, query)
	}
	return queries, nil
}

// ListPinnedByUser returns pinned saved queries for a user
func (s *Store) ListPinnedByUser(ctx context.Context, userID uuid.UUID) ([]*models.SavedQuery, error) {
	q := `
		SELECT id, user_id, name, content, is_pinned, created_at
		FROM saved_queries
		WHERE user_id = $1 AND is_pinned = $2
		ORDER BY created_at DESC
	`
	rows, err := s.pool.Query(ctx, q, userID, true)
	if err != nil {
		return nil, fmt.Errorf("listing pinned queries: %w", err)
	}
	defer rows.Close()

	var queries []*models.SavedQuery
	for rows.Next() {
		query := &models.SavedQuery{}
		err := rows.Scan(
			&query.ID,
			&query.UserID,
			&query.Name,
			&query.Content,
			&query.IsPinned,
			&query.CreatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scanning saved query: %w", err)
		}
		queries = append(queries, query)
	}
	return queries, nil
}

// Update modifies a saved query's name and pin status
func (s *Store) Update(ctx context.Context, id, userID uuid.UUID, name string, isPinned bool) error {
	q := `
		UPDATE saved_queries
		SET name = $1, is_pinned = $2
		WHERE id = $3 AND user_id = $4
	`
	_, err := s.pool.Exec(ctx, q, name, isPinned, id, userID)
	if err != nil {
		return fmt.Errorf("updating saved query: %w", err)
	}
	return nil
}

// Delete removes a saved query
func (s *Store) Delete(ctx context.Context, id, userID uuid.UUID) error {
	q := `DELETE FROM saved_queries WHERE id = $1 AND user_id = $2`
	_, err := s.pool.Exec(ctx, q, id, userID)
	if err != nil {
		return fmt.Errorf("deleting saved query: %w", err)
	}
	return nil
}
