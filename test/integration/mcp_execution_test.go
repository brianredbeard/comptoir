//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/redhat/chatplatform/internal/agents"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/mcpctrl"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/redhat/chatplatform/test/integration/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMCPHarnessPreflight validates the MCP test harness setup without requiring a provider.
// This test is always runnable with just DB + SpiceDB.
func TestMCPHarnessPreflight(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool := requireDB(t, ctx)
	defer pool.Close()

	checker, err := rebac.NewClient(cfg.SpiceDBEndpoint, cfg.SpiceDBToken, cfg.SpiceDBInsecure)
	require.NoError(t, err, "failed to create SpiceDB client")

	// Create MCP harness fixture
	fixture := fixtures.CreateMCPHarnessFixture(t, ctx, pool, checker, "")

	t.Run("in-process server starts and stops cleanly", func(t *testing.T) {
		assert.NotNil(t, fixture.MCPServer, "MCP server should be created")
		assert.NotEmpty(t, fixture.MCPServer.URL, "MCP server should have a URL")
		// Server is stopped via t.Cleanup
	})

	t.Run("GetToolsForConversation returns expected tools", func(t *testing.T) {
		store := mcpctrl.NewStore(pool)
		tools, routing, err := store.GetToolsForConversation(ctx, "", &fixture.ConsumerWorkspaceID)
		require.NoError(t, err, "GetToolsForConversation should succeed")
		require.Len(t, tools, 4, "should have 4 cached tools (echo_text, next_step, sleep_short, sleep_long)")

		// Verify tool names
		toolNames := make(map[string]bool)
		for _, tool := range tools {
			toolNames[tool.Function.Name] = true
		}
		assert.True(t, toolNames["echo_text"], "echo_text tool should be present")
		assert.True(t, toolNames["next_step"], "next_step tool should be present")

		// Verify routing map
		require.Contains(t, routing, "echo_text", "routing should include echo_text")
		require.Contains(t, routing, "next_step", "routing should include next_step")
		assert.Equal(t, fixture.MCPServerID, routing["echo_text"].ServerID, "routing should point to correct server")
		assert.Equal(t, fixture.MCPServerID, routing["next_step"].ServerID, "routing should point to correct server")
	})

	t.Run("SpiceDB invoke permission check with user subject", func(t *testing.T) {
		// Proof check: the executor uses SubjectType: "user", SubjectID: run.InitiatedBy
		// for tool authorization. The user must have tool_user on the workspace, which
		// flows through mcp_server:invoke via the workspace->use_tools arrow.
		allowed, err := checker.Check(ctx, rebac.CheckRequest{
			ResourceType: "mcp_server",
			ResourceID:   fixture.MCPServerID.String(),
			Permission:   "invoke",
			SubjectType:  "user",
			SubjectID:    fixture.UserID.String(),
		})
		require.NoError(t, err, "SpiceDB Check should not error")
		assert.True(t, allowed, "user with tool_user on workspace should have invoke permission on mcp_server")
	})

	t.Run("executor buildServerDefs resolves without error", func(t *testing.T) {
		// Verify the executor can build server defs from the tool routing
		store := mcpctrl.NewStore(pool)
		_, _, err := store.GetToolsForConversation(ctx, "", &fixture.ConsumerWorkspaceID)
		require.NoError(t, err)

		// buildServerDefs is not exported, but we can verify GetByID works
		serverDef, err := store.GetByID(ctx, fixture.MCPServerID)
		require.NoError(t, err, "GetByID should succeed")
		require.NotNil(t, serverDef, "server definition should exist")
		assert.Equal(t, "streamable_http", serverDef.Transport, "server should use streamable_http transport")
		require.NotNil(t, serverDef.EndpointURL, "server should have endpoint URL")
		assert.Equal(t, fixture.MCPServer.URL, *serverDef.EndpointURL, "server URL should match in-process listener")
	})
}

