package models

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUser_JSONSerialization(t *testing.T) {
	t.Run("marshal and unmarshal preserves all fields", func(t *testing.T) {
		now := time.Now().UTC().Truncate(time.Millisecond)
		lastLogin := now.Add(-24 * time.Hour)
		avatarURL := "https://example.com/avatar.jpg"
		budget := 100.50

		user := &User{
			ID:                uuid.New(),
			KeycloakSub:       "auth0|12345",
			Email:             "alice@example.com",
			DisplayName:       "Alice Smith",
			AvatarURL:         &avatarURL,
			Status:            "active",
			DefaultCostCenter: "eng-team",
			MonthlyBudgetUSD:  &budget,
			BudgetResetDay:    1,
			CreatedAt:         now,
			LastLoginAt:       &lastLogin,
			Groups:            []string{"engineering", "admins"},
		}

		data, err := json.Marshal(user)
		require.NoError(t, err)

		var decoded User
		err = json.Unmarshal(data, &decoded)
		require.NoError(t, err)

		assert.Equal(t, user.ID, decoded.ID)
		assert.Equal(t, user.KeycloakSub, decoded.KeycloakSub)
		assert.Equal(t, user.Email, decoded.Email)
		assert.Equal(t, user.DisplayName, decoded.DisplayName)
		require.NotNil(t, decoded.AvatarURL)
		assert.Equal(t, *user.AvatarURL, *decoded.AvatarURL)
		assert.Equal(t, user.Status, decoded.Status)
		assert.Equal(t, user.DefaultCostCenter, decoded.DefaultCostCenter)
		require.NotNil(t, decoded.MonthlyBudgetUSD)
		assert.Equal(t, *user.MonthlyBudgetUSD, *decoded.MonthlyBudgetUSD)
		assert.Equal(t, user.BudgetResetDay, decoded.BudgetResetDay)
		assert.True(t, user.CreatedAt.Equal(decoded.CreatedAt))
		require.NotNil(t, decoded.LastLoginAt)
		assert.True(t, user.LastLoginAt.Equal(*decoded.LastLoginAt))
		assert.Equal(t, user.Groups, decoded.Groups)
	})

	t.Run("omits optional fields when nil or empty", func(t *testing.T) {
		user := &User{
			ID:             uuid.New(),
			KeycloakSub:    "sub-123",
			Email:          "test@example.com",
			DisplayName:    "Test",
			Status:         "active",
			BudgetResetDay: 1,
			CreatedAt:      time.Now().UTC(),
			// AvatarURL, MonthlyBudgetUSD, LastLoginAt, Groups omitted
		}

		data, err := json.Marshal(user)
		require.NoError(t, err)

		var jsonMap map[string]any
		err = json.Unmarshal(data, &jsonMap)
		require.NoError(t, err)

		_, hasAvatar := jsonMap["avatar_url"]
		_, hasBudget := jsonMap["monthly_budget_usd"]
		_, hasLastLogin := jsonMap["last_login_at"]
		_, hasGroups := jsonMap["groups"]

		assert.False(t, hasAvatar, "avatar_url should be omitted when nil")
		assert.False(t, hasBudget, "monthly_budget_usd should be omitted when nil")
		assert.False(t, hasLastLogin, "last_login_at should be omitted when nil")
		assert.False(t, hasGroups, "groups should be omitted when empty")
	})
}

func TestConversation_JSONSerialization(t *testing.T) {
	t.Run("marshal and unmarshal preserves all fields", func(t *testing.T) {
		now := time.Now().UTC().Truncate(time.Millisecond)
		wsID := uuid.New()
		metadata := json.RawMessage(`{"key": "value", "count": 42}`)

		conv := &Conversation{
			ID:           uuid.New(),
			WorkspaceID:  &wsID,
			OwnerID:      uuid.New(),
			Title:        "Test Conversation",
			ModelID:      "gpt-4",
			SystemPrompt: "You are a helpful assistant",
			Metadata:     metadata,
			CreatedAt:    now,
			UpdatedAt:    now,
		}

		data, err := json.Marshal(conv)
		require.NoError(t, err)

		var decoded Conversation
		err = json.Unmarshal(data, &decoded)
		require.NoError(t, err)

		assert.Equal(t, conv.ID, decoded.ID)
		require.NotNil(t, decoded.WorkspaceID)
		assert.Equal(t, *conv.WorkspaceID, *decoded.WorkspaceID)
		assert.Equal(t, conv.OwnerID, decoded.OwnerID)
		assert.Equal(t, conv.Title, decoded.Title)
		assert.Equal(t, conv.ModelID, decoded.ModelID)
		assert.Equal(t, conv.SystemPrompt, decoded.SystemPrompt)
		assert.JSONEq(t, string(conv.Metadata), string(decoded.Metadata))
		assert.True(t, conv.CreatedAt.Equal(decoded.CreatedAt))
		assert.True(t, conv.UpdatedAt.Equal(decoded.UpdatedAt))
	})

	t.Run("omits optional fields when nil or empty", func(t *testing.T) {
		conv := &Conversation{
			ID:        uuid.New(),
			OwnerID:   uuid.New(),
			Title:     "Test",
			ModelID:   "gpt-4",
			CreatedAt: time.Now().UTC(),
			UpdatedAt: time.Now().UTC(),
			// WorkspaceID, SystemPrompt, Metadata omitted
		}

		data, err := json.Marshal(conv)
		require.NoError(t, err)

		var jsonMap map[string]any
		err = json.Unmarshal(data, &jsonMap)
		require.NoError(t, err)

		_, hasWorkspace := jsonMap["workspace_id"]
		_, hasSystemPrompt := jsonMap["system_prompt"]
		_, hasMetadata := jsonMap["metadata"]

		assert.False(t, hasWorkspace, "workspace_id should be omitted when nil")
		assert.False(t, hasSystemPrompt, "system_prompt should be omitted when empty")
		assert.False(t, hasMetadata, "metadata should be omitted when nil")
	})

	t.Run("handles json.RawMessage correctly", func(t *testing.T) {
		conv := &Conversation{
			ID:        uuid.New(),
			OwnerID:   uuid.New(),
			Title:     "Test",
			ModelID:   "gpt-4",
			Metadata:  json.RawMessage(`{"nested": {"key": "value"}}`),
			CreatedAt: time.Now().UTC(),
			UpdatedAt: time.Now().UTC(),
		}

		data, err := json.Marshal(conv)
		require.NoError(t, err)

		var decoded Conversation
		err = json.Unmarshal(data, &decoded)
		require.NoError(t, err)

		// json.RawMessage should preserve the exact JSON
		var original, decodedMeta map[string]any
		err = json.Unmarshal(conv.Metadata, &original)
		require.NoError(t, err)
		err = json.Unmarshal(decoded.Metadata, &decodedMeta)
		require.NoError(t, err)

		assert.Equal(t, original, decodedMeta)
	})
}

