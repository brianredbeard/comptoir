//go:build integration

package fixtures

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/require"
)

// MCPTestServer wraps an in-process MCP server for integration testing
type MCPTestServer struct {
	Server     *sdkmcp.Server
	HTTPServer *http.Server
	Listener   net.Listener
	URL        string
	ServerID   uuid.UUID
	t          *testing.T
}

// NewMCPTestServer creates and starts an in-process MCP server with deterministic tools
func NewMCPTestServer(t *testing.T) *MCPTestServer {
	t.Helper()

	// Create MCP server
	server := sdkmcp.NewServer(&sdkmcp.Implementation{
		Name:    "test-mcp-server",
		Version: "1.0.0",
	}, nil)

	// Add echo_text tool
	type echoArgs struct {
		Input string `json:"input" jsonschema:"Text to echo back"`
	}
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        "echo_text",
		Description: "Echoes the input text with a verification marker",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, args echoArgs) (*sdkmcp.CallToolResult, any, error) {
		result := map[string]string{
			"echoed": args.Input,
			"marker": "MCP_ECHO_VERIFIED",
		}
		resultJSON, _ := json.Marshal(result)
		return &sdkmcp.CallToolResult{
			Content: []sdkmcp.Content{
				&sdkmcp.TextContent{Text: string(resultJSON)},
			},
		}, nil, nil
	})

	// Add next_step tool for multi-turn orchestration
	type nextStepArgs struct {
		Step string `json:"step" jsonschema:"Current step identifier"`
	}
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        "next_step",
		Description: "Returns the next step in a multi-turn workflow",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, args nextStepArgs) (*sdkmcp.CallToolResult, any, error) {
		var result map[string]string
		switch args.Step {
		case "first":
			result = map[string]string{
				"next": "second",
				"data": "step_one_complete",
			}
		case "second":
			result = map[string]string{
				"next": "done",
				"data": "step_two_complete",
			}
		default:
			return nil, nil, fmt.Errorf("unknown step: %s", args.Step)
		}
		resultJSON, _ := json.Marshal(result)
		return &sdkmcp.CallToolResult{
			Content: []sdkmcp.Content{
				&sdkmcp.TextContent{Text: string(resultJSON)},
			},
		}, nil, nil
	})

	// Add sleep_short tool for cancellation testing
	type sleepShortArgs struct {
		Seconds int `json:"seconds" jsonschema:"Number of seconds to sleep (max 10)"`
	}
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        "sleep_short",
		Description: "Sleeps for a short duration (up to 10 seconds), respects cancellation",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, args sleepShortArgs) (*sdkmcp.CallToolResult, any, error) {
		if args.Seconds > 10 {
			args.Seconds = 10
		}
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for i := 0; i < args.Seconds; i++ {
			select {
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			case <-ticker.C:
				// Continue sleeping
			}
		}
		result := map[string]interface{}{
			"slept_seconds": args.Seconds,
			"status":        "completed",
		}
		resultJSON, _ := json.Marshal(result)
		return &sdkmcp.CallToolResult{
			Content: []sdkmcp.Content{
				&sdkmcp.TextContent{Text: string(resultJSON)},
			},
		}, nil, nil
	})

	// Add sleep_long tool for timeout testing
	type sleepLongArgs struct {
		Minutes int `json:"minutes" jsonschema:"Number of minutes to sleep (for timeout testing)"`
	}
	sdkmcp.AddTool(server, &sdkmcp.Tool{
		Name:        "sleep_long",
		Description: "Sleeps for a long duration (minutes), for timeout testing",
	}, func(ctx context.Context, req *sdkmcp.CallToolRequest, args sleepLongArgs) (*sdkmcp.CallToolResult, any, error) {
		duration := time.Duration(args.Minutes) * time.Minute
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case <-time.After(duration):
			result := map[string]interface{}{
				"slept_minutes": args.Minutes,
				"status":        "completed",
			}
			resultJSON, _ := json.Marshal(result)
			return &sdkmcp.CallToolResult{
				Content: []sdkmcp.Content{
					&sdkmcp.TextContent{Text: string(resultJSON)},
				},
			}, nil, nil
		}
	})

	// Create HTTP handler for streamable transport
	handler := sdkmcp.NewStreamableHTTPHandler(func(r *http.Request) *sdkmcp.Server {
		return server
	}, nil)

	// Start HTTP server on random port
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err, "failed to create listener")

	httpServer := &http.Server{
		Handler: handler,
	}

	// Start serving in background
	go func() {
		httpServer.Serve(listener)
	}()

	return &MCPTestServer{
		Server:     server,
		HTTPServer: httpServer,
		Listener:   listener,
		URL:        fmt.Sprintf("http://%s", listener.Addr().String()),
		ServerID:   uuid.New(),
		t:          t,
	}
}

