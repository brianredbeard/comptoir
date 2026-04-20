package feedback

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/require"
)

func TestVoteStore_Upsert_Create(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &VoteStore{pool: mock}
	ctx := context.Background()

	messageID := uuid.New()
	userID := uuid.New()
	voteID := uuid.New()
	now := time.Now()

	vote := &models.MessageVote{
		MessageID: messageID,
		UserID:    userID,
		Vote:      "up",
	}

	rows := pgxmock.NewRows([]string{"id", "created_at"}).
		AddRow(voteID, now)
	mock.ExpectQuery("INSERT INTO message_votes").
		WithArgs(messageID, userID, "up", (*string)(nil), (*string)(nil)).
		WillReturnRows(rows)

	err = store.Upsert(ctx, vote)
	require.NoError(t, err)
	require.Equal(t, voteID, vote.ID)
	require.Equal(t, now, vote.CreatedAt)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestVoteStore_Upsert_Update(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &VoteStore{pool: mock}
	ctx := context.Background()

	messageID := uuid.New()
	userID := uuid.New()
	voteID := uuid.New()
	now := time.Now()
	category := "inaccurate"
	feedback := "This answer is wrong"

	vote := &models.MessageVote{
		MessageID: messageID,
		UserID:    userID,
		Vote:      "down",
		Category:  &category,
		Feedback:  &feedback,
	}

	rows := pgxmock.NewRows([]string{"id", "created_at"}).
		AddRow(voteID, now)
	mock.ExpectQuery("INSERT INTO message_votes").
		WithArgs(messageID, userID, "down", &category, &feedback).
		WillReturnRows(rows)

	err = store.Upsert(ctx, vote)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestVoteStore_GetByMessageAndUser(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &VoteStore{pool: mock}
	ctx := context.Background()

	messageID := uuid.New()
	userID := uuid.New()
	voteID := uuid.New()
	now := time.Now()

	rows := pgxmock.NewRows([]string{"id", "message_id", "user_id", "vote", "category", "feedback", "created_at"}).
		AddRow(voteID, messageID, userID, "up", nil, nil, now)
	mock.ExpectQuery("SELECT (.+) FROM message_votes WHERE message_id").
		WithArgs(messageID, userID).
		WillReturnRows(rows)

	vote, err := store.GetByMessageAndUser(ctx, messageID, userID)
	require.NoError(t, err)
	require.Equal(t, voteID, vote.ID)
	require.Equal(t, "up", vote.Vote)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestVoteStore_Delete(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &VoteStore{pool: mock}
	ctx := context.Background()

	messageID := uuid.New()
	userID := uuid.New()

	mock.ExpectExec("DELETE FROM message_votes WHERE message_id").
		WithArgs(messageID, userID).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))

	err = store.Delete(ctx, messageID, userID)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestVoteStore_GetByMessageAndUser_NotFound(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &VoteStore{pool: mock}
	ctx := context.Background()

	messageID := uuid.New()
	userID := uuid.New()

	mock.ExpectQuery("SELECT (.+) FROM message_votes WHERE message_id").
		WithArgs(messageID, userID).
		WillReturnError(pgx.ErrNoRows)

	vote, err := store.GetByMessageAndUser(ctx, messageID, userID)
	require.Nil(t, vote)
	require.NoError(t, err) // Not found is not an error
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestFlagStore_Create(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &FlagStore{pool: mock}
	ctx := context.Background()

	messageID := uuid.New()
	reporterID := uuid.New()
	flagID := uuid.New()
	now := time.Now()
	reason := "Inappropriate content"

	flag := &models.MessageFlag{
		MessageID:  messageID,
		ReporterID: reporterID,
		Reason:     &reason,
		Status:     "pending",
	}

	rows := pgxmock.NewRows([]string{"id", "created_at"}).
		AddRow(flagID, now)
	mock.ExpectQuery("INSERT INTO message_flags").
		WithArgs(messageID, reporterID, &reason).
		WillReturnRows(rows)

	err = store.Create(ctx, flag)
	require.NoError(t, err)
	require.Equal(t, flagID, flag.ID)
	require.Equal(t, now, flag.CreatedAt)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestFlagStore_ListByStatus(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &FlagStore{pool: mock}
	ctx := context.Background()

	messageID := uuid.New()
	reporterID := uuid.New()
	flagID := uuid.New()
	convID := uuid.New()
	now := time.Now()
	reason := "Test reason"

	rows := pgxmock.NewRows([]string{
		"id", "message_id", "reporter_id", "reason", "status", "resolved_by", "resolved_note", "created_at", "resolved_at",
		"message_content", "conversation_id", "conversation_title", "reporter_email", "model_id",
	}).AddRow(
		flagID, messageID, reporterID, &reason, "pending", nil, nil, now, nil,
		"Test message", convID.String(), "Test Conv", "reporter@example.com", "gpt-4",
	)

	mock.ExpectQuery("SELECT (.+) FROM message_flags f JOIN messages m ON f.message_id = m.id JOIN conversations c ON m.conversation_id = c.id JOIN users u ON f.reporter_id = u.id WHERE f.status").
		WithArgs("pending", 20, 0).
		WillReturnRows(rows)

	flags, err := store.ListByStatus(ctx, "pending", 20, 0)
	require.NoError(t, err)
	require.Len(t, flags, 1)
	require.Equal(t, "pending", flags[0].Status)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestFlagStore_Resolve(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &FlagStore{pool: mock}
	ctx := context.Background()

	flagID := uuid.New()
	resolvedBy := uuid.New()
	note := "False positive"

	mock.ExpectExec("UPDATE message_flags SET status").
		WithArgs("dismissed", &resolvedBy, &note, flagID).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.Resolve(ctx, flagID, "dismissed", &resolvedBy, &note)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

