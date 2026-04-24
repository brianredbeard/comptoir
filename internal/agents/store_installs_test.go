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

func TestStore_CreateInstall_SameWorkspace(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	bpID := uuid.New()
	versionID := uuid.New()

	install := &models.AgentInstall{
		WorkspaceID:        wsID,
		BlueprintID:        &bpID,
		BlueprintVersionID: &versionID,
		DisplayName:        "My Agent",
		Status:             "active",
		UpdateChannel:      "pinned",
		CreatedBy:          ptrUUID(uuid.New()),
	}

	// Expect validation query (version belongs to blueprint, blueprint is published, same workspace)
	mock.ExpectQuery("SELECT (.+) FROM agent_blueprint_versions v JOIN agent_blueprints b").
		WithArgs(versionID, bpID, wsID).
		WillReturnRows(pgxmock.NewRows([]string{"valid"}).AddRow(true))

	// Expect insert
	newID := uuid.New()
	now := time.Now()
	mock.ExpectQuery("INSERT INTO agent_installs").
		WithArgs(install.WorkspaceID, install.BlueprintID, install.BlueprintVersionID, install.DisplayName, install.Status, install.UpdateChannel, install.Overrides, install.CreatedBy).
		WillReturnRows(pgxmock.NewRows([]string{"id", "created_at", "updated_at"}).
			AddRow(newID, now, now))

	err = store.CreateInstall(context.Background(), install)
	require.NoError(t, err)
	assert.Equal(t, newID, install.ID)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_CreateInstall_CrossWorkspace_Published(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	consumerWsID := uuid.New()
	bpID := uuid.New()
	versionID := uuid.New()

	install := &models.AgentInstall{
		WorkspaceID:        consumerWsID,
		BlueprintID:        &bpID,
		BlueprintVersionID: &versionID,
		DisplayName:        "Installed Agent",
		Status:             "active",
		UpdateChannel:      "auto_minor",
		CreatedBy:          ptrUUID(uuid.New()),
	}

	// Cross-workspace: validation query checks visibility != 'private'
	mock.ExpectQuery("SELECT (.+) FROM agent_blueprint_versions v JOIN agent_blueprints b").
		WithArgs(versionID, bpID, consumerWsID).
		WillReturnRows(pgxmock.NewRows([]string{"valid"}).AddRow(true))

	newID := uuid.New()
	now := time.Now()
	mock.ExpectQuery("INSERT INTO agent_installs").
		WithArgs(install.WorkspaceID, install.BlueprintID, install.BlueprintVersionID, install.DisplayName, install.Status, install.UpdateChannel, install.Overrides, install.CreatedBy).
		WillReturnRows(pgxmock.NewRows([]string{"id", "created_at", "updated_at"}).
			AddRow(newID, now, now))

	err = store.CreateInstall(context.Background(), install)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetInstall_NotFound(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	installID := uuid.New()

	mock.ExpectQuery("SELECT (.+) FROM agent_installs ai").
		WithArgs(installID, wsID).
		WillReturnError(pgx.ErrNoRows)

	install, err := store.GetInstall(context.Background(), wsID, installID)
	require.NoError(t, err)
	assert.Nil(t, install)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_ListInstallsByWorkspace_ExcludesOrphaned(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	bpID := uuid.New()
	versionID := uuid.New()

	// Should filter out orphaned installs (WHERE blueprint_id IS NOT NULL)
	rows := pgxmock.NewRows([]string{"id", "workspace_id", "blueprint_id", "blueprint_version_id", "display_name", "status", "update_channel", "overrides", "created_by", "created_at", "updated_at", "blueprint_name", "version_string"}).
		AddRow(uuid.New(), wsID, &bpID, &versionID, "Active Install", "active", "pinned", nil, ptrUUID(uuid.New()), time.Now(), time.Now(), "Test Blueprint", "1.0.0")

	mock.ExpectQuery("SELECT (.+) FROM agent_installs ai (.+) WHERE ai.workspace_id = \\$1 AND ai.blueprint_id IS NOT NULL").
		WithArgs(wsID).
		WillReturnRows(rows)

	installs, err := store.ListInstallsByWorkspace(context.Background(), wsID)
	require.NoError(t, err)
	require.Len(t, installs, 1)
	assert.Equal(t, "Test Blueprint", installs[0].BlueprintName)
	require.NotNil(t, installs[0].BlueprintID)
	assert.Equal(t, bpID, *installs[0].BlueprintID)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_DeleteInstall_HardDelete(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	installID := uuid.New()

	mock.ExpectExec("DELETE FROM agent_installs WHERE id = \\$1 AND workspace_id = \\$2").
		WithArgs(installID, wsID).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))

	err = store.DeleteInstall(context.Background(), wsID, installID)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_DeleteInstall_NotFound(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	mock.ExpectExec("DELETE FROM agent_installs").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("DELETE", 0))

	err = store.DeleteInstall(context.Background(), uuid.New(), uuid.New())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_UpdateInstall(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	installID := uuid.New()

	mock.ExpectExec("UPDATE agent_installs").
		WithArgs(installID, wsID, "Updated Name", "active", "auto_minor", []byte(nil)).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.UpdateInstall(context.Background(), wsID, installID, "Updated Name", "active", "auto_minor", nil)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_UpdateInstall_NotFound(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	mock.ExpectExec("UPDATE agent_installs").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("UPDATE", 0))

	err = store.UpdateInstall(context.Background(), uuid.New(), uuid.New(), "Name", "active", "pinned", nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_UpdateInstallVersion(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	installID := uuid.New()
	newVersionID := uuid.New()

	// Validation query
	mock.ExpectQuery("SELECT EXISTS").
		WithArgs(installID, wsID, newVersionID).
		WillReturnRows(pgxmock.NewRows([]string{"valid"}).AddRow(true))

	// Update query
	mock.ExpectExec("UPDATE agent_installs SET blueprint_version_id").
		WithArgs(installID, wsID, newVersionID).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.UpdateInstallVersion(context.Background(), wsID, installID, newVersionID)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_UpdateInstallVersion_InvalidRepin(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	// Validation fails
	mock.ExpectQuery("SELECT EXISTS").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"valid"}).AddRow(false))

	err = store.UpdateInstallVersion(context.Background(), uuid.New(), uuid.New(), uuid.New())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid repin")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetInstall_Found(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	installID := uuid.New()
	bpID := uuid.New()
	versionID := uuid.New()

	mock.ExpectQuery("SELECT (.+) FROM agent_installs ai").
		WithArgs(installID, wsID).
		WillReturnRows(pgxmock.NewRows([]string{"id", "workspace_id", "blueprint_id", "blueprint_version_id", "display_name", "status", "update_channel", "overrides", "created_by", "created_at", "updated_at", "blueprint_name", "version_string"}).
			AddRow(installID, wsID, &bpID, &versionID, "My Agent", "active", "pinned", nil, ptrUUID(uuid.New()), time.Now(), time.Now(), "Test BP", "1.0.0"))

	install, err := store.GetInstall(context.Background(), wsID, installID)
	require.NoError(t, err)
	require.NotNil(t, install)
	assert.Equal(t, "My Agent", install.DisplayName)
	assert.Equal(t, "Test BP", install.BlueprintName)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_CreateInstall_NilBlueprint(t *testing.T) {
	store := &Store{pool: nil}

	install := &models.AgentInstall{
		WorkspaceID: uuid.New(),
		DisplayName: "Test",
	}

	err := store.CreateInstall(context.Background(), install)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "required")
}