// TestMCPExecution_SingleToolTurn proves that an automation can invoke one MCP tool
// and finish successfully. Provider-gated — requires a tool-capable model.
func TestMCPExecution_SingleToolTurn(t *testing.T) {
	modelID := requireToolCapableProvider(t)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	pool := requireDB(t, ctx)
	defer pool.Close()

	checker, err := rebac.NewClient(cfg.SpiceDBEndpoint, cfg.SpiceDBToken, cfg.SpiceDBInsecure)
	require.NoError(t, err, "failed to create SpiceDB client")

	instructions := `You have access to the echo_text tool. Call echo_text with input "verification_payload" and include the returned text verbatim in your final answer.`
	fixture := fixtures.CreateMCPHarnessFixture(t, ctx, pool, checker, modelID, instructions)
	store := agents.NewStore(pool)

	_, cleanup := startTestEngine(t, ctx, pool)
	defer cleanup()

	run, err := pollRunUntilTerminal(t, ctx, store, fixture.ConsumerWorkspaceID, fixture.RunID)
	require.NoError(t, err, "run did not reach terminal state")

	if run.Status == "failed" && run.ErrorMessage != nil {
		t.Logf("Run failed with error: %s", *run.ErrorMessage)
	}
	assert.Equal(t, "completed", run.Status, "run should complete successfully")

	// Parse event history
	var events []models.RunEventEntry
	err = json.Unmarshal(run.EventHistory, &events)
	require.NoError(t, err, "event_history should be valid JSON")

	// Find tool_call and tool_result events
	var toolCalls, toolResults []models.RunEventEntry
	for _, e := range events {
		switch e.Status {
		case "tool_call":
			toolCalls = append(toolCalls, e)
		case "tool_result":
			toolResults = append(toolResults, e)
		}
	}

	require.NotEmpty(t, toolCalls, "should have at least one tool_call event")
	require.NotEmpty(t, toolResults, "should have at least one tool_result event")

	// Verify tool_call is for echo_text
	assert.Equal(t, "echo_text", toolCalls[0].Detail, "first tool_call should be echo_text")

	// Verify tool_result contains MCP_ECHO_VERIFIED marker
	if content, ok := toolResults[0].Data["content"].(string); ok {
		assert.Contains(t, content, "MCP_ECHO_VERIFIED", "tool_result should contain verification marker")
	} else {
		t.Error("tool_result content should be a string")
	}

	// Verify ordering: tool_call appears before tool_result
	var toolCallIdx, toolResultIdx int
	for i, e := range events {
		if e.Status == "tool_call" && toolCallIdx == 0 {
			toolCallIdx = i + 1 // +1 to distinguish from zero
		}
		if e.Status == "tool_result" && toolResultIdx == 0 {
			toolResultIdx = i + 1
		}
	}
	assert.Greater(t, toolResultIdx, toolCallIdx, "tool_result should appear after tool_call in event history")

	// Verify artifacts contain tool output
	require.NotEmpty(t, run.Artifacts, "artifacts should be non-empty")
	var artifacts map[string]interface{}
	err = json.Unmarshal(run.Artifacts, &artifacts)
	require.NoError(t, err, "artifacts should be valid JSON")
	if content, ok := artifacts["content"].(string); ok {
		assert.Contains(t, content, "verification_payload", "final content should include tool output")
	}
}

