package usage

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func adminContext() *http.Request {
	req := httptest.NewRequest("GET", "/", nil)
	ctx := auth.WithUser(req.Context(), &models.User{
		ID:     uuid.New(),
		Groups: []string{"platform-admins"},
	})
	return req.WithContext(ctx)
}

func TestHandleQueryByUser_MissingDates(t *testing.T) {
	h := &Handler{}
	req := adminContext()
	w := httptest.NewRecorder()

	h.HandleQueryByUser(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleQueryByUser_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	h := NewHandler(store)

	rows := pgxmock.NewRows([]string{"label", "input_tokens", "output_tokens", "total_cost_usd", "request_count"}).
		AddRow("alice", 1000, 2000, 0.05, 10).
		AddRow("bob", 500, 1000, 0.025, 5)

	mock.ExpectQuery("SELECT (.+) FROM token_usage").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(rows)

	req := adminContext()
	req.URL.RawQuery = "date_start=2026-04-01&date_end=2026-04-30"
	w := httptest.NewRecorder()

	h.HandleQueryByUser(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp map[string][]UsageData
	err = json.NewDecoder(w.Body).Decode(&resp)
	require.NoError(t, err)
	assert.Len(t, resp["data"], 2)
	assert.Equal(t, "alice", resp["data"][0].Label)
	assert.Equal(t, 1000, resp["data"][0].InputTokens)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestHandleExportCSV_MissingDates(t *testing.T) {
	h := &Handler{}
	req := adminContext()
	w := httptest.NewRecorder()

	h.HandleExportCSV(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleExportCSV_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	h := NewHandler(store)

	rows := pgxmock.NewRows([]string{"user", "workspace", "cost_center", "model_id", "input_tokens", "output_tokens", "cost_usd", "created_at"}).
		AddRow("alice", "Personal", "ENG-2026", "gpt-4o", 100, 200, 0.015, "2026-04-19T12:00:00Z")

	mock.ExpectQuery("SELECT (.+) FROM token_usage").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(rows)

	req := adminContext()
	req.URL.RawQuery = "date_start=2026-04-01&date_end=2026-04-30"
	w := httptest.NewRecorder()

	h.HandleExportCSV(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "text/csv", w.Header().Get("Content-Type"))
	assert.Contains(t, w.Header().Get("Content-Disposition"), "attachment")
	assert.Contains(t, w.Body.String(), "User,Workspace,Cost Center")
	require.NoError(t, mock.ExpectationsWereMet())
}
