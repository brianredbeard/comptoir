package localstore

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/models"
)

// ShareStore implements share storage using SQLite
type ShareStore struct {
	db *sql.DB
}

// NewShareStore creates a SQLite-backed share store
func NewShareStore(db *sql.DB) *ShareStore {
	return &ShareStore{db: db}
}

// Create inserts a new share
func (s *ShareStore) Create(ctx context.Context, share *models.SharedLink) error {
	share.ID = uuid.New()

	var expiresAt sql.NullTime
	if share.ExpiresAt != nil {
		expiresAt = sql.NullTime{Time: *share.ExpiresAt, Valid: true}
	}

	var msgID sql.NullString
	if share.MessageID != nil {
		msgID = sql.NullString{String: share.MessageID.String(), Valid: true}
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO shares (id, conversation_id, message_id, token, visibility, created_by, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, datetime('now'), ?)
	`, share.ID, share.ConversationID, msgID, share.Token, share.Visibility, share.CreatedBy, expiresAt)

	if err != nil {
		return fmt.Errorf("insert share: %w", err)
	}

	return nil
}

// GetByToken retrieves a share by its public token
func (s *ShareStore) GetByToken(ctx context.Context, token string) (*models.SharedLink, error) {
	share := &models.SharedLink{}
	var expiresAt sql.NullTime
	var messageID sql.NullString

	err := s.db.QueryRowContext(ctx, `
		SELECT id, conversation_id, message_id, token, visibility, created_by, created_at, expires_at
		FROM shares WHERE token = ?
	`, token).Scan(&share.ID, &share.ConversationID, &messageID, &share.Token, &share.Visibility, &share.CreatedBy, &share.CreatedAt, &expiresAt)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get share by token: %w", err)
	}

	if messageID.Valid {
		msgID, _ := uuid.Parse(messageID.String)
		share.MessageID = &msgID
	}

	if expiresAt.Valid {
		share.ExpiresAt = &expiresAt.Time
	}

	return share, nil
}

// ListByConversation retrieves all shares for a conversation
func (s *ShareStore) ListByConversation(ctx context.Context, conversationID uuid.UUID) ([]*models.SharedLink, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, conversation_id, message_id, token, visibility, created_by, created_at, expires_at
		FROM shares WHERE conversation_id = ?
		ORDER BY created_at DESC
	`, conversationID)
	if err != nil {
		return nil, fmt.Errorf("list shares: %w", err)
	}
	defer rows.Close()

	var shares []*models.SharedLink
	for rows.Next() {
		share := &models.SharedLink{}
		var expiresAt sql.NullTime
		var messageID sql.NullString

		err := rows.Scan(&share.ID, &share.ConversationID, &messageID, &share.Token, &share.Visibility, &share.CreatedBy, &share.CreatedAt, &expiresAt)
		if err != nil {
			return nil, err
		}

		if messageID.Valid {
			msgID, _ := uuid.Parse(messageID.String)
			share.MessageID = &msgID
		}

		if expiresAt.Valid {
			share.ExpiresAt = &expiresAt.Time
		}

		shares = append(shares, share)
	}

	return shares, rows.Err()
}

// GetByID retrieves a share by its ID
func (s *ShareStore) GetByID(ctx context.Context, id uuid.UUID) (*models.SharedLink, error) {
	share := &models.SharedLink{}
	var expiresAt sql.NullTime
	var messageID sql.NullString

	err := s.db.QueryRowContext(ctx, `
		SELECT id, conversation_id, message_id, token, visibility, created_by, created_at, expires_at
		FROM shares WHERE id = ?
	`, id).Scan(&share.ID, &share.ConversationID, &messageID, &share.Token, &share.Visibility, &share.CreatedBy, &share.CreatedAt, &expiresAt)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get share by id: %w", err)
	}

	if messageID.Valid {
		msgID, _ := uuid.Parse(messageID.String)
		share.MessageID = &msgID
	}
	if expiresAt.Valid {
		share.ExpiresAt = &expiresAt.Time
	}

	return share, nil
}

// Delete removes a share
func (s *ShareStore) Delete(ctx context.Context, id uuid.UUID) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM shares WHERE id = ?`, id)
	return err
}
