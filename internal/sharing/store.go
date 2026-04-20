package sharing

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redhat/chatplatform/pkg/models"
)

// PoolInterface abstracts pgxpool for testing
type PoolInterface interface {
	Exec(ctx context.Context, sql string, arguments ...interface{}) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...interface{}) pgx.Row
	Query(ctx context.Context, sql string, args ...interface{}) (pgx.Rows, error)
}

// Store handles shared link persistence
type Store struct {
	pool PoolInterface
}

// NewStore creates a new sharing store
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// GenerateToken creates a cryptographically random URL-safe token
func GenerateToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generating random token: %w", err)
	}
	return base64.URLEncoding.WithPadding(base64.NoPadding).EncodeToString(b), nil
}

// Create inserts a new shared link
func (s *Store) Create(ctx context.Context, link *models.SharedLink) error {
	query := `
		INSERT INTO shared_links (conversation_id, message_id, created_by, token, visibility, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, created_at
	`
	err := s.pool.QueryRow(
		ctx,
		query,
		link.ConversationID,
		link.MessageID,
		link.CreatedBy,
		link.Token,
		link.Visibility,
		link.ExpiresAt,
	).Scan(&link.ID, &link.CreatedAt)
	if err != nil {
		return fmt.Errorf("creating shared link: %w", err)
	}
	return nil
}

// GetByID retrieves a shared link by its ID
func (s *Store) GetByID(ctx context.Context, id uuid.UUID) (*models.SharedLink, error) {
	query := `
		SELECT id, conversation_id, message_id, created_by, token, visibility, expires_at, created_at
		FROM shared_links
		WHERE id = $1
	`
	link := &models.SharedLink{}
	err := s.pool.QueryRow(ctx, query, id).Scan(
		&link.ID,
		&link.ConversationID,
		&link.MessageID,
		&link.CreatedBy,
		&link.Token,
		&link.Visibility,
		&link.ExpiresAt,
		&link.CreatedAt,
	)
	if err == pgx.ErrNoRows {
		return nil, fmt.Errorf("shared link not found")
	}
	if err != nil {
		return nil, fmt.Errorf("getting shared link: %w", err)
	}
	return link, nil
}

// GetByToken retrieves a shared link by its token
// Returns error if not found or expired
func (s *Store) GetByToken(ctx context.Context, token string) (*models.SharedLink, error) {
	query := `
		SELECT id, conversation_id, message_id, created_by, token, visibility, expires_at, created_at
		FROM shared_links
		WHERE token = $1
		AND (expires_at IS NULL OR expires_at > NOW())
	`
	link := &models.SharedLink{}
	err := s.pool.QueryRow(ctx, query, token).Scan(
		&link.ID,
		&link.ConversationID,
		&link.MessageID,
		&link.CreatedBy,
		&link.Token,
		&link.Visibility,
		&link.ExpiresAt,
		&link.CreatedAt,
	)
	if err == pgx.ErrNoRows {
		return nil, fmt.Errorf("shared link not found or expired")
	}
	if err != nil {
		return nil, fmt.Errorf("getting shared link: %w", err)
	}
	return link, nil
}

// ListByConversation returns all shared links for a conversation
func (s *Store) ListByConversation(ctx context.Context, conversationID uuid.UUID) ([]*models.SharedLink, error) {
	query := `
		SELECT id, conversation_id, message_id, created_by, token, visibility, expires_at, created_at
		FROM shared_links
		WHERE conversation_id = $1
		ORDER BY created_at DESC
	`
	rows, err := s.pool.Query(ctx, query, conversationID)
	if err != nil {
		return nil, fmt.Errorf("listing shared links: %w", err)
	}
	defer rows.Close()

	var links []*models.SharedLink
	for rows.Next() {
		link := &models.SharedLink{}
		err := rows.Scan(
			&link.ID,
			&link.ConversationID,
			&link.MessageID,
			&link.CreatedBy,
			&link.Token,
			&link.Visibility,
			&link.ExpiresAt,
			&link.CreatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scanning shared link: %w", err)
		}
		links = append(links, link)
	}
	return links, nil
}

// Delete removes a shared link
func (s *Store) Delete(ctx context.Context, id uuid.UUID) error {
	query := `DELETE FROM shared_links WHERE id = $1`
	_, err := s.pool.Exec(ctx, query, id)
	if err != nil {
		return fmt.Errorf("deleting shared link: %w", err)
	}
	return nil
}
