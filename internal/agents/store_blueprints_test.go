package agents

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStore_CreateBlueprint(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	bp := &models.AgentBlueprint{
		WorkspaceID: uuid.New(),
		Slug:        "test-agent",
		Name:        "Test Agent",
		Description: "A test agent",
		Status:      "draft",
		Visibility:  "private",
		CreatedBy:   ptrUUID(uuid.New()),
	}

	newID := uuid.New()
	now := time.Now()

	mock.ExpectQuery("INSERT INTO agent_blueprints").
		WithArgs(bp.WorkspaceID, bp.Slug, bp.Name, bp.Description, bp.Status, bp.Visibility, bp.CreatedBy).
		WillReturnRows(pgxmock.NewRows([]string{"id", "created_at", "updated_at"}).
			AddRow(newID, now, now))

	err = store.CreateBlueprint(context.Background(), bp)
	require.NoError(t, err)
	assert.Equal(t, newID, bp.ID)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetBlueprint_NotFound(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	bpID := uuid.New()

	mock.ExpectQuery("SELECT (.+) FROM agent_blueprints WHERE id = \\$1 AND workspace_id = \\$2").
		WithArgs(bpID, wsID).
		WillReturnError(pgx.ErrNoRows)

	bp, err := store.GetBlueprint(context.Background(), wsID, bpID)
	require.NoError(t, err)
	assert.Nil(t, bp)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_ListBlueprintsByWorkspace(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()

	rows := pgxmock.NewRows([]string{"id", "workspace_id", "slug", "name", "description", "status", "visibility", "current_version_id", "created_by", "created_at", "updated_at"}).
		AddRow(uuid.New(), wsID, "agent-1", "Agent 1", "First", "published", "org", nil, ptrUUID(uuid.New()), time.Now(), time.Now()).
		AddRow(uuid.New(), wsID, "agent-2", "Agent 2", "Second", "draft", "private", nil, ptrUUID(uuid.New()), time.Now(), time.Now())

	mock.ExpectQuery("SELECT (.+) FROM agent_blueprints WHERE workspace_id = \\$1").
		WithArgs(wsID).
		WillReturnRows(rows)

	bps, err := store.ListBlueprintsByWorkspace(context.Background(), wsID)
	require.NoError(t, err)
	require.Len(t, bps, 2)
	assert.Equal(t, "agent-1", bps[0].Slug)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_CreateVersion_TransitionsStatusToPublished(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	bpID := uuid.New()

	// Mock GetBlueprint call (verify ownership)
	mock.ExpectQuery("SELECT (.+) FROM agent_blueprints WHERE id = \\$1 AND workspace_id = \\$2").
		WithArgs(bpID, wsID).
		WillReturnRows(pgxmock.NewRows([]string{"id", "workspace_id", "slug", "name", "description", "status", "visibility", "current_version_id", "created_by", "created_at", "updated_at"}).
			AddRow(bpID, wsID, "test", "Test", "Desc", "draft", "private", nil, ptrUUID(uuid.New()), time.Now(), time.Now()))

	version := &models.AgentBlueprintVersion{
		BlueprintID: bpID,
		Version:     "1.0.0",
		Manifest:    []byte(`{"instructions": "test"}`),
		CreatedBy:   ptrUUID(uuid.New()),
	}

	newVersionID := uuid.New()
	now := time.Now()

	// Expect transaction
	mock.ExpectBegin()

	// Insert version
	mock.ExpectQuery("INSERT INTO agent_blueprint_versions").
		WithArgs(version.BlueprintID, version.Version, version.Manifest, version.CreatedBy).
		WillReturnRows(pgxmock.NewRows([]string{"id", "published_at", "created_at"}).
			AddRow(newVersionID, now, now))

	// Update blueprint to published
	mock.ExpectExec("UPDATE agent_blueprints SET current_version_id").
		WithArgs(bpID, newVersionID).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	mock.ExpectCommit()

	err = store.CreateVersion(context.Background(), wsID, version)
	require.NoError(t, err)
	assert.Equal(t, newVersionID, version.ID)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetBlueprint_Found(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	bpID := uuid.New()

	mock.ExpectQuery("SELECT (.+) FROM agent_blueprints WHERE id = \\$1 AND workspace_id = \\$2").
		WithArgs(bpID, wsID).
		WillReturnRows(pgxmock.NewRows([]string{"id", "workspace_id", "slug", "name", "description", "status", "visibility", "current_version_id", "created_by", "created_at", "updated_at"}).
			AddRow(bpID, wsID, "test", "Test", "Desc", "published", "org", nil, ptrUUID(uuid.New()), time.Now(), time.Now()))

	bp, err := store.GetBlueprint(context.Background(), wsID, bpID)
	require.NoError(t, err)
	require.NotNil(t, bp)
	assert.Equal(t, bpID, bp.ID)
	assert.Equal(t, "test", bp.Slug)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetBlueprintForInstall(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	bpID := uuid.New()

	mock.ExpectQuery("SELECT (.+) FROM agent_blueprints WHERE id = \\$1").
		WithArgs(bpID).
		WillReturnRows(pgxmock.NewRows([]string{"id", "workspace_id", "slug", "name", "description", "status", "visibility", "current_version_id", "created_by", "created_at", "updated_at"}).
			AddRow(bpID, uuid.New(), "test", "Test", "Desc", "published", "org", nil, ptrUUID(uuid.New()), time.Now(), time.Now()))

	bp, err := store.GetBlueprintForInstall(context.Background(), bpID)
	require.NoError(t, err)
	require.NotNil(t, bp)
	assert.Equal(t, bpID, bp.ID)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetBlueprintForInstall_NotFound(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	mock.ExpectQuery("SELECT (.+) FROM agent_blueprints WHERE id = \\$1").
		WithArgs(pgxmock.AnyArg()).
		WillReturnError(pgx.ErrNoRows)

	bp, err := store.GetBlueprintForInstall(context.Background(), uuid.New())
	require.NoError(t, err)
	assert.Nil(t, bp)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_UpdateBlueprint(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	bpID := uuid.New()

	mock.ExpectExec("UPDATE agent_blueprints").
		WithArgs(bpID, wsID, "New Name", "New desc", "published", "org").
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.UpdateBlueprint(context.Background(), wsID, bpID, "New Name", "New desc", "published", "org")
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_UpdateBlueprint_NotFound(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	mock.ExpectExec("UPDATE agent_blueprints").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("UPDATE", 0))

	err = store.UpdateBlueprint(context.Background(), uuid.New(), uuid.New(), "Name", "Desc", "draft", "private")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_DeleteBlueprint(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	bpID := uuid.New()

	mock.ExpectExec("DELETE FROM agent_blueprints").
		WithArgs(bpID, wsID).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))

	err = store.DeleteBlueprint(context.Background(), wsID, bpID)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_DeleteBlueprint_NotFound(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	mock.ExpectExec("DELETE FROM agent_blueprints").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("DELETE", 0))

	err = store.DeleteBlueprint(context.Background(), uuid.New(), uuid.New())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetVersionByID_Found(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	vID := uuid.New()
	bpID := uuid.New()

	mock.ExpectQuery("SELECT (.+) FROM agent_blueprint_versions WHERE id = \\$1").
		WithArgs(vID).
		WillReturnRows(pgxmock.NewRows([]string{"id", "blueprint_id", "version", "manifest", "published_at", "created_by", "created_at"}).
			AddRow(vID, bpID, "1.0.0", []byte(`{"instructions":"test"}`), time.Now(), ptrUUID(uuid.New()), time.Now()))

	v, err := store.GetVersionByID(context.Background(), vID)
	require.NoError(t, err)
	require.NotNil(t, v)
	assert.Equal(t, "1.0.0", v.Version)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetVersionByID_NotFound(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	mock.ExpectQuery("SELECT (.+) FROM agent_blueprint_versions WHERE id = \\$1").
		WithArgs(pgxmock.AnyArg()).
		WillReturnError(pgx.ErrNoRows)

	v, err := store.GetVersionByID(context.Background(), uuid.New())
	require.NoError(t, err)
	assert.Nil(t, v)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetLatestVersion_Found(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	bpID := uuid.New()

	mock.ExpectQuery("SELECT (.+) FROM agent_blueprint_versions WHERE blueprint_id = \\$1").
		WithArgs(bpID).
		WillReturnRows(pgxmock.NewRows([]string{"id", "blueprint_id", "version", "manifest", "published_at", "created_by", "created_at"}).
			AddRow(uuid.New(), bpID, "2.0.0", []byte(`{}`), time.Now(), ptrUUID(uuid.New()), time.Now()))

	v, err := store.GetLatestVersion(context.Background(), bpID)
	require.NoError(t, err)
	require.NotNil(t, v)
	assert.Equal(t, "2.0.0", v.Version)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_ListVersionsByBlueprint(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	bpID := uuid.New()

	// Mock GetBlueprint
	mock.ExpectQuery("SELECT (.+) FROM agent_blueprints WHERE id = \\$1 AND workspace_id = \\$2").
		WithArgs(bpID, wsID).
		WillReturnRows(pgxmock.NewRows([]string{"id", "workspace_id", "slug", "name", "description", "status", "visibility", "current_version_id", "created_by", "created_at", "updated_at"}).
			AddRow(bpID, wsID, "test", "Test", "Desc", "published", "org", nil, ptrUUID(uuid.New()), time.Now(), time.Now()))

	// Mock version list
	rows := pgxmock.NewRows([]string{"id", "blueprint_id", "version", "manifest", "published_at", "created_by", "created_at"}).
		AddRow(uuid.New(), bpID, "1.0.0", []byte(`{}`), time.Now(), ptrUUID(uuid.New()), time.Now()).
		AddRow(uuid.New(), bpID, "1.1.0", []byte(`{}`), time.Now(), ptrUUID(uuid.New()), time.Now())

	mock.ExpectQuery("SELECT (.+) FROM agent_blueprint_versions WHERE blueprint_id = \\$1").
		WithArgs(bpID).
		WillReturnRows(rows)

	versions, err := store.ListVersionsByBlueprint(context.Background(), wsID, bpID)
	require.NoError(t, err)
	require.Len(t, versions, 2)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_ListVersionsByBlueprint_BlueprintNotFound(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	mock.ExpectQuery("SELECT (.+) FROM agent_blueprints WHERE id = \\$1 AND workspace_id = \\$2").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnError(pgx.ErrNoRows)

	versions, err := store.ListVersionsByBlueprint(context.Background(), uuid.New(), uuid.New())
	require.Error(t, err)
	assert.Nil(t, versions)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetLatestVersion_NotFound(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	mock.ExpectQuery("SELECT (.+) FROM agent_blueprint_versions WHERE blueprint_id = \\$1").
		WithArgs(pgxmock.AnyArg()).
		WillReturnError(pgx.ErrNoRows)

	v, err := store.GetLatestVersion(context.Background(), uuid.New())
	require.NoError(t, err)
	assert.Nil(t, v)
	require.NoError(t, mock.ExpectationsWereMet())
}
