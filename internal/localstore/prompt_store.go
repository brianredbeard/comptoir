package localstore

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/pkg/models"
)

// PromptStore implements prompt template storage using SQLite
type PromptStore struct {
	db *sql.DB
}

// NewPromptStore creates a SQLite-backed prompt store
func NewPromptStore(db *sql.DB) *PromptStore {
	return &PromptStore{db: db}
}

// Create inserts a new prompt template
func (s *PromptStore) Create(ctx context.Context, prompt *models.PromptTemplate) error {
	prompt.ID = uuid.New()

	var workspaceID sql.NullString
	if prompt.WorkspaceID != nil {
		workspaceID = sql.NullString{String: prompt.WorkspaceID.String(), Valid: true}
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO prompt_templates (id, workspace_id, name, content, variables, tags, is_enabled, version, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, datetime('now'))
	`, prompt.ID, workspaceID, prompt.Name, prompt.Content, prompt.Variables, prompt.Tags, prompt.IsEnabled, prompt.Version, prompt.CreatedBy)

	if err != nil {
		return fmt.Errorf("insert prompt: %w", err)
	}

	return nil
}

// GetByID retrieves a prompt by ID
func (s *PromptStore) GetByID(ctx context.Context, id uuid.UUID) (*models.PromptTemplate, error) {
	prompt := &models.PromptTemplate{}
	var workspaceID sql.NullString

	err := s.db.QueryRowContext(ctx, `
		SELECT id, workspace_id, name, content, variables, tags, is_enabled, version, created_by, created_at
		FROM prompt_templates WHERE id = ?
	`, id).Scan(&prompt.ID, &workspaceID, &prompt.Name, &prompt.Content, &prompt.Variables, &prompt.Tags, &prompt.IsEnabled, &prompt.Version, &prompt.CreatedBy, &prompt.CreatedAt)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get prompt: %w", err)
	}

	if workspaceID.Valid {
		wsID, _ := uuid.Parse(workspaceID.String)
		prompt.WorkspaceID = &wsID
	}

	return prompt, nil
}

// List retrieves all prompt templates
func (s *PromptStore) List(ctx context.Context, workspaceID *uuid.UUID) ([]*models.PromptTemplate, error) {
	var rows *sql.Rows
	var err error

	if workspaceID != nil {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, name, content, variables, tags, is_enabled, version, created_by, created_at
			FROM prompt_templates
			WHERE workspace_id = ? OR workspace_id IS NULL
			ORDER BY created_at DESC
		`, workspaceID)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, workspace_id, name, content, variables, tags, is_enabled, version, created_by, created_at
			FROM prompt_templates
			WHERE workspace_id IS NULL
			ORDER BY created_at DESC
		`)
	}

	if err != nil {
		return nil, fmt.Errorf("list prompts: %w", err)
	}
	defer rows.Close()

	var prompts []*models.PromptTemplate
	for rows.Next() {
		prompt := &models.PromptTemplate{}
		var wsID sql.NullString

		err := rows.Scan(&prompt.ID, &wsID, &prompt.Name, &prompt.Content, &prompt.Variables, &prompt.Tags, &prompt.IsEnabled, &prompt.Version, &prompt.CreatedBy, &prompt.CreatedAt)
		if err != nil {
			return nil, err
		}

		if wsID.Valid {
			id, _ := uuid.Parse(wsID.String)
			prompt.WorkspaceID = &id
		}

		prompts = append(prompts, prompt)
	}

	return prompts, rows.Err()
}

// Update updates a prompt template (matches prompts.StoreInterface)
func (s *PromptStore) Update(ctx context.Context, id uuid.UUID, pt *models.PromptTemplate) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE prompt_templates
		SET name = ?, content = ?, variables = ?, version = version + 1
		WHERE id = ?
	`, pt.Name, pt.Content, pt.Variables, id)

	return err
}

// ListCommands returns prompt templates that have a command set
func (s *PromptStore) ListCommands(ctx context.Context, workspaceID *uuid.UUID) ([]*models.PromptTemplate, error) {
	// SQLite mode has no workspace concept - ignore workspaceID parameter
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, workspace_id, name, content, variables, tags, is_enabled, version, created_by, created_at
		FROM prompt_templates
		WHERE is_enabled = 1
		ORDER BY name ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("list commands: %w", err)
	}
	defer rows.Close()

	var prompts []*models.PromptTemplate
	for rows.Next() {
		prompt := &models.PromptTemplate{}
		var wsID sql.NullString

		err := rows.Scan(&prompt.ID, &wsID, &prompt.Name, &prompt.Content, &prompt.Variables, &prompt.Tags, &prompt.IsEnabled, &prompt.Version, &prompt.CreatedBy, &prompt.CreatedAt)
		if err != nil {
			return nil, err
		}

		if wsID.Valid {
			id, _ := uuid.Parse(wsID.String)
			prompt.WorkspaceID = &id
		}

		prompts = append(prompts, prompt)
	}

	return prompts, rows.Err()
}

// Delete removes a prompt template
func (s *PromptStore) Delete(ctx context.Context, id uuid.UUID) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM prompt_templates WHERE id = ?`, id)
	return err
}
