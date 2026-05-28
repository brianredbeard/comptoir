package usage

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Guardrail represents a workspace-scoped content governance rule.
type Guardrail struct {
	ID          uuid.UUID       `json:"id"`
	WorkspaceID uuid.UUID       `json:"workspace_id"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	RuleType    string          `json:"rule_type"`
	Config      json.RawMessage `json:"config"`
	Action      string          `json:"action"`
	Priority    int             `json:"priority"`
	Enabled     bool            `json:"enabled"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
}

// GuardrailStorePool abstracts pgxpool for guardrail operations.
type GuardrailStorePool interface {
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// GuardrailStore handles guardrail persistence.
type GuardrailStore struct {
	pool GuardrailStorePool
}

// NewGuardrailStore creates a new guardrail store.
func NewGuardrailStore(pool GuardrailStorePool) *GuardrailStore {
	return &GuardrailStore{pool: pool}
}

// Create inserts a new guardrail.
func (s *GuardrailStore) Create(ctx context.Context, g *Guardrail) error {
	// Enforce max 50 guardrails per workspace
	var count int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM guardrails WHERE workspace_id = $1`, g.WorkspaceID).Scan(&count); err != nil {
		return fmt.Errorf("count guardrails: %w", err)
	}
	if count >= 50 {
		return fmt.Errorf("workspace has reached the maximum of 50 guardrails")
	}

	return s.pool.QueryRow(ctx, `
		INSERT INTO guardrails (workspace_id, name, description, rule_type, config, action, priority, enabled)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, created_at, updated_at
	`, g.WorkspaceID, g.Name, g.Description, g.RuleType, g.Config, g.Action, g.Priority, g.Enabled).
		Scan(&g.ID, &g.CreatedAt, &g.UpdatedAt)
}

// Update modifies an existing guardrail.
func (s *GuardrailStore) Update(ctx context.Context, g *Guardrail) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE guardrails SET name=$2, description=$3, rule_type=$4, config=$5, action=$6, priority=$7, enabled=$8, updated_at=NOW()
		WHERE id=$1
	`, g.ID, g.Name, g.Description, g.RuleType, g.Config, g.Action, g.Priority, g.Enabled)
	return err
}

// Delete removes a guardrail.
func (s *GuardrailStore) Delete(ctx context.Context, guardrailID uuid.UUID) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM guardrails WHERE id = $1`, guardrailID)
	return err
}

// List returns all guardrails for a workspace, sorted by priority.
func (s *GuardrailStore) List(ctx context.Context, workspaceID uuid.UUID) ([]*Guardrail, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, workspace_id, name, description, rule_type, config, action, priority, enabled, created_at, updated_at
		FROM guardrails
		WHERE workspace_id = $1
		ORDER BY priority ASC, created_at ASC
	`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list guardrails: %w", err)
	}
	defer rows.Close()

	var guardrails []*Guardrail
	for rows.Next() {
		g := &Guardrail{}
		if err := rows.Scan(&g.ID, &g.WorkspaceID, &g.Name, &g.Description, &g.RuleType, &g.Config, &g.Action, &g.Priority, &g.Enabled, &g.CreatedAt, &g.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan guardrail: %w", err)
		}
		guardrails = append(guardrails, g)
	}
	return guardrails, rows.Err()
}

// ListEnabled returns only enabled guardrails for a workspace, sorted by priority.
func (s *GuardrailStore) ListEnabled(ctx context.Context, workspaceID uuid.UUID) ([]*Guardrail, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, workspace_id, name, description, rule_type, config, action, priority, enabled, created_at, updated_at
		FROM guardrails
		WHERE workspace_id = $1 AND enabled = true
		ORDER BY priority ASC
	`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list enabled guardrails: %w", err)
	}
	defer rows.Close()

	var guardrails []*Guardrail
	for rows.Next() {
		g := &Guardrail{}
		if err := rows.Scan(&g.ID, &g.WorkspaceID, &g.Name, &g.Description, &g.RuleType, &g.Config, &g.Action, &g.Priority, &g.Enabled, &g.CreatedAt, &g.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan guardrail: %w", err)
		}
		guardrails = append(guardrails, g)
	}
	return guardrails, rows.Err()
}

// Get retrieves a single guardrail by ID.
func (s *GuardrailStore) Get(ctx context.Context, guardrailID uuid.UUID) (*Guardrail, error) {
	g := &Guardrail{}
	err := s.pool.QueryRow(ctx, `
		SELECT id, workspace_id, name, description, rule_type, config, action, priority, enabled, created_at, updated_at
		FROM guardrails
		WHERE id = $1
	`, guardrailID).Scan(&g.ID, &g.WorkspaceID, &g.Name, &g.Description, &g.RuleType, &g.Config, &g.Action, &g.Priority, &g.Enabled, &g.CreatedAt, &g.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return g, nil
}

// ValidRuleTypes are the allowed guardrail rule types.
var ValidRuleTypes = map[string]bool{
	"content_filter":       true,
	"topic_restriction":    true,
	"token_limit":          true,
	"injection_detection":  true,
}

// ValidActions are the allowed guardrail actions.
var ValidActions = map[string]bool{
	"block": true,
	"warn":  true,
	"log":   true,
}
