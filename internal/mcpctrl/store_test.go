package mcpctrl

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStore_Create(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	ctx := context.Background()

	userID := uuid.New()
	def := &models.MCPServerDefinition{
		Name:        "Test MCP",
		Description: "Test server",
		Image:       "ghcr.io/test/mcp:latest",
		Transport:   "streamable_http",
		EndpointURL: "http://localhost:9000",
		Status:      "active",
		CreatedBy:   &userID,
	}

	defID := uuid.New()
	now := time.Now()

	rows := pgxmock.NewRows([]string{"id", "created_at"}).
		AddRow(defID, now)

	mock.ExpectQuery(regexp.QuoteMeta(`INSERT INTO mcp_server_definitions`)).
		WithArgs(def.Name, def.Description, def.Image, def.Transport, def.EndpointURL, def.Config, def.VaultPath, def.Status, def.CreatedBy).
		WillReturnRows(rows)

	err = store.Create(ctx, def)
	require.NoError(t, err)
	assert.Equal(t, defID, def.ID)

	err = mock.ExpectationsWereMet()
	assert.NoError(t, err)
}

func TestStore_GetByID(t *testing.T) {
	t.Run("returns definition", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ctx := context.Background()

		id := uuid.New()
		userID := uuid.New()
		now := time.Now()

		rows := pgxmock.NewRows([]string{"id", "name", "description", "image", "transport", "endpoint_url", "config", "vault_path", "status", "created_by", "created_at"}).
			AddRow(id, "Test MCP", "desc", "image:latest", "http", "http://localhost", nil, nil, "active", &userID, now)

		mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, name, description`)).
			WithArgs(id).
			WillReturnRows(rows)

		def, err := store.GetByID(ctx, id)
		require.NoError(t, err)
		assert.NotNil(t, def)
		assert.Equal(t, "Test MCP", def.Name)

		err = mock.ExpectationsWereMet()
		assert.NoError(t, err)
	})

	t.Run("returns nil when not found", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ctx := context.Background()

		id := uuid.New()

		mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, name, description`)).
			WithArgs(id).
			WillReturnError(pgx.ErrNoRows)

		def, err := store.GetByID(ctx, id)
		require.NoError(t, err)
		assert.Nil(t, def)
	})

	t.Run("returns error on query failure", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ctx := context.Background()

		id := uuid.New()

		mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, name, description`)).
			WithArgs(id).
			WillReturnError(assert.AnError)

		def, err := store.GetByID(ctx, id)
		assert.Error(t, err)
		assert.Nil(t, def)
	})
}

func TestStore_List(t *testing.T) {
	t.Run("lists all definitions", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ctx := context.Background()

		user1 := uuid.New()
		user2 := uuid.New()

		rows := pgxmock.NewRows([]string{"id", "name", "description", "image", "transport", "endpoint_url", "config", "vault_path", "status", "created_by", "created_at"}).
			AddRow(uuid.New(), "MCP 1", "desc1", "img1", "http", "url1", nil, nil, "active", &user1, time.Now()).
			AddRow(uuid.New(), "MCP 2", "desc2", "img2", "http", "url2", nil, nil, "disabled", &user2, time.Now())

		mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, name, description`)).
			WillReturnRows(rows)

		defs, err := store.List(ctx)
		require.NoError(t, err)
		assert.Len(t, defs, 2)
		assert.Equal(t, "MCP 1", defs[0].Name)

		err = mock.ExpectationsWereMet()
		assert.NoError(t, err)
	})

	t.Run("returns error on query failure", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ctx := context.Background()

		mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, name, description`)).
			WillReturnError(assert.AnError)

		defs, err := store.List(ctx)
		assert.Error(t, err)
		assert.Nil(t, defs)
	})

	t.Run("returns error on scan failure", func(t *testing.T) {
		mock, err := pgxmock.NewPool()
		require.NoError(t, err)
		defer mock.Close()

		store := &Store{pool: mock}
		ctx := context.Background()

		rows := pgxmock.NewRows([]string{"id", "name", "description", "image", "transport", "endpoint_url", "config", "vault_path", "status", "created_by", "created_at"}).
			AddRow("bad-uuid", "MCP", "desc", "img", "http", "url", nil, nil, "active", nil, time.Now()).
			RowError(0, assert.AnError)

		mock.ExpectQuery(regexp.QuoteMeta(`SELECT id, name, description`)).
			WillReturnRows(rows)

		defs, err := store.List(ctx)
		assert.Error(t, err)
		assert.Nil(t, defs)
	})
}

func TestStore_Update(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	ctx := context.Background()

	def := &models.MCPServerDefinition{
		ID:          uuid.New(),
		Name:        "Updated MCP",
		Description: "Updated desc",
		Image:       "new-image:latest",
		Transport:   "http",
		EndpointURL: "http://new-url",
		Status:      "disabled",
	}

	mock.ExpectExec(regexp.QuoteMeta(`UPDATE mcp_server_definitions`)).
		WithArgs(def.ID, def.Name, def.Description, def.Image, def.Transport, def.EndpointURL, def.Config, def.VaultPath, def.Status).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.Update(ctx, def)
	require.NoError(t, err)

	err = mock.ExpectationsWereMet()
	assert.NoError(t, err)
}

func TestStore_Delete(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	ctx := context.Background()

	id := uuid.New()

	mock.ExpectExec(regexp.QuoteMeta(`DELETE FROM mcp_server_definitions WHERE id = $1`)).
		WithArgs(id).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))

	err = store.Delete(ctx, id)
	require.NoError(t, err)

	err = mock.ExpectationsWereMet()
	assert.NoError(t, err)
}