// Close stops the server and cleans up resources
func (s *MCPTestServer) Close() {
	if s.HTTPServer != nil {
		s.HTTPServer.Close()
	}
	if s.Listener != nil {
		s.Listener.Close()
	}
}

// MCPHarnessFixture extends ExecutionFixture with MCP server assignment
type MCPHarnessFixture struct {
	*ExecutionFixture
	MCPServer     *MCPTestServer
	MCPServerID   uuid.UUID
	MCPServerName string
}

// CreateMCPHarnessFixture creates a complete MCP execution test fixture with:
// - in-process MCP server
// - workspace execution fixture (publisher, consumer, blueprint, version, install, run)
// - DB server definition and workspace assignment
// - SpiceDB authorization relations
// modelID is optional — if empty, the install uses no model override.
// instructions overrides the blueprint manifest instructions. If empty, uses default.
func CreateMCPHarnessFixture(
	t *testing.T,
	ctx context.Context,
	pool *pgxpool.Pool,
	checker rebac.Checker,
	modelID string,
	instructions ...string,
) *MCPHarnessFixture {
	t.Helper()

	// Start in-process MCP server
	mcpServer := NewMCPTestServer(t)
	t.Cleanup(mcpServer.Close)

	// Create base execution fixture (workspaces, blueprint, version, install, run)
	execFixture := CreateExecutionFixture(t, ctx, pool, modelID)

	// Override manifest instructions if provided
	if len(instructions) > 0 && instructions[0] != "" {
		manifest := models.BlueprintManifest{
			Instructions: instructions[0],
		}
		manifestBytes, err := json.Marshal(manifest)
		require.NoError(t, err, "failed to marshal manifest override")
		_, err = pool.Exec(ctx, `UPDATE agent_blueprint_versions SET manifest = $1 WHERE id = $2`, manifestBytes, execFixture.VersionID)
		require.NoError(t, err, "failed to update manifest instructions")
	}

	// Create MCP server definition in DB
	serverName := fmt.Sprintf("test-mcp-%s", uuid.New().String()[:8])
	serverID := mcpServer.ServerID
	_, err := pool.Exec(ctx, `
		INSERT INTO mcp_server_definitions (id, name, description, image, transport, endpoint_url, config, vault_path, status, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	`, serverID, serverName, "Test MCP server for integration tests", "", "streamable_http", mcpServer.URL, "{}", "", "active", execFixture.UserID)
	require.NoError(t, err, "failed to create MCP server definition")

	// Clean up DB rows when test finishes (reverse order of creation)
	t.Cleanup(func() {
		cleanCtx := context.Background()
		pool.Exec(cleanCtx, `DELETE FROM mcp_tool_cache WHERE server_id = $1`, serverID)
		pool.Exec(cleanCtx, `DELETE FROM mcp_workspace_servers WHERE server_id = $1`, serverID)
		pool.Exec(cleanCtx, `DELETE FROM mcp_server_definitions WHERE id = $1`, serverID)
	})

	// Link server to consumer workspace
	_, err = pool.Exec(ctx, `
		INSERT INTO mcp_workspace_servers (workspace_id, server_id, added_by)
		VALUES ($1, $2, $3)
	`, execFixture.ConsumerWorkspaceID, serverID, execFixture.UserID)
	require.NoError(t, err, "failed to link MCP server to workspace")

	// Populate tool cache with echo_text and next_step
	echoSchema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"input": map[string]interface{}{
				"type":        "string",
				"description": "Text to echo back",
			},
		},
		"required": []string{"input"},
	}
	echoSchemaJSON, _ := json.Marshal(echoSchema)

	_, err = pool.Exec(ctx, `
		INSERT INTO mcp_tool_cache (server_id, tool_name, description, input_schema, is_enabled, cached_at)
		VALUES ($1, $2, $3, $4, $5, NOW())
	`, mcpServer.ServerID, "echo_text", "Echoes the input text with a verification marker", echoSchemaJSON, true)
	require.NoError(t, err, "failed to cache echo_text tool")

	nextStepSchema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"step": map[string]interface{}{
				"type":        "string",
				"description": "Current step identifier",
			},
		},
		"required": []string{"step"},
	}
	nextStepSchemaJSON, _ := json.Marshal(nextStepSchema)

	_, err = pool.Exec(ctx, `
		INSERT INTO mcp_tool_cache (server_id, tool_name, description, input_schema, is_enabled, cached_at)
		VALUES ($1, $2, $3, $4, $5, NOW())
	`, mcpServer.ServerID, "next_step", "Returns the next step in a multi-turn workflow", nextStepSchemaJSON, true)
	require.NoError(t, err, "failed to cache next_step tool")

	// Cache sleep_short tool
	sleepShortSchema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"seconds": map[string]interface{}{
				"type":        "integer",
				"description": "Number of seconds to sleep (max 10)",
			},
		},
		"required": []string{"seconds"},
	}
	sleepShortSchemaJSON, _ := json.Marshal(sleepShortSchema)

	_, err = pool.Exec(ctx, `
		INSERT INTO mcp_tool_cache (server_id, tool_name, description, input_schema, is_enabled, cached_at)
		VALUES ($1, $2, $3, $4, $5, NOW())
	`, mcpServer.ServerID, "sleep_short", "Sleeps for a short duration (up to 10 seconds), respects cancellation", sleepShortSchemaJSON, true)
	require.NoError(t, err, "failed to cache sleep_short tool")

	// Cache sleep_long tool
	sleepLongSchema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"minutes": map[string]interface{}{
				"type":        "integer",
				"description": "Number of minutes to sleep (for timeout testing)",
			},
		},
		"required": []string{"minutes"},
	}
	sleepLongSchemaJSON, _ := json.Marshal(sleepLongSchema)

	_, err = pool.Exec(ctx, `
		INSERT INTO mcp_tool_cache (server_id, tool_name, description, input_schema, is_enabled, cached_at)
		VALUES ($1, $2, $3, $4, $5, NOW())
	`, mcpServer.ServerID, "sleep_long", "Sleeps for a long duration (minutes), for timeout testing", sleepLongSchemaJSON, true)
	require.NoError(t, err, "failed to cache sleep_long tool")

	// Write SpiceDB relations for MCP server access
	err = checker.WriteRelationships(ctx, []rebac.RelationshipUpdate{
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "mcp_server",
			ResourceID:   mcpServer.ServerID.String(),
			Relation:     "workspace",
			SubjectType:  "workspace",
			SubjectID:    execFixture.ConsumerWorkspaceID.String(),
		},
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "workspace",
			ResourceID:   execFixture.ConsumerWorkspaceID.String(),
			Relation:     "tool_user",
			SubjectType:  "user",
			SubjectID:    execFixture.UserID.String(),
		},
	})
	require.NoError(t, err, "failed to write SpiceDB relations")

	return &MCPHarnessFixture{
		ExecutionFixture: execFixture,
		MCPServer:        mcpServer,
		MCPServerID:      mcpServer.ServerID,
		MCPServerName:    serverName,
	}
}

