package agents

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStore_CreateInterface(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	bpvID := uuid.New()

	iface := &models.WorkspaceInterface{
		WorkspaceID:        wsID,
		BlueprintVersionID: bpvID,
		Slug:               "my-iface",
		Name:               "My Interface",
		InvocationMode:     "sync",
		ExposurePolicy:     "org",
	}

	newID := uuid.New()
	now := time.Now()
	mock.ExpectQuery("INSERT INTO workspace_interfaces").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"id", "created_at", "updated_at"}).AddRow(newID, now, now))

	err = store.CreateInterface(context.Background(), iface)
	require.NoError(t, err)
	assert.Equal(t, newID, iface.ID)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetInterface(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	ifID := uuid.New()
	bpvID := uuid.New()

	rows := pgxmock.NewRows([]string{
		"id", "workspace_id", "blueprint_version_id", "slug", "name", "description",
		"status", "invocation_mode", "auth_policy", "exposure_policy",
		"input_schema", "output_schema", "a2a_overrides", "created_at", "updated_at",
		"blueprint_name", "blueprint_slug", "version_string", "workspace_name",
	}).AddRow(
		ifID, wsID, bpvID, "test", "Test", "desc",
		"active", "sync", nil, "org",
		nil, nil, nil, time.Now(), time.Now(),
		"BP", "bp-slug", "1.0.0", "WS",
	)

	mock.ExpectQuery("SELECT").
		WithArgs(ifID, wsID).
		WillReturnRows(rows)

	iface, err := store.GetInterface(context.Background(), wsID, ifID)
	require.NoError(t, err)
	assert.NotNil(t, iface)
	assert.Equal(t, "test", iface.Slug)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetInterface_NotFound(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	ifID := uuid.New()

	mock.ExpectQuery("SELECT wi.id, wi.workspace_id").
		WithArgs(ifID, wsID).
		WillReturnError(pgx.ErrNoRows)

	iface, err := store.GetInterface(context.Background(), wsID, ifID)
	require.NoError(t, err)
	assert.Nil(t, iface)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetInterfaceBySlug(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	ifID := uuid.New()
	bpvID := uuid.New()

	rows := pgxmock.NewRows([]string{
		"id", "workspace_id", "blueprint_version_id", "slug", "name", "description",
		"status", "invocation_mode", "auth_policy", "exposure_policy",
		"input_schema", "output_schema", "a2a_overrides", "created_at", "updated_at",
		"blueprint_name", "blueprint_slug", "version_string", "workspace_name",
	}).AddRow(
		ifID, wsID, bpvID, "my-slug", "Interface", "",
		"active", "sync", nil, "org",
		nil, nil, nil, time.Now(), time.Now(),
		"BP", "bp-slug", "1.0.0", "WS",
	)

	mock.ExpectQuery("SELECT").
		WithArgs("my-slug", wsID).
		WillReturnRows(rows)

	iface, err := store.GetInterfaceBySlug(context.Background(), wsID, "my-slug")
	require.NoError(t, err)
	assert.NotNil(t, iface)
	assert.Equal(t, "my-slug", iface.Slug)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetInterfaceByVersionID(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	ifID := uuid.New()
	wsID := uuid.New()
	bpvID := uuid.New()

	rows := pgxmock.NewRows([]string{
		"id", "workspace_id", "blueprint_version_id", "slug", "name", "description",
		"status", "invocation_mode", "auth_policy", "exposure_policy",
		"input_schema", "output_schema", "a2a_overrides", "created_at", "updated_at",
		"blueprint_name", "blueprint_slug", "version_string", "workspace_name",
	}).AddRow(
		ifID, wsID, bpvID, "versioned", "Versioned", "",
		"active", "async", nil, "public_internal",
		nil, nil, nil, time.Now(), time.Now(),
		"BP", "bp-slug", "1.0.0", "WS",
	)

	mock.ExpectQuery("SELECT").
		WithArgs(bpvID).
		WillReturnRows(rows)

	iface, err := store.GetInterfaceByVersionID(context.Background(), bpvID)
	require.NoError(t, err)
	assert.NotNil(t, iface)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_ListInterfacesByWorkspace(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()

	rows := pgxmock.NewRows([]string{
		"id", "workspace_id", "blueprint_version_id", "slug", "name", "description",
		"status", "invocation_mode", "auth_policy", "exposure_policy",
		"input_schema", "output_schema", "a2a_overrides", "created_at", "updated_at",
		"blueprint_name", "blueprint_slug", "version_string", "workspace_name",
	}).AddRow(
		uuid.New(), wsID, uuid.New(), "iface-1", "Interface 1", "",
		"active", "sync", nil, "org",
		nil, nil, nil, time.Now(), time.Now(),
		"BP Name", "bp-slug", "1.0.0", "WS Name",
	)

	mock.ExpectQuery("SELECT (.+) FROM workspace_interfaces").
		WithArgs(wsID).
		WillReturnRows(rows)

	ifaces, err := store.ListInterfacesByWorkspace(context.Background(), wsID)
	require.NoError(t, err)
	assert.Len(t, ifaces, 1)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_UpdateInterface(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	ifID := uuid.New()

	mock.ExpectExec("UPDATE workspace_interfaces").
		WithArgs(ifID, wsID, "New Name", "desc", "active", "sync", "org", pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.UpdateInterface(context.Background(), wsID, ifID,
		"New Name", "desc", "active", "sync", "org",
		nil, nil, nil, nil)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_DeleteInterface(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()
	ifID := uuid.New()

	mock.ExpectExec("DELETE FROM workspace_interfaces").
		WithArgs(ifID, wsID).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))

	err = store.DeleteInterface(context.Background(), wsID, ifID)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_ListCatalogInterfaces(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	rows := pgxmock.NewRows([]string{
		"id", "workspace_id", "blueprint_version_id", "slug", "name", "description",
		"status", "invocation_mode", "auth_policy", "exposure_policy",
		"input_schema", "output_schema", "a2a_overrides", "created_at", "updated_at",
		"blueprint_name", "blueprint_slug", "workspace_name",
	})

	mock.ExpectQuery("SELECT (.+) FROM workspace_interfaces").
		WithArgs(pgxmock.AnyArg()).
		WillReturnRows(rows)

	ifaces, err := store.ListCatalogInterfaces(context.Background(), []uuid.UUID{uuid.New()})
	require.NoError(t, err)
	assert.Len(t, ifaces, 0)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_ListPublicInterfaces(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	rows := pgxmock.NewRows([]string{
		"id", "workspace_id", "blueprint_version_id", "slug", "name", "description",
		"status", "invocation_mode", "auth_policy", "exposure_policy",
		"input_schema", "output_schema", "a2a_overrides", "created_at", "updated_at",
		"blueprint_name", "blueprint_slug", "workspace_name",
	})

	mock.ExpectQuery("SELECT (.+) FROM workspace_interfaces").
		WillReturnRows(rows)

	ifaces, err := store.ListPublicInterfaces(context.Background())
	require.NoError(t, err)
	assert.Len(t, ifaces, 0)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_ListDirectoryEntries(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	rows := pgxmock.NewRows([]string{
		"blueprint_id", "workspace_id", "slug", "name", "description", "visibility",
		"current_version_id", "latest_version", "manifest", "published_at",
		"workspace_name", "interface_count", "install_count",
	}).AddRow(
		uuid.New(), uuid.New(), "test-bp", "Test BP", "desc", "org",
		nil, "1.0.0", json.RawMessage(`{}`), time.Now(),
		"WS Name", 2, 5,
	)

	mock.ExpectQuery("SELECT").
		WillReturnRows(rows)

	entries, err := store.ListDirectoryEntries(context.Background(), "", "", nil)
	require.NoError(t, err)
	assert.Len(t, entries, 1)
	assert.Equal(t, "Test BP", entries[0].Name)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetDirectoryEntry_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	bpID := uuid.New()

	rows := pgxmock.NewRows([]string{
		"blueprint_id", "workspace_id", "slug", "name", "description", "visibility",
		"current_version_id", "latest_version", "manifest", "published_at",
		"workspace_name", "interface_count", "install_count",
	}).AddRow(
		bpID, uuid.New(), "found-bp", "Found BP", "desc", "org",
		nil, "2.0.0", json.RawMessage(`{}`), time.Now(),
		"WS", 1, 3,
	)

	mock.ExpectQuery("SELECT").
		WithArgs(bpID).
		WillReturnRows(rows)

	entry, err := store.GetDirectoryEntry(context.Background(), bpID)
	require.NoError(t, err)
	assert.NotNil(t, entry)
	assert.Equal(t, "Found BP", entry.Name)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetDirectoryEntry_NotFound(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	bpID := uuid.New()

	mock.ExpectQuery("SELECT").
		WithArgs(bpID).
		WillReturnError(pgx.ErrNoRows)

	entry, err := store.GetDirectoryEntry(context.Background(), bpID)
	require.NoError(t, err)
	assert.Nil(t, entry)
	require.NoError(t, mock.ExpectationsWereMet())
}