// TestMCPExecution_MultiTurnHistory proves the engine persists more than one tool iteration
// with correct ordered event history. Provider-gated.
func TestMCPExecution_MultiTurnHistory(t *testing.T) {
	modelID := requireToolCapableProvider(t)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	pool := requireDB(t, ctx)
	defer pool.Close()

	checker, err := rebac.NewClient(cfg.SpiceDBEndpoint, cfg.SpiceDBToken, cfg.SpiceDBInsecure)
	require.NoError(t, err, "failed to create SpiceDB client")

	instructions := `You have access to the next_step tool. Follow these steps exactly:
1. Call next_step with step="first"
2. Read the "next" field from the result
3. Call next_step with the value from the "next" field (should be "second")
4. Include the final "data" value from the second call in your answer`
	fixture := fixtures.CreateMCPHarnessFixture(t, ctx, pool, checker, modelID, instructions)
	store := agents.NewStore(pool)

	_, cleanup := startTestEngine(t, ctx, pool)
	defer cleanup()

	run, err := pollRunUntilTerminal(t, ctx, store, fixture.ConsumerWorkspaceID, fixture.RunID)
	require.NoError(t, err, "run did not reach terminal state")

	if run.Status == "failed" && run.ErrorMessage != nil {
		t.Logf("Run failed with error: %s", *run.ErrorMessage)
	}
	assert.Equal(t, "completed", run.Status, "run should complete successfully")

	// Parse event history
	var events []models.RunEventEntry
	err = json.Unmarshal(run.EventHistory, &events)
	require.NoError(t, err, "event_history should be valid JSON")

	// Count tool_call and tool_result events
	var toolCalls, toolResults []models.RunEventEntry
	for _, e := range events {
		switch e.Status {
		case "tool_call":
			toolCalls = append(toolCalls, e)
		case "tool_result":
			toolResults = append(toolResults, e)
		}
	}

	require.GreaterOrEqual(t, len(toolCalls), 2, "should have at least 2 tool_call events for multi-turn")
	require.GreaterOrEqual(t, len(toolResults), 2, "should have at least 2 tool_result events for multi-turn")

	// Verify tool_call/tool_result pairs appear in order
	lastCallIdx := -1
	for _, e := range events {
		if e.Status == "tool_call" {
			lastCallIdx++
		}
		if e.Status == "tool_result" {
			assert.Greater(t, lastCallIdx, -1, "tool_result should not appear before any tool_call")
		}
	}

	// Verify the second tool call consumed the first tool result:
	// First call should have step="first", second call should have step="second"
	firstCallArgs := getToolCallArgs(toolCalls[0])
	if step, ok := firstCallArgs["step"].(string); ok {
		assert.Equal(t, "first", step, "first tool_call should use step='first'")
	} else {
		t.Error("first tool_call should have step argument")
	}

	if len(toolCalls) >= 2 {
		secondCallArgs := getToolCallArgs(toolCalls[1])
		if step, ok := secondCallArgs["step"].(string); ok {
			assert.Equal(t, "second", step, "second tool_call should use step='second' (proving it consumed first tool result)")
		} else {
			t.Error("second tool_call should have step argument")
		}
	}

	// Verify second tool_result contains step_two_complete
	found := false
	for _, tr := range toolResults {
		if content, ok := tr.Data["content"].(string); ok {
			if strings.Contains(content, "step_two_complete") {
				found = true
			}
		}
	}
	assert.True(t, found, "at least one tool_result should contain step_two_complete")

	// Verify final content reflects multi-turn output
	require.NotEmpty(t, run.Artifacts, "artifacts should be non-empty")
	var artifacts map[string]interface{}
	err = json.Unmarshal(run.Artifacts, &artifacts)
	require.NoError(t, err, "artifacts should be valid JSON")
	if content, ok := artifacts["content"].(string); ok {
		assert.Contains(t, content, "step_two_complete", "final content should reflect second-step output")
	}
}

