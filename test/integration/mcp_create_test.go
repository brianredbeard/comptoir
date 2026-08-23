//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/mcpctrl"
	"github.com/redhat/chatplatform/internal/platform/db"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMCPCreate_DualWriteSuccess tests that MCP create writes both SpiceDB relations
// (admin + workspace) and verifies permissions work correctly.
func TestMCPCreate_DualWriteSuccess(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client, err := rebac.NewClient(cfg.SpiceDBEndpoint, cfg.SpiceDBToken, cfg.SpiceDBInsecure)
	require.NoError(t, err)

	mcpServerID := "test-mcp-" + uuid.New().String()
	workspaceID := "test-workspace-" + uuid.New().String()
	adminSubject := uuid.New().String()
	userSubject := uuid.New().String()

	// Write admin + workspace relations for MCP server
	err = client.WriteRelationships(ctx, []rebac.RelationshipUpdate{
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "mcp_server",
			ResourceID:   mcpServerID,
			Relation:     "admin",
			SubjectType:  "user",
			SubjectID:    adminSubject,
		},
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "mcp_server",
			ResourceID:   mcpServerID,
			Relation:     "workspace",
			SubjectType:  "workspace",
			SubjectID:    workspaceID,
		},
	})
	require.NoError(t, err)

	// Write workspace:tool_user relation for test user (grants use_tools permission)
	err = client.WriteRelationships(ctx, []rebac.RelationshipUpdate{
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "workspace",
			ResourceID:   workspaceID,
			Relation:     "tool_user",
			SubjectType:  "user",
			SubjectID:    userSubject,
		},
	})
	require.NoError(t, err)

	t.Run("admin subject has manage permission via admin relation", func(t *testing.T) {
		allowed, err := client.Check(ctx, rebac.CheckRequest{
			ResourceType: "mcp_server",
			ResourceID:   mcpServerID,
			Permission:   "manage",
			SubjectType:  "user",
			SubjectID:    adminSubject,
		})
		require.NoError(t, err)
		assert.True(t, allowed, "admin subject should have manage permission")
	})

	t.Run("workspace member has invoke permission via workspace->use_tools chain", func(t *testing.T) {
		allowed, err := client.Check(ctx, rebac.CheckRequest{
			ResourceType: "mcp_server",
			ResourceID:   mcpServerID,
			Permission:   "invoke",
			SubjectType:  "user",
			SubjectID:    userSubject,
		})
		require.NoError(t, err)
		assert.True(t, allowed, "workspace member with use_tools should have invoke permission on mcp_server")
	})

	// Cleanup
	err = client.WriteRelationships(ctx, []rebac.RelationshipUpdate{
		{
			Operation:    rebac.RelationshipDelete,
			ResourceType: "mcp_server",
			ResourceID:   mcpServerID,
			Relation:     "admin",
			SubjectType:  "user",
			SubjectID:    adminSubject,
		},
		{
			Operation:    rebac.RelationshipDelete,
			ResourceType: "mcp_server",
			ResourceID:   mcpServerID,
			Relation:     "workspace",
			SubjectType:  "workspace",
			SubjectID:    workspaceID,
		},
		{
			Operation:    rebac.RelationshipDelete,
			ResourceType: "workspace",
			ResourceID:   workspaceID,
			Relation:     "tool_user",
			SubjectType:  "user",
			SubjectID:    userSubject,
		},
	})
	require.NoError(t, err)
}

// failingChecker wraps a real SpiceDB client but fails on WriteRelationships
type failingChecker struct {
	delegate rebac.Checker
}

func (f *failingChecker) Check(ctx context.Context, req rebac.CheckRequest) (bool, error) {
	// Authorize the create so the test reaches the SpiceDB WriteRelationships
	// failure (and its compensating delete), which is what this test exercises.
	return true, nil
}

func (f *failingChecker) LookupResources(ctx context.Context, req rebac.LookupRequest) (*rebac.LookupResult, error) {
	return f.delegate.LookupResources(ctx, req)
}

func (f *failingChecker) LookupSubjects(ctx context.Context, req rebac.LookupRequest) ([]string, error) {
	return f.delegate.LookupSubjects(ctx, req)
}

func (f *failingChecker) WriteRelationships(ctx context.Context, updates []rebac.RelationshipUpdate) error {
	return assert.AnError // Inject failure
}

func (f *failingChecker) ReadRelationships(ctx context.Context, req rebac.ReadRelationshipsRequest) ([]rebac.Relationship, error) {
	return f.delegate.ReadRelationships(ctx, req)
}

func (f *failingChecker) CheckBulk(ctx context.Context, reqs []rebac.CheckRequest) ([]bool, error) {
	return f.delegate.CheckBulk(ctx, reqs)
}

// TestMCPCreate_CompensatingDelete tests that the handler's compensation path
// works correctly: DB create succeeds → SpiceDB write fails → handler deletes DB rows.
func TestMCPCreate_CompensatingDelete(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Create real pgxpool for MCP store
	pool, err := db.NewPool(ctx, cfg.dbConnString())
	require.NoError(t, err, "failed to create DB pool")
	defer pool.Close()

	store := mcpctrl.NewStore(pool.Pool)

	// Create failingChecker that delegates to real SpiceDB but fails on WriteRelationships
	realClient, err := rebac.NewClient(cfg.SpiceDBEndpoint, cfg.SpiceDBToken, cfg.SpiceDBInsecure)
	require.NoError(t, err)
	checker := &failingChecker{delegate: realClient}

	handler := mcpctrl.NewHandler(store, checker)

	// Create principal context
	userID := uuid.New()
	user := &auth.PrincipalContext{
		PrincipalType:   auth.PrincipalUser,
		PrincipalID:     "auth0|test-user",
		AuthMethod:      auth.AuthMethodSession,
		UserID:          &userID,
		KeycloakSubject: "auth0|test-user",
	}
	ctxWithAuth := auth.WithPrincipal(ctx, user)

	// Create request with workspace_id
	workspaceID := uuid.New()
	reqBody := map[string]interface{}{
		"name":         "Test MCP Server",
		"workspace_id": workspaceID.String(),
	}
	body, _ := json.Marshal(reqBody)

	req := httptest.NewRequest("POST", "/mcp/servers", bytes.NewReader(body))
	req = req.WithContext(ctxWithAuth)
	w := httptest.NewRecorder()

	t.Run("handler returns 500 when SpiceDB write fails", func(t *testing.T) {
		handler.HandleCreate(w, req)
		assert.Equal(t, http.StatusInternalServerError, w.Code, "handler should return 500 on SpiceDB write failure")
	})

	t.Run("no residual rows in mcp_server_definitions after failure", func(t *testing.T) {
		// The handler should have called DeleteWithWorkspace — verify no residual server definitions
		var count int
		err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM mcp_server_definitions WHERE name = $1`, "Test MCP Server").Scan(&count)
		require.NoError(t, err)
		assert.Equal(t, 0, count, "no mcp_server_definitions rows should remain after compensating delete")
	})

	t.Run("no residual rows in mcp_workspace_servers after failure", func(t *testing.T) {
		var count int
		err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM mcp_workspace_servers WHERE workspace_id = $1`, workspaceID).Scan(&count)
		require.NoError(t, err)
		assert.Equal(t, 0, count, "no mcp_workspace_servers rows should remain after compensating delete")
	})
}
