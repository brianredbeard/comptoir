package usage

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGuardrailStore_Create_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := NewGuardrailStore(mock)

	wsID := uuid.New()
	newID := uuid.New()
	now := time.Now()
	cfg := json.RawMessage(`{"threshold":0.5}`)

	// Under-limit count check.
	mock.ExpectQuery("SELECT COUNT").
		WithArgs(wsID).
		WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(3))

	// INSERT ... RETURNING id, created_at, updated_at
	mock.ExpectQuery("INSERT INTO guardrails").
		WithArgs(wsID, "block-secrets", "desc", "content_filter", cfg, "block", 10, true).
		WillReturnRows(pgxmock.NewRows([]string{"id", "created_at", "updated_at"}).AddRow(newID, now, now))

	g := &Guardrail{
		WorkspaceID: wsID,
		Name:        "block-secrets",
		Description: "desc",
		RuleType:    "content_filter",
		Config:      cfg,
		Action:      "block",
		Priority:    10,
		Enabled:     true,
	}

	err = store.Create(context.Background(), g)
	require.NoError(t, err)
	assert.Equal(t, newID, g.ID)
	assert.Equal(t, now, g.CreatedAt)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGuardrailStore_Create_MaxLimitReached(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := NewGuardrailStore(mock)
	wsID := uuid.New()

	// Count is already at the 50 cap — Create must refuse before INSERT.
	mock.ExpectQuery("SELECT COUNT").
		WithArgs(wsID).
		WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(50))

	err = store.Create(context.Background(), &Guardrail{WorkspaceID: wsID, Name: "x"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "maximum of 50")
	// No INSERT expectation registered — proves the insert never ran.
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGuardrailStore_Create_CountError(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := NewGuardrailStore(mock)
	wsID := uuid.New()

	mock.ExpectQuery("SELECT COUNT").
		WithArgs(wsID).
		WillReturnError(errors.New("boom"))

	err = store.Create(context.Background(), &Guardrail{WorkspaceID: wsID})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "count guardrails")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGuardrailStore_Update(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := NewGuardrailStore(mock)
	id := uuid.New()
	cfg := json.RawMessage(`{"a":1}`)

	mock.ExpectExec("UPDATE guardrails SET").
		WithArgs(id, "n", "d", "token_limit", cfg, "warn", 5, false).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.Update(context.Background(), &Guardrail{
		ID:          id,
		Name:        "n",
		Description: "d",
		RuleType:    "token_limit",
		Config:      cfg,
		Action:      "warn",
		Priority:    5,
		Enabled:     false,
	})
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGuardrailStore_Delete(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := NewGuardrailStore(mock)
	id := uuid.New()

	mock.ExpectExec("DELETE FROM guardrails").
		WithArgs(id).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))

	err = store.Delete(context.Background(), id)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGuardrailStore_List(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := NewGuardrailStore(mock)
	wsID := uuid.New()
	id1, id2 := uuid.New(), uuid.New()
	now := time.Now()
	cfg := json.RawMessage(`{}`)

	rows := pgxmock.NewRows([]string{"id", "workspace_id", "name", "description", "rule_type", "config", "action", "priority", "enabled", "created_at", "updated_at"}).
		AddRow(id1, wsID, "first", "", "content_filter", cfg, "block", 1, true, now, now).
		AddRow(id2, wsID, "second", "", "token_limit", cfg, "warn", 2, false, now, now)

	mock.ExpectQuery("SELECT (.+) FROM guardrails").
		WithArgs(wsID).
		WillReturnRows(rows)

	got, err := store.List(context.Background(), wsID)
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "first", got[0].Name)
	assert.Equal(t, "second", got[1].Name)
	assert.False(t, got[1].Enabled)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGuardrailStore_List_QueryError(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := NewGuardrailStore(mock)
	wsID := uuid.New()

	mock.ExpectQuery("SELECT (.+) FROM guardrails").
		WithArgs(wsID).
		WillReturnError(errors.New("db down"))

	got, err := store.List(context.Background(), wsID)
	require.Error(t, err)
	assert.Nil(t, got)
	assert.Contains(t, err.Error(), "list guardrails")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGuardrailStore_ListEnabled(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := NewGuardrailStore(mock)
	wsID := uuid.New()
	id1 := uuid.New()
	now := time.Now()
	cfg := json.RawMessage(`{}`)

	rows := pgxmock.NewRows([]string{"id", "workspace_id", "name", "description", "rule_type", "config", "action", "priority", "enabled", "created_at", "updated_at"}).
		AddRow(id1, wsID, "only-enabled", "", "content_filter", cfg, "block", 1, true, now, now)

	mock.ExpectQuery("SELECT (.+) FROM guardrails (.+) enabled = true").
		WithArgs(wsID).
		WillReturnRows(rows)

	got, err := store.ListEnabled(context.Background(), wsID)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.True(t, got[0].Enabled)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGuardrailStore_Get(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := NewGuardrailStore(mock)
	id := uuid.New()
	wsID := uuid.New()
	now := time.Now()
	cfg := json.RawMessage(`{"k":"v"}`)

	mock.ExpectQuery("SELECT (.+) FROM guardrails WHERE id").
		WithArgs(id).
		WillReturnRows(pgxmock.NewRows([]string{"id", "workspace_id", "name", "description", "rule_type", "config", "action", "priority", "enabled", "created_at", "updated_at"}).
			AddRow(id, wsID, "g", "d", "injection_detection", cfg, "log", 3, true, now, now))

	got, err := store.Get(context.Background(), id)
	require.NoError(t, err)
	assert.Equal(t, id, got.ID)
	assert.Equal(t, "injection_detection", got.RuleType)
	assert.Equal(t, "log", got.Action)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGuardrailStore_Get_NotFound(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := NewGuardrailStore(mock)
	id := uuid.New()

	mock.ExpectQuery("SELECT (.+) FROM guardrails WHERE id").
		WithArgs(id).
		WillReturnError(pgx.ErrNoRows)

	got, err := store.Get(context.Background(), id)
	require.Error(t, err)
	assert.Nil(t, got)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestGuardrail_ValidRuleTypesAndActions(t *testing.T) {
	for _, rt := range []string{"content_filter", "topic_restriction", "token_limit", "injection_detection"} {
		assert.True(t, ValidRuleTypes[rt], "expected %q to be valid rule type", rt)
	}
	for _, bad := range []string{"", "unknown", "Content_Filter", "pii"} {
		assert.False(t, ValidRuleTypes[bad], "expected %q to be invalid rule type", bad)
	}

	for _, a := range []string{"block", "warn", "log"} {
		assert.True(t, ValidActions[a], "expected %q to be valid action", a)
	}
	for _, bad := range []string{"", "deny", "Block", "allow"} {
		assert.False(t, ValidActions[bad], "expected %q to be invalid action", bad)
	}
}