func TestMessage_JSONSerialization(t *testing.T) {
	t.Run("marshal and unmarshal preserves all fields", func(t *testing.T) {
		now := time.Now().UTC().Truncate(time.Millisecond)
		deletedAt := now.Add(1 * time.Hour)
		parentID := uuid.New()
		toolCalls := json.RawMessage(`[{"name": "search", "args": {}}]`)
		tokens := 150

		msg := &Message{
			ID:             uuid.New(),
			ConversationID: uuid.New(),
			ParentID:       &parentID,
			Role:           "assistant",
			Content:        "Hello, how can I help?",
			ModelID:        "gpt-4-turbo",
			TokenCount:     &tokens,
			ToolCalls:      toolCalls,
			CreatedAt:      now,
			DeletedAt:      &deletedAt,
		}

		data, err := json.Marshal(msg)
		require.NoError(t, err)

		var decoded Message
		err = json.Unmarshal(data, &decoded)
		require.NoError(t, err)

		assert.Equal(t, msg.ID, decoded.ID)
		assert.Equal(t, msg.ConversationID, decoded.ConversationID)
		require.NotNil(t, decoded.ParentID)
		assert.Equal(t, *msg.ParentID, *decoded.ParentID)
		assert.Equal(t, msg.Role, decoded.Role)
		assert.Equal(t, msg.Content, decoded.Content)
		assert.Equal(t, msg.ModelID, decoded.ModelID)
		require.NotNil(t, decoded.TokenCount)
		assert.Equal(t, *msg.TokenCount, *decoded.TokenCount)
		assert.JSONEq(t, string(msg.ToolCalls), string(decoded.ToolCalls))
		assert.True(t, msg.CreatedAt.Equal(decoded.CreatedAt))
		require.NotNil(t, decoded.DeletedAt)
		assert.True(t, msg.DeletedAt.Equal(*decoded.DeletedAt))
	})
}

func TestWorkspace_JSONSerialization(t *testing.T) {
	t.Run("marshal and unmarshal preserves all fields", func(t *testing.T) {
		now := time.Now().UTC().Truncate(time.Millisecond)
		costCenter := "engineering"
		description := "Team collaboration space"

		ws := &Workspace{
			ID:          uuid.New(),
			OwnerID:     uuid.New(),
			Name:        "Team Workspace",
			Description: description,
			CostCenter:  &costCenter,
			CreatedAt:   now,
		}

		data, err := json.Marshal(ws)
		require.NoError(t, err)

		var decoded Workspace
		err = json.Unmarshal(data, &decoded)
		require.NoError(t, err)

		assert.Equal(t, ws.ID, decoded.ID)
		assert.Equal(t, ws.OwnerID, decoded.OwnerID)
		assert.Equal(t, ws.Name, decoded.Name)
		assert.Equal(t, ws.Description, decoded.Description)
		require.NotNil(t, decoded.CostCenter)
		assert.Equal(t, *ws.CostCenter, *decoded.CostCenter)
		assert.True(t, ws.CreatedAt.Equal(decoded.CreatedAt))
	})

	t.Run("omits optional fields when nil or empty", func(t *testing.T) {
		ws := &Workspace{
			ID:        uuid.New(),
			OwnerID:   uuid.New(),
			Name:      "Personal",
			CreatedAt: time.Now().UTC(),
			// Description empty, CostCenter nil
		}

		data, err := json.Marshal(ws)
		require.NoError(t, err)

		var jsonMap map[string]any
		err = json.Unmarshal(data, &jsonMap)
		require.NoError(t, err)

		_, hasCostCenter := jsonMap["cost_center"]
		_, hasDescription := jsonMap["description"]
		assert.False(t, hasCostCenter, "cost_center should be omitted when nil")
		assert.False(t, hasDescription, "description should be omitted when empty")
	})
}
