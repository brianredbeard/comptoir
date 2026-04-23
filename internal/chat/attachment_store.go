package chat

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redhat/chatplatform/pkg/models"
)

// AttachmentPoolInterface abstracts pgxpool for testing
type AttachmentPoolInterface interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	Begin(ctx context.Context) (pgx.Tx, error)
}

type AttachmentStore struct {
	pool AttachmentPoolInterface
}

func NewAttachmentStore(pool *pgxpool.Pool) *AttachmentStore {
	return &AttachmentStore{pool: pool}
}

// Create creates a new attachment record
func (s *AttachmentStore) Create(ctx context.Context, att *models.Attachment) error {
	return s.pool.QueryRow(ctx, `
		INSERT INTO message_attachments (conversation_id, filename, mime_type, size_bytes, storage_path, category, extracted_content, metadata, mode, uploaded_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING id, created_at
	`, att.ConversationID, att.Filename, att.MimeType, att.SizeBytes, att.StoragePath, att.Category, att.ExtractedContent, att.Metadata, att.Mode, att.UploadedBy,
	).Scan(&att.ID, &att.CreatedAt)
}

// GetByID retrieves an attachment by ID
func (s *AttachmentStore) GetByID(ctx context.Context, id uuid.UUID) (*models.Attachment, error) {
	att := &models.Attachment{}
	err := s.pool.QueryRow(ctx, `
		SELECT id, message_id, conversation_id, filename, mime_type, size_bytes, storage_path, category, extracted_content, metadata, mode, uploaded_by, created_at
		FROM message_attachments WHERE id = $1
	`, id).Scan(&att.ID, &att.MessageID, &att.ConversationID, &att.Filename, &att.MimeType, &att.SizeBytes, &att.StoragePath, &att.Category, &att.ExtractedContent, &att.Metadata, &att.Mode, &att.UploadedBy, &att.CreatedAt)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get attachment: %w", err)
	}
	return att, nil
}

// ListByMessage returns all attachments for a message
func (s *AttachmentStore) ListByMessage(ctx context.Context, messageID uuid.UUID) ([]*models.Attachment, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, message_id, conversation_id, filename, mime_type, size_bytes, storage_path, category, extracted_content, metadata, mode, uploaded_by, created_at
		FROM message_attachments WHERE message_id = $1 ORDER BY created_at
	`, messageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var atts []*models.Attachment
	for rows.Next() {
		att := &models.Attachment{}
		if err := rows.Scan(&att.ID, &att.MessageID, &att.ConversationID, &att.Filename, &att.MimeType, &att.SizeBytes, &att.StoragePath, &att.Category, &att.ExtractedContent, &att.Metadata, &att.Mode, &att.UploadedBy, &att.CreatedAt); err != nil {
			return nil, err
		}
		atts = append(atts, att)
	}
	return atts, rows.Err()
}

// ListPending returns all unlinked attachments for a conversation (message_id IS NULL)
func (s *AttachmentStore) ListPending(ctx context.Context, conversationID uuid.UUID) ([]*models.Attachment, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, message_id, conversation_id, filename, mime_type, size_bytes, storage_path, category, extracted_content, metadata, mode, uploaded_by, created_at
		FROM message_attachments WHERE conversation_id = $1 AND message_id IS NULL ORDER BY created_at
	`, conversationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var atts []*models.Attachment
	for rows.Next() {
		att := &models.Attachment{}
		if err := rows.Scan(&att.ID, &att.MessageID, &att.ConversationID, &att.Filename, &att.MimeType, &att.SizeBytes, &att.StoragePath, &att.Category, &att.ExtractedContent, &att.Metadata, &att.Mode, &att.UploadedBy, &att.CreatedAt); err != nil {
			return nil, err
		}
		atts = append(atts, att)
	}
	return atts, rows.Err()
}

// LinkToMessage sets the message_id for pending attachments
func (s *AttachmentStore) LinkToMessage(ctx context.Context, attachmentIDs []uuid.UUID, messageID uuid.UUID) error {
	if len(attachmentIDs) == 0 {
		return nil
	}

	_, err := s.pool.Exec(ctx, `
		UPDATE message_attachments SET message_id = $1 WHERE id = ANY($2) AND message_id IS NULL
	`, messageID, attachmentIDs)
	return err
}

// UpdateMode changes the retrieval mode (full or rag) for an attachment
func (s *AttachmentStore) UpdateMode(ctx context.Context, id uuid.UUID, mode string) error {
	_, err := s.pool.Exec(ctx, `UPDATE message_attachments SET mode = $1 WHERE id = $2`, mode, id)
	return err
}

// Delete removes an attachment and its RAG chunks atomically
func (s *AttachmentStore) Delete(ctx context.Context, id uuid.UUID) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	// Delete RAG chunks first (child data)
	// Attachment-sourced documents use "attachment:<uuid>" as document_id
	docID := "attachment:" + id.String()
	_, err = tx.Exec(ctx, "DELETE FROM document_chunks WHERE document_id = $1", docID)
	if err != nil {
		return fmt.Errorf("delete attachment chunks: %w", err)
	}

	// Delete the attachment row
	_, err = tx.Exec(ctx, "DELETE FROM message_attachments WHERE id = $1", id)
	if err != nil {
		return fmt.Errorf("delete attachment: %w", err)
	}

	return tx.Commit(ctx)
}
