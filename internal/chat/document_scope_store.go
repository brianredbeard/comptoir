package chat

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PoolInterface abstracts pgxpool for testing
type PoolInterface interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// DocumentScopeStore persists focused document selections per message
type DocumentScopeStore struct {
	pool PoolInterface
}

// NewDocumentScopeStore creates a new store for message_document_scopes
func NewDocumentScopeStore(pool *pgxpool.Pool) *DocumentScopeStore {
	return &DocumentScopeStore{pool: pool}
}

// Save persists focused document IDs for a message
func (s *DocumentScopeStore) Save(ctx context.Context, messageID uuid.UUID, documentIDs []uuid.UUID) error {
	if len(documentIDs) == 0 {
		return nil
	}

	// Batch insert
	for _, docID := range documentIDs {
		_, err := s.pool.Exec(ctx,
			`INSERT INTO message_document_scopes (message_id, document_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
			messageID, docID,
		)
		if err != nil {
			return err
		}
	}
	return nil
}

// GetByMessage returns the focused document IDs for a message
func (s *DocumentScopeStore) GetByMessage(ctx context.Context, messageID uuid.UUID) ([]uuid.UUID, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT document_id FROM message_document_scopes WHERE message_id = $1`,
		messageID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