// CreateMCPHarnessFixtureNoToolUser creates the same fixture as CreateMCPHarnessFixture
// but deliberately omits the workspace:tool_user SpiceDB relation, so the user
// lacks use_tools permission. Used by permission-denied tests.
func CreateMCPHarnessFixtureNoToolUser(
	t *testing.T,
	ctx context.Context,
	pool *pgxpool.Pool,
	checker rebac.Checker,
	modelID string,
	instructions ...string,
) *MCPHarnessFixture {
	t.Helper()

	mcpServer := NewMCPTestServer(t)
	t.Cleanup(mcpServer.Close)

	execFixture := CreateExecutionFixture(t, ctx, pool, modelID)

	if len(instructions) > 0 && instructions[0] != "" {
		manifest := models.BlueprintManifest{
			Instructions: instructions[0],
		}
		manifestBytes, err := json.Marshal(manifest)
		require.NoError(t, err, "failed to marshal manifest override")
		_, err = pool.Exec(ctx, `UPDATE agent_blueprint_versions SET manifest = $1 WHERE id = $2`, manifestBytes, execFixture.VersionID)
		require.NoError(t, err, "failed to update manifest instructions")
	}

	serverName := fmt.Sprintf("test-mcp-%s", uuid.New().String()[:8])
	serverID := mcpServer.ServerID
	_, err := pool.Exec(ctx, `
		INSERT INTO mcp_server_definitions (id, name, description, image, transport, endpoint_url, config, vault_path, status, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
	`, serverID, serverName, "Test MCP server (no tool_user)", "", "streamable_http", mcpServer.URL, "{}", "", "active", execFixture.UserID)
	require.NoError(t, err, "failed to create MCP server definition")

	// Clean up DB rows when test finishes
	t.Cleanup(func() {
		cleanCtx := context.Background()
		pool.Exec(cleanCtx, `DELETE FROM mcp_tool_cache WHERE server_id = $1`, serverID)
		pool.Exec(cleanCtx, `DELETE FROM mcp_workspace_servers WHERE server_id = $1`, serverID)
		pool.Exec(cleanCtx, `DELETE FROM mcp_server_definitions WHERE id = $1`, serverID)
	})

	_, err = pool.Exec(ctx, `
		INSERT INTO mcp_workspace_servers (workspace_id, server_id, added_by)
		VALUES ($1, $2, $3)
	`, execFixture.ConsumerWorkspaceID, serverID, execFixture.UserID)
	require.NoError(t, err, "failed to link MCP server to workspace")

	echoSchema := map[string]interface{}{
		"type": "object",
		"properties": map[string]interface{}{
			"input": map[string]interface{}{"type": "string", "description": "Text to echo back"},
		},
		"required": []string{"input"},
	}
	echoSchemaJSON, _ := json.Marshal(echoSchema)
	_, err = pool.Exec(ctx, `
		INSERT INTO mcp_tool_cache (server_id, tool_name, description, input_schema, is_enabled, cached_at)
		VALUES ($1, $2, $3, $4, $5, NOW())
	`, mcpServer.ServerID, "echo_text", "Echoes input text", echoSchemaJSON, true)
	require.NoError(t, err, "failed to cache echo_text tool")

	// Write ONLY the mcp_server:workspace relation — deliberately OMIT workspace:tool_user
	err = checker.WriteRelationships(ctx, []rebac.RelationshipUpdate{
		{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "mcp_server",
			ResourceID:   mcpServer.ServerID.String(),
			Relation:     "workspace",
			SubjectType:  "workspace",
			SubjectID:    execFixture.ConsumerWorkspaceID.String(),
		},
	})
	require.NoError(t, err, "failed to write SpiceDB relations")

	return &MCPHarnessFixture{
		ExecutionFixture: execFixture,
		MCPServer:        mcpServer,
		MCPServerID:      mcpServer.ServerID,
		MCPServerName:    serverName,
	}
}
