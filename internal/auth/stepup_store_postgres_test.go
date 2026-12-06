package auth

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPostgresStepUp_Complete_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()
	store := NewPostgresStepUpStoreWithPool(mock)

	sessionJSON, _ := json.Marshal(&SessionData{UserSub: "sub-1"})
	authTime := time.Now()

	mock.ExpectBegin()
	mock.ExpectQuery("DELETE FROM step_up_states WHERE state = \\$1 AND expires_at > now\\(\\)").
		WithArgs("st-1").
		WillReturnRows(pgxmock.NewRows([]string{"session_id", "expected_sub", "return_to"}).AddRow("sid", "sub-1", "/admin"))
	mock.ExpectQuery("SELECT data FROM sessions").
		WithArgs("sid").
		WillReturnRows(pgxmock.NewRows([]string{"data"}).AddRow(sessionJSON))
	mock.ExpectExec("UPDATE sessions SET data").
		WithArgs(pgxmock.AnyArg(), "sid").
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	mock.ExpectCommit()

	rt, err := store.Complete(context.Background(), "st-1", "sub-1", authTime, "1")
	require.NoError(t, err)
	assert.Equal(t, "/admin", rt)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresStepUp_Complete_SubMismatchRollsBack(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()
	store := NewPostgresStepUpStoreWithPool(mock)

	mock.ExpectBegin()
	mock.ExpectQuery("DELETE FROM step_up_states WHERE state = \\$1 AND expires_at > now\\(\\)").
		WithArgs("st-1").
		WillReturnRows(pgxmock.NewRows([]string{"session_id", "expected_sub", "return_to"}).AddRow("sid", "sub-1", "/"))
	mock.ExpectRollback()

	_, err = store.Complete(context.Background(), "st-1", "attacker", time.Now(), "1")
	require.ErrorIs(t, err, ErrStepUpInvalid)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresStepUp_Complete_NoRowRollsBack(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()
	store := NewPostgresStepUpStoreWithPool(mock)

	mock.ExpectBegin()
	mock.ExpectQuery("DELETE FROM step_up_states WHERE state = \\$1 AND expires_at > now\\(\\)").
		WithArgs("st-1").
		WillReturnRows(pgxmock.NewRows([]string{"session_id", "expected_sub", "return_to"}))
	mock.ExpectRollback()

	_, err = store.Complete(context.Background(), "st-1", "sub-1", time.Now(), "1")
	require.ErrorIs(t, err, ErrStepUpInvalid)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresStepUp_Complete_SessionNotFoundRollsBack(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()
	store := NewPostgresStepUpStoreWithPool(mock)

	mock.ExpectBegin()
	mock.ExpectQuery("DELETE FROM step_up_states WHERE state = \\$1 AND expires_at > now\\(\\)").
		WithArgs("st-1").
		WillReturnRows(pgxmock.NewRows([]string{"session_id", "expected_sub", "return_to"}).AddRow("sid", "sub-1", "/"))
	mock.ExpectQuery("SELECT data FROM sessions").
		WithArgs("sid").
		WillReturnRows(pgxmock.NewRows([]string{"data"}))
	mock.ExpectRollback()

	_, err = store.Complete(context.Background(), "st-1", "sub-1", time.Now(), "1")
	require.ErrorIs(t, err, ErrStepUpInvalid)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresStepUp_Complete_UserSubMismatchRollsBack(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()
	store := NewPostgresStepUpStoreWithPool(mock)

	sessionJSON, _ := json.Marshal(&SessionData{UserSub: "sub-2"})

	mock.ExpectBegin()
	mock.ExpectQuery("DELETE FROM step_up_states WHERE state = \\$1 AND expires_at > now\\(\\)").
		WithArgs("st-1").
		WillReturnRows(pgxmock.NewRows([]string{"session_id", "expected_sub", "return_to"}).AddRow("sid", "sub-1", "/"))
	mock.ExpectQuery("SELECT data FROM sessions").
		WithArgs("sid").
		WillReturnRows(pgxmock.NewRows([]string{"data"}).AddRow(sessionJSON))
	mock.ExpectRollback()

	_, err = store.Complete(context.Background(), "st-1", "sub-1", time.Now(), "1")
	require.ErrorIs(t, err, ErrStepUpInvalid)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresStepUp_Complete_ExpiredRollsBack(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()
	store := NewPostgresStepUpStoreWithPool(mock)

	mock.ExpectBegin()
	// DELETE with expiry predicate returns no rows (expired state)
	mock.ExpectQuery("DELETE FROM step_up_states WHERE state = \\$1 AND expires_at > now\\(\\)").
		WithArgs("st-expired").
		WillReturnRows(pgxmock.NewRows([]string{"session_id", "expected_sub", "return_to"}))
	mock.ExpectRollback()

	_, err = store.Complete(context.Background(), "st-expired", "sub-1", time.Now(), "1")
	require.ErrorIs(t, err, ErrStepUpInvalid)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresStepUp_Begin_InsertsState(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()
	store := NewPostgresStepUpStoreWithPool(mock)

	ttl := 10 * time.Minute

	mock.ExpectExec("DELETE FROM step_up_states WHERE expires_at").
		WillReturnResult(pgxmock.NewResult("DELETE", 0))
	// TM-034: prior states for this session are deleted before insert (cap of 1).
	mock.ExpectExec("DELETE FROM step_up_states WHERE session_id = \\$1").
		WithArgs("sid").
		WillReturnResult(pgxmock.NewResult("DELETE", 0))
	mock.ExpectExec("INSERT INTO step_up_states").
		WithArgs("st-1", "sid", "sub-1", "/admin", pgxmock.AnyArg()).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	err = store.Begin(context.Background(), "st-1", "sid", "sub-1", "/admin", ttl)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresStepUp_Begin_ReplacesPriorSessionState(t *testing.T) {
	// TM-034: a second Begin for the same session issues a per-session DELETE so
	// only the latest state survives (verified via the DELETE ... WHERE session_id).
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()
	store := NewPostgresStepUpStoreWithPool(mock)

	for _, state := range []string{"st-1", "st-2"} {
		mock.ExpectExec("DELETE FROM step_up_states WHERE expires_at").
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		mock.ExpectExec("DELETE FROM step_up_states WHERE session_id = \\$1").
			WithArgs("sid").
			WillReturnResult(pgxmock.NewResult("DELETE", 0))
		mock.ExpectExec("INSERT INTO step_up_states").
			WithArgs(state, "sid", "sub-1", "/admin", pgxmock.AnyArg()).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		require.NoError(t, store.Begin(context.Background(), state, "sid", "sub-1", "/admin", 10*time.Minute))
	}
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestPostgresStepUp_CompleteWithRotation_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()
	store := NewPostgresStepUpStoreWithPool(mock)

	sessionJSON, _ := json.Marshal(&SessionData{UserSub: "sub-1"})
	authTime := time.Now()

	mock.ExpectBegin()
	mock.ExpectQuery("DELETE FROM step_up_states WHERE state = \\$1 AND expires_at > now\\(\\)").
		WithArgs("st-1").
		WillReturnRows(pgxmock.NewRows([]string{"session_id", "expected_sub", "return_to"}).AddRow("sid", "sub-1", "/admin"))
	mock.ExpectQuery("SELECT data FROM sessions").
		WithArgs("sid").
		WillReturnRows(pgxmock.NewRows([]string{"data"}).AddRow(sessionJSON))
	mock.ExpectExec("INSERT INTO sessions").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), "sid").
		WillReturnResult(pgxmock.NewResult("INSERT", 1))
	mock.ExpectExec("DELETE FROM sessions WHERE id = \\$1").
		WithArgs("sid").
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	mock.ExpectCommit()

	rt, newID, err := store.CompleteWithRotation(context.Background(), "st-1", "sub-1", authTime, "1")
	require.NoError(t, err)
	assert.Equal(t, "/admin", rt)
	assert.NotEmpty(t, newID)
	assert.NotEqual(t, "sid", newID)
	require.NoError(t, mock.ExpectationsWereMet())
}
