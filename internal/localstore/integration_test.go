package localstore

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/platform/db"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLocalStore_BasicConversationFlow(t *testing.T) {
	ctx := context.Background()

	// Create in-memory SQLite database
	sqliteDB, err := db.NewSQLiteDB(ctx, ":memory:")
	require.NoError(t, err)
	defer sqliteDB.Close()

	// Run migrations
	migrations := []string{
		`CREATE TABLE local_users (subject TEXT PRIMARY KEY, username TEXT UNIQUE, email TEXT, display_name TEXT, password_hash TEXT, created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE TABLE workspaces (id TEXT PRIMARY KEY, owner_id TEXT, name TEXT, description TEXT, cost_center TEXT, created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE TABLE conversations (id TEXT PRIMARY KEY, owner_id TEXT, workspace_id TEXT, title TEXT, model_id TEXT, system_prompt TEXT, metadata TEXT, created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP, updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP)`,
		`CREATE TABLE messages (id TEXT PRIMARY KEY, conversation_id TEXT, parent_id TEXT, role TEXT, content TEXT, model_id TEXT, token_count INTEGER, tool_calls TEXT, created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP, deleted_at TIMESTAMP)`,
		`CREATE TABLE shares (id TEXT PRIMARY KEY, conversation_id TEXT, message_id TEXT, token TEXT UNIQUE, visibility TEXT, created_by TEXT, created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP, expires_at TIMESTAMP)`,
		`CREATE TABLE prompt_templates (id TEXT PRIMARY KEY, workspace_id TEXT, name TEXT, content TEXT, variables TEXT, tags TEXT, is_enabled BOOLEAN, version INTEGER, created_by TEXT, created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP)`,
	}

	for _, migration := range migrations {
		_, err := sqliteDB.ExecContext(ctx, migration)
		require.NoError(t, err)
	}

	// Create stores
	convStore := NewConversationStore(sqliteDB.DB)
	msgStore := NewMessageStore(sqliteDB.DB)
	wsStore := NewWorkspaceStore(sqliteDB.DB)

	userID := uuid.New()

	t.Run("create personal workspace", func(t *testing.T) {
		ws := &models.Workspace{
			OwnerID:     &userID,
			Name:        "Personal",
			Description: "Personal workspace",
		}

		err := wsStore.Create(ctx, ws)
		require.NoError(t, err)
		assert.NotEqual(t, uuid.Nil, ws.ID)

		// Retrieve it
		retrieved, err := wsStore.GetPersonalWorkspace(ctx, userID)
		require.NoError(t, err)
		assert.Equal(t, ws.ID, retrieved.ID)
		assert.Equal(t, "Personal", retrieved.Name)
	})

	t.Run("create conversation", func(t *testing.T) {
		conv := &models.Conversation{
			OwnerID: userID,
			Title:   "Test Conversation",
			ModelID: "gpt-4",
		}

		err := convStore.Create(ctx, conv)
		require.NoError(t, err)
		assert.NotEqual(t, uuid.Nil, conv.ID)

		// Retrieve it
		retrieved, err := convStore.GetByID(ctx, conv.ID)
		require.NoError(t, err)
		assert.Equal(t, "Test Conversation", retrieved.Title)
	})

	t.Run("send message", func(t *testing.T) {
		// Create conversation first
		conv := &models.Conversation{
			OwnerID: userID,
			Title:   "Chat",
			ModelID: "gpt-4",
		}
		convStore.Create(ctx, conv)

		msg := &models.Message{
			ConversationID: conv.ID,
			Role:           "user",
			Content:        "Hello",
		}

		err := msgStore.Create(ctx, msg)
		require.NoError(t, err)
		assert.NotEqual(t, uuid.Nil, msg.ID)

		// List messages
		messages, err := msgStore.ListByConversation(ctx, conv.ID, nil, 50)
		require.NoError(t, err)
		assert.Len(t, messages, 1)
		assert.Equal(t, "Hello", messages[0].Content)
	})

	t.Run("list conversations", func(t *testing.T) {
		convs, err := convStore.List(ctx, userID, nil, 10)
		require.NoError(t, err)
		assert.GreaterOrEqual(t, len(convs), 2, "should have at least 2 conversations from previous tests")
	})
}
