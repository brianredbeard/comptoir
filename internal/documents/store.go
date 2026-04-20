package documents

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

type Store struct {
	pool PoolInterface
}

func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

func (s *Store) Create(ctx context.Context, doc *models.Document) error {
	return s.pool.QueryRow(ctx, `
		INSERT INTO documents (workspace_id, filename, mime_type, size_bytes, storage_path, status, uploaded_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id, created_at
	`, doc.WorkspaceID, doc.Filename, doc.MimeType, doc.SizeBytes, doc.StoragePath, doc.Status, doc.UploadedBy,
	).Scan(&doc.ID, &doc.CreatedAt)
}

func (s *Store) GetByID(ctx context.Context, id uuid.UUID) (*models.Document, error) {
	doc := &models.Document{}
	err := s.pool.QueryRow(ctx, `
		SELECT id, workspace_id, filename, mime_type, size_bytes, storage_path, status, chunk_count, uploaded_by, created_at
		FROM documents WHERE id = $1
	`, id).Scan(&doc.ID, &doc.WorkspaceID, &doc.Filename, &doc.MimeType, &doc.SizeBytes,
		&doc.StoragePath, &doc.Status, &doc.ChunkCount, &doc.UploadedBy, &doc.CreatedAt)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get document: %w", err)
	}
	return doc, nil
}

func (s *Store) ListByWorkspace(ctx context.Context, workspaceID uuid.UUID) ([]*models.Document, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, workspace_id, filename, mime_type, size_bytes, storage_path, status, chunk_count, uploaded_by, created_at
		FROM documents WHERE workspace_id = $1 ORDER BY created_at DESC
	`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var docs []*models.Document
	for rows.Next() {
		doc := &models.Document{}
		if err := rows.Scan(&doc.ID, &doc.WorkspaceID, &doc.Filename, &doc.MimeType, &doc.SizeBytes,
			&doc.StoragePath, &doc.Status, &doc.ChunkCount, &doc.UploadedBy, &doc.CreatedAt); err != nil {
			return nil, err
		}
		docs = append(docs, doc)
	}
	return docs, rows.Err()
}

func (s *Store) UpdateStatus(ctx context.Context, id uuid.UUID, status string, chunkCount int) error {
	_, err := s.pool.Exec(ctx, `UPDATE documents SET status=$2, chunk_count=$3 WHERE id=$1`, id, status, chunkCount)
	return err
}

func (s *Store) Delete(ctx context.Context, id uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM documents WHERE id = $1`, id)
	return err
}
