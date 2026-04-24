package mcpctrl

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
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Store handles MCP server definition persistence
type Store struct {
	pool PoolInterface
}

// NewStore creates a new MCP store
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Create inserts a new MCP server definition
func (s *Store) Create(ctx context.Context, def *models.MCPServerDefinition) error {
	return s.pool.QueryRow(ctx, `
		INSERT INTO mcp_server_definitions (name, description, image, transport, endpoint_url, config, vault_path, status, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, created_at
	`, def.Name, def.Description, def.Image, def.Transport, def.EndpointURL,
		def.Config, def.VaultPath, def.Status, def.CreatedBy,
	).Scan(&def.ID, &def.CreatedAt)
}

// GetByID retrieves a definition by ID
func (s *Store) GetByID(ctx context.Context, id uuid.UUID) (*models.MCPServerDefinition, error) {
	def := &models.MCPServerDefinition{}
	err := s.pool.QueryRow(ctx, `
		SELECT id, name, description, image, transport, endpoint_url, config, vault_path, status, created_by, created_at
		FROM mcp_server_definitions WHERE id = $1
	`, id).Scan(
		&def.ID, &def.Name, &def.Description, &def.Image, &def.Transport,
		&def.EndpointURL, &def.Config, &def.VaultPath, &def.Status, &def.CreatedBy, &def.CreatedAt,
	)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get mcp definition: %w", err)
	}
	return def, nil
}

// List retrieves all definitions
func (s *Store) List(ctx context.Context) ([]*models.MCPServerDefinition, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, description, image, transport, endpoint_url, config, vault_path, status, created_by, created_at
		FROM mcp_server_definitions ORDER BY name
	`)
	if err != nil {
		return nil, fmt.Errorf("list mcp definitions: %w", err)
	}
	defer rows.Close()

	var defs []*models.MCPServerDefinition
	for rows.Next() {
		def := &models.MCPServerDefinition{}
		if err := rows.Scan(
			&def.ID, &def.Name, &def.Description, &def.Image, &def.Transport,
			&def.EndpointURL, &def.Config, &def.VaultPath, &def.Status, &def.CreatedBy, &def.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan mcp definition: %w", err)
		}
		defs = append(defs, def)
	}
	return defs, rows.Err()
}

// Update modifies an existing definition
func (s *Store) Update(ctx context.Context, def *models.MCPServerDefinition) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE mcp_server_definitions
		SET name=$2, description=$3, image=$4, transport=$5, endpoint_url=$6, config=$7, vault_path=$8, status=$9
		WHERE id=$1
	`, def.ID, def.Name, def.Description, def.Image, def.Transport,
		def.EndpointURL, def.Config, def.VaultPath, def.Status)
	return err
}

// Delete removes a definition
func (s *Store) Delete(ctx context.Context, id uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM mcp_server_definitions WHERE id = $1`, id)
	return err
}

// CreateWithWorkspace atomically creates an MCP server definition and workspace association
func (s *Store) CreateWithWorkspace(ctx context.Context, def *models.MCPServerDefinition, workspaceID uuid.UUID, addedBy *uuid.UUID) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	// Insert server definition
	err = tx.QueryRow(ctx, `
		INSERT INTO mcp_server_definitions (name, description, image, transport, endpoint_url, config, vault_path, status, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, created_at
	`, def.Name, def.Description, def.Image, def.Transport, def.EndpointURL,
		def.Config, def.VaultPath, def.Status, def.CreatedBy,
	).Scan(&def.ID, &def.CreatedAt)
	if err != nil {
		return fmt.Errorf("insert server definition: %w", err)
	}

	// Insert workspace association
	_, err = tx.Exec(ctx, `
		INSERT INTO mcp_workspace_servers (workspace_id, server_id, added_by)
		VALUES ($1, $2, $3)
	`, workspaceID, def.ID, addedBy)
	if err != nil {
		return fmt.Errorf("insert workspace association: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}

	return nil
}

// DeleteWithWorkspace removes both the server definition and workspace association (compensating delete)
func (s *Store) DeleteWithWorkspace(ctx context.Context, serverID uuid.UUID, workspaceID uuid.UUID) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx)

	// Delete workspace association
	_, err = tx.Exec(ctx, `DELETE FROM mcp_workspace_servers WHERE server_id = $1 AND workspace_id = $2`, serverID, workspaceID)
	if err != nil {
		return fmt.Errorf("delete workspace association: %w", err)
	}

	// Delete server definition
	_, err = tx.Exec(ctx, `DELETE FROM mcp_server_definitions WHERE id = $1`, serverID)
	if err != nil {
		return fmt.Errorf("delete server definition: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}

	return nil
}

// GetToolsForConversation returns tools available for a conversation based on its model and workspace.
// Returns the tool list and a routing map (tool name → server ID) for dispatching tool calls.
func (s *Store) GetToolsForConversation(ctx context.Context, modelID string, workspaceID *uuid.UUID) ([]Tool, map[string]ToolRouting, error) {
	// Query workspace server assignments to find active MCP servers
	if workspaceID == nil {
		return nil, nil, nil
	}

	rows, err := s.pool.Query(ctx, `
		SELECT sd.id, sd.name, tc.tool_name, tc.description, tc.input_schema
		FROM mcp_server_definitions sd
		JOIN mcp_workspace_servers ws ON ws.server_id = sd.id
		JOIN mcp_tool_cache tc ON tc.server_id = sd.id
		WHERE ws.workspace_id = $1 AND sd.status = 'active'
		ORDER BY tc.tool_name
	`, *workspaceID)
	if err != nil {
		return nil, nil, fmt.Errorf("get tools for conversation: %w", err)
	}
	defer rows.Close()

	var tools []Tool
	routing := make(map[string]ToolRouting)

	for rows.Next() {
		var serverID uuid.UUID
		var serverName, toolName, toolDesc string
		var inputSchema map[string]any
		if err := rows.Scan(&serverID, &serverName, &toolName, &toolDesc, &inputSchema); err != nil {
			return nil, nil, fmt.Errorf("scan tool row: %w", err)
		}
		tools = append(tools, Tool{
			Type: "function",
			Function: ToolFunction{
				Name:        toolName,
				Description: toolDesc,
				Parameters:  inputSchema,
			},
		})
		routing[toolName] = ToolRouting{ServerID: serverID, ServerName: serverName}
	}

	return tools, routing, rows.Err()
}

// GetCachedTools returns all cached tools for a specific MCP server
func (s *Store) GetCachedTools(ctx context.Context, serverID uuid.UUID) ([]models.MCPCachedTool, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT tool_name, description, input_schema, is_enabled, cached_at
		FROM mcp_tool_cache
		WHERE server_id = $1
		ORDER BY tool_name
	`, serverID)
	if err != nil {
		return nil, fmt.Errorf("query cached tools: %w", err)
	}
	defer rows.Close()

	var tools []models.MCPCachedTool
	for rows.Next() {
		var tool models.MCPCachedTool
		if err := rows.Scan(&tool.ToolName, &tool.Description, &tool.InputSchema, &tool.IsEnabled, &tool.CachedAt); err != nil {
			return nil, fmt.Errorf("scan cached tool: %w", err)
		}
		tools = append(tools, tool)
	}

	return tools, rows.Err()
}