// TestMCPExecution_PermissionDenied proves that unauthorized tool access is denied safely.
// The test omits the workspace:tool_user SpiceDB relation so the user lacks use_tools permission.
// Provider-gated.
func TestMCPExecution_PermissionDenied(t *testing.T) {
	modelID := requireToolCapableProvider(t)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	pool := requireDB(t, ctx)
	defer pool.Close()

	checker, err := rebac.NewClient(cfg.SpiceDBEndpoint, cfg.SpiceDBToken, cfg.SpiceDBInsecure)
	require.NoError(t, err, "failed to create SpiceDB client")

	instructions := `You have access to the echo_text tool. Call echo_text with input "should_be_denied" and include the result in your answer.`
	fixture := fixtures.CreateMCPHarnessFixtureNoToolUser(t, ctx, pool, checker, modelID, instructions)
	store := agents.NewStore(pool)

	_, cleanup := startTestEngine(t, ctx, pool)
	defer cleanup()

	run, err := pollRunUntilTerminal(t, ctx, store, fixture.ConsumerWorkspaceID, fixture.RunID)
	require.NoError(t, err, "run did not reach terminal state")

	// The run should not crash the engine — it must reach a terminal state
	assert.Contains(t, []string{"completed", "failed"}, run.Status,
		"run should reach terminal state (completed with reduced capability or failed)")

	// Parse event history
	var events []models.RunEventEntry
	err = json.Unmarshal(run.EventHistory, &events)
	require.NoError(t, err, "event_history should be valid JSON")

	// Look for permission-denied evidence in tool_result events
	// The tool loop returns "Error: permission denied" as tool_result content
	permDeniedFound := false
	for _, e := range events {
		if e.Status == "tool_result" {
			if content, ok := e.Data["content"].(string); ok {
				if strings.Contains(content, "permission denied") {
					permDeniedFound = true
				}
			}
		}
	}

	// Document the observed terminal behavior
	t.Logf("Terminal state: %s (permission denied evidence: %v)", run.Status, permDeniedFound)
	if run.ErrorMessage != nil {
		t.Logf("Error message: %s", *run.ErrorMessage)
	}

	// The test MUST observe actual permission denial — not just terminal state.
	// The model should attempt to call the tool (per the instructions), and the
	// authorization check should deny it, producing a tool_result with "permission denied".
	assert.True(t, permDeniedFound, "event history must contain tool_result with 'permission denied' content — the auth check must execute and deny")

	// Verify the run reached terminal state without crashing
	assert.Contains(t, []string{"completed", "failed"}, run.Status,
		"run should reach terminal state after permission denial")

	// Verify audit evidence for permission-denied attempt
	auditStore := audit.NewStore(pool)
	auditEvents, err := auditStore.Query(ctx, audit.QueryFilter{
		Action:       "mcp.tool_call",
		ResourceType: "mcp_server",
		ResourceID:   fixture.MCPServerID.String(), // Scope to this test's server
		ActorID:      fixture.UserID.String(),       // Scope to this test's user
		Limit:        50,
	})
	require.NoError(t, err, "audit query should succeed")

	// Find permission-denied audit event for this specific run/server/user
	var deniedAuditFound bool
	for _, evt := range auditEvents {
		// Parse detail JSON
		var detail map[string]interface{}
		if err := json.Unmarshal(evt.Detail, &detail); err == nil {
			if permDenied, ok := detail["permission_denied"].(bool); ok && permDenied {
				deniedAuditFound = true
				assert.Equal(t, false, detail["success"], "denied attempt should have success=false")
				assert.Equal(t, "echo_text", detail["tool_name"], "audit should identify the denied tool")
				assert.Equal(t, fixture.MCPServerID.String(), detail["server_id"], "audit should reference correct server")
				t.Logf("Found permission-denied audit event: actor=%s, server=%s, tool=%s",
					evt.ActorID, evt.ResourceID, detail["tool_name"])
				break
			}
		}
	}

	assert.True(t, deniedAuditFound, "audit log must contain evidence of permission-denied attempt scoped to this test's fixture")
}

// getToolCallArgs extracts the arguments map from a tool_call event
func getToolCallArgs(event models.RunEventEntry) map[string]interface{} {
	if argsData, ok := event.Data["arguments"]; ok {
		// arguments might be a JSON string or already parsed map
		switch v := argsData.(type) {
		case map[string]interface{}:
			return v
		case string:
			var parsed map[string]interface{}
			json.Unmarshal([]byte(v), &parsed)
			return parsed
		}
	}
	return nil
}
