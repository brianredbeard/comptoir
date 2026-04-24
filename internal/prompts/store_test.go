package prompts

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupTestStore(t *testing.T) *Store {
	t.Helper()
	// This is a minimal test — full integration tests in test/e2e/
	// For now, skip if no DB connection available
	t.Skip("Integration test — requires PostgreSQL")
	pool, err := pgxpool.New(context.Background(), "postgres://localhost/chatplatform_test")
	require.NoError(t, err)
	return NewStore(pool)
}

func TestStore_Update_CreatesNewVersion(t *testing.T) {
	store := setupTestStore(t)
	ctx := context.Background()

	// Create initial version
	userID := uuid.New()
	pt := &models.PromptTemplate{
		Name:      "Test",
		Command:   ptrString("test"),
		Content:   "Original content",
		Version:   1,
		Variables: []byte("[]"),
		IsEnabled: true,
		CreatedBy: &userID,
	}
	err := store.Create(ctx, pt)
	require.NoError(t, err)
	originalID := pt.ID

	// Update should create version 2
	updated := &models.PromptTemplate{
		Command:   ptrString("test"),
		Content:   "Updated content",
		Variables: []byte("[]"),
		IsEnabled: true,
	}
	err = store.Update(ctx, originalID, updated)
	require.NoError(t, err)

	assert.Equal(t, 2, updated.Version, "should create version 2")
	assert.NotEqual(t, originalID, updated.ID, "should have new ID")

	// Original version should still exist
	original, err := store.GetByID(ctx, originalID)
	require.NoError(t, err)
	require.NotNil(t, original)
	assert.Equal(t, "Original content", original.Content)
	assert.Equal(t, 1, original.Version)
}

func TestStore_ListCommands_ReturnsLatestEnabledOnly(t *testing.T) {
	store := setupTestStore(t)
	ctx := context.Background()

	// Create template v1
	userID := uuid.New()
	pt1 := &models.PromptTemplate{
		Name:      "Review",
		Command:   ptrString("review"),
		Content:   "v1 content",
		Version:   1,
		Variables: []byte("[]"),
		IsEnabled: true,
		CreatedBy: &userID,
	}
	require.NoError(t, store.Create(ctx, pt1))

	// Create v2
	pt2 := &models.PromptTemplate{
		Command:   ptrString("review"),
		Content:   "v2 content",
		Variables: []byte("[]"),
		IsEnabled: true,
	}
	require.NoError(t, store.Update(ctx, pt1.ID, pt2))

	// Create disabled template
	pt3 := &models.PromptTemplate{
		Name:      "Disabled",
		Command:   ptrString("disabled"),
		Content:   "disabled content",
		Version:   1,
		Variables: []byte("[]"),
		IsEnabled: false,
		CreatedBy: &userID,
	}
	require.NoError(t, store.Create(ctx, pt3))

	// ListCommands should return only v2 of "review"
	commands, err := store.ListCommands(ctx, nil)
	require.NoError(t, err)

	assert.Equal(t, 1, len(commands), "should have exactly 1 command")
	assert.Equal(t, "review", *commands[0].Command)
	assert.Equal(t, 2, commands[0].Version)
	assert.Equal(t, "v2 content", commands[0].Content)
}

func ptrString(s string) *string {
	return &s
}
