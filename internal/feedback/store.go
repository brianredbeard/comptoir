package feedback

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

// VoteStore handles message vote persistence
type VoteStore struct {
	pool PoolInterface
}

// NewVoteStore creates a new vote store
func NewVoteStore(pool *pgxpool.Pool) *VoteStore {
	return &VoteStore{pool: pool}
}

// Upsert creates or updates a vote (one vote per user per message)
func (s *VoteStore) Upsert(ctx context.Context, vote *models.MessageVote) error {
	query := `
		INSERT INTO message_votes (message_id, user_id, vote, category, feedback)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (message_id, user_id)
		DO UPDATE SET vote = EXCLUDED.vote, category = EXCLUDED.category, feedback = EXCLUDED.feedback
		RETURNING id, created_at
	`
	err := s.pool.QueryRow(
		ctx,
		query,
		vote.MessageID,
		vote.UserID,
		vote.Vote,
		vote.Category,
		vote.Feedback,
	).Scan(&vote.ID, &vote.CreatedAt)
	if err != nil {
		return fmt.Errorf("upserting vote: %w", err)
	}
	return nil
}

// GetByMessageAndUser retrieves a user's vote on a message
func (s *VoteStore) GetByMessageAndUser(ctx context.Context, messageID, userID uuid.UUID) (*models.MessageVote, error) {
	query := `
		SELECT id, message_id, user_id, vote, category, feedback, created_at
		FROM message_votes
		WHERE message_id = $1 AND user_id = $2
	`
	vote := &models.MessageVote{}
	err := s.pool.QueryRow(ctx, query, messageID, userID).Scan(
		&vote.ID,
		&vote.MessageID,
		&vote.UserID,
		&vote.Vote,
		&vote.Category,
		&vote.Feedback,
		&vote.CreatedAt,
	)
	if err == pgx.ErrNoRows {
		return nil, nil // Not found is not an error
	}
	if err != nil {
		return nil, fmt.Errorf("getting vote: %w", err)
	}
	return vote, nil
}

// Delete removes a user's vote
func (s *VoteStore) Delete(ctx context.Context, messageID, userID uuid.UUID) error {
	query := `DELETE FROM message_votes WHERE message_id = $1 AND user_id = $2`
	_, err := s.pool.Exec(ctx, query, messageID, userID)
	if err != nil {
		return fmt.Errorf("deleting vote: %w", err)
	}
	return nil
}

// FlagStore handles message flag persistence
type FlagStore struct {
	pool PoolInterface
}

// NewFlagStore creates a new flag store
func NewFlagStore(pool *pgxpool.Pool) *FlagStore {
	return &FlagStore{pool: pool}
}

// Create inserts a new moderation flag
func (s *FlagStore) Create(ctx context.Context, flag *models.MessageFlag) error {
	query := `
		INSERT INTO message_flags (message_id, reporter_id, reason)
		VALUES ($1, $2, $3)
		RETURNING id, created_at
	`
	err := s.pool.QueryRow(
		ctx,
		query,
		flag.MessageID,
		flag.ReporterID,
		flag.Reason,
	).Scan(&flag.ID, &flag.CreatedAt)
	if err != nil {
		return fmt.Errorf("creating flag: %w", err)
	}
	return nil
}

// ListByStatus returns flags filtered by status with pagination
func (s *FlagStore) ListByStatus(ctx context.Context, status string, limit, offset int) ([]*models.FlagWithContext, error) {
	query := `
		SELECT
			f.id, f.message_id, f.reporter_id, f.reason, f.status,
			f.resolved_by, f.resolved_note, f.created_at, f.resolved_at,
			m.content as message_content,
			c.id as conversation_id,
			c.title as conversation_title,
			u.email as reporter_email,
			m.model_id
		FROM message_flags f
		JOIN messages m ON f.message_id = m.id
		JOIN conversations c ON m.conversation_id = c.id
		JOIN users u ON f.reporter_id = u.id
		WHERE f.status = $1
		ORDER BY f.created_at DESC
		LIMIT $2 OFFSET $3
	`
	rows, err := s.pool.Query(ctx, query, status, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("listing flags: %w", err)
	}
	defer rows.Close()

	var flags []*models.FlagWithContext
	for rows.Next() {
		flag := &models.FlagWithContext{}
		err := rows.Scan(
			&flag.ID,
			&flag.MessageID,
			&flag.ReporterID,
			&flag.Reason,
			&flag.Status,
			&flag.ResolvedBy,
			&flag.ResolvedNote,
			&flag.CreatedAt,
			&flag.ResolvedAt,
			&flag.MessageContent,
			&flag.ConversationID,
			&flag.ConversationTitle,
			&flag.ReporterEmail,
			&flag.ModelID,
		)
		if err != nil {
			return nil, fmt.Errorf("scanning flag: %w", err)
		}
		flags = append(flags, flag)
	}
	return flags, nil
}

// Resolve updates a flag's status and resolution metadata
func (s *FlagStore) Resolve(ctx context.Context, id uuid.UUID, status string, resolvedBy *uuid.UUID, note *string) error {
	query := `
		UPDATE message_flags
		SET status = $1, resolved_by = $2, resolved_note = $3, resolved_at = NOW()
		WHERE id = $4
	`
	_, err := s.pool.Exec(ctx, query, status, resolvedBy, note, id)
	if err != nil {
		return fmt.Errorf("resolving flag: %w", err)
	}
	return nil
}
