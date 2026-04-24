package collab

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStore_Delete_MovesConversationsFirst(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()

	// Expect conversations to be moved (workspace_id set to NULL) BEFORE workspace delete
	mock.ExpectExec("UPDATE conversations SET workspace_id = NULL WHERE workspace_id").
		WithArgs(wsID).
		WillReturnResult(pgxmock.NewResult("UPDATE", 3))

	mock.ExpectExec("DELETE FROM workspaces WHERE id").
		WithArgs(wsID).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))

	err = store.Delete(context.Background(), wsID)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_Delete_NoConversations(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	wsID := uuid.New()

	// No conversations to move
	mock.ExpectExec("UPDATE conversations SET workspace_id = NULL WHERE workspace_id").
		WithArgs(wsID).
		WillReturnResult(pgxmock.NewResult("UPDATE", 0))

	mock.ExpectExec("DELETE FROM workspaces WHERE id").
		WithArgs(wsID).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))

	err = store.Delete(context.Background(), wsID)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_GetPersonalWorkspace_NullCostCenter(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	userID := uuid.New()
	wsID := uuid.New()

	// Return workspace with NULL cost_center (the bug that caused duplicates)
	rows := pgxmock.NewRows([]string{"id", "name", "description", "owner_id", "cost_center", "created_at"}).
		AddRow(wsID, "Test Workspace", "", userID, nil, nil)

	mock.ExpectQuery("SELECT (.+) FROM workspaces WHERE owner_id").
		WithArgs(userID).
		WillReturnRows(rows)

	ws, err := store.GetPersonalWorkspace(context.Background(), userID)
	require.NoError(t, err)
	require.NotNil(t, ws, "should find workspace even with NULL cost_center")
	require.Equal(t, wsID, ws.ID)
	require.Nil(t, ws.CostCenter)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_Create(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	ctx := context.Background()

	ownerID := uuid.New()
	ws := &models.Workspace{
		Name:    "New Workspace",
		OwnerID: &ownerID,
	}

	wsID := uuid.New()
	rows := pgxmock.NewRows([]string{"id", "created_at"}).
		AddRow(wsID, nil)

	mock.ExpectQuery(`INSERT INTO workspaces`).
		WithArgs(ws.Name, ws.Description, ws.OwnerID).
		WillReturnRows(rows)

	err = store.Create(ctx, ws)
	require.NoError(t, err)
	assert.Equal(t, wsID, ws.ID)

	err = mock.ExpectationsWereMet()
	assert.NoError(t, err)
}

func TestStore_GetByID(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	ctx := context.Background()

	wsID := uuid.New()
	rows := pgxmock.NewRows([]string{"id", "name", "description", "owner_id", "cost_center", "created_at"}).
		AddRow(wsID, "Test WS", "desc", uuid.New(), nil, nil)

	mock.ExpectQuery(`SELECT (.+) FROM workspaces WHERE id`).
		WithArgs(wsID).
		WillReturnRows(rows)

	ws, err := store.GetByID(ctx, wsID)
	require.NoError(t, err)
	assert.NotNil(t, ws)
	assert.Equal(t, "Test WS", ws.Name)

	err = mock.ExpectationsWereMet()
	assert.NoError(t, err)
}

func TestStore_GetByIDs(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	ctx := context.Background()

	id1 := uuid.New()
	id2 := uuid.New()
	ids := []uuid.UUID{id1, id2}

	owner1 := uuid.New()
	owner2 := uuid.New()
	rows := pgxmock.NewRows([]string{"id", "name", "description", "owner_id", "cost_center", "created_at"}).
		AddRow(id1, "WS 1", "", &owner1, nil, nil).
		AddRow(id2, "WS 2", "", &owner2, nil, nil)

	mock.ExpectQuery(`SELECT (.+) FROM workspaces WHERE id = ANY`).
		WithArgs(ids).
		WillReturnRows(rows)

	wss, err := store.GetByIDs(ctx, ids)
	require.NoError(t, err)
	assert.Len(t, wss, 2)

	err = mock.ExpectationsWereMet()
	assert.NoError(t, err)
}

func TestStore_Update(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	ctx := context.Background()

	wsID := uuid.New()

	mock.ExpectExec(`UPDATE workspaces SET name`).
		WithArgs(wsID, "Updated Name", "Updated desc").
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	err = store.Update(ctx, wsID, "Updated Name", "Updated desc", nil)
	require.NoError(t, err)

	err = mock.ExpectationsWereMet()
	assert.NoError(t, err)
}
