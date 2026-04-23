package usage

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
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

	timestamp, _ := time.Parse(time.RFC3339, "2026-04-19T12:00:00Z")
	rows := pgxmock.NewRows([]string{"user", "workspace", "cost_center", "model_id", "input_tokens", "output_tokens", "cost_usd", "created_at"}).
		AddRow("alice", "Personal", "ENG-2026", "gpt-4o", 100, 200, 0.015, timestamp)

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

func TestHandleQueryByTime_MissingDates(t *testing.T) {
	h := &Handler{}
	req := adminContext()
	w := httptest.NewRecorder()

	h.HandleQueryByTime(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleQueryByTime_InvalidGranularity(t *testing.T) {
	h := &Handler{}
	req := adminContext()
	req.URL.RawQuery = "date_start=2026-04-01&date_end=2026-04-30&granularity=hourly"
	w := httptest.NewRecorder()

	h.HandleQueryByTime(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleQueryByTime_Daily(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	h := NewHandler(store)

	rows := pgxmock.NewRows([]string{"label", "input_tokens", "output_tokens", "total_cost_usd", "request_count"}).
		AddRow("2026-04-15", 1000, 2000, 0.05, 10).
		AddRow("2026-04-16", 500, 1000, 0.025, 5)

	mock.ExpectQuery("SELECT (.+) FROM token_usage").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(rows)

	req := adminContext()
	req.URL.RawQuery = "date_start=2026-04-15&date_end=2026-04-17&granularity=daily"
	w := httptest.NewRecorder()

	h.HandleQueryByTime(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp map[string][]UsageData
	err = json.NewDecoder(w.Body).Decode(&resp)
	require.NoError(t, err)
	assert.Len(t, resp["data"], 2)
	assert.Equal(t, "2026-04-15", resp["data"][0].Label)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestHandleQueryByTime_Weekly(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	h := NewHandler(store)

	// Week of April 14-20, 2026 (Monday-Sunday)
	rows := pgxmock.NewRows([]string{"label", "input_tokens", "output_tokens", "total_cost_usd", "request_count"}).
		AddRow("2026-04-14", 3000, 6000, 0.15, 30)

	mock.ExpectQuery("SELECT (.+) FROM token_usage").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(rows)

	req := adminContext()
	req.URL.RawQuery = "date_start=2026-04-14&date_end=2026-04-21&granularity=weekly"
	w := httptest.NewRecorder()

	h.HandleQueryByTime(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp map[string][]UsageData
	err = json.NewDecoder(w.Body).Decode(&resp)
	require.NoError(t, err)
	assert.Len(t, resp["data"], 1)
	assert.Equal(t, "2026-04-14", resp["data"][0].Label) // Monday
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestHandleQueryByTime_Monthly(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	h := NewHandler(store)

	rows := pgxmock.NewRows([]string{"label", "input_tokens", "output_tokens", "total_cost_usd", "request_count"}).
		AddRow("2026-04-01", 5000, 10000, 0.25, 50).
		AddRow("2026-05-01", 3000, 6000, 0.15, 30)

	mock.ExpectQuery("SELECT (.+) FROM token_usage").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(rows)

	req := adminContext()
	req.URL.RawQuery = "date_start=2026-04-01&date_end=2026-05-31&granularity=monthly"
	w := httptest.NewRecorder()

	h.HandleQueryByTime(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp map[string][]UsageData
	err = json.NewDecoder(w.Body).Decode(&resp)
	require.NoError(t, err)
	assert.Len(t, resp["data"], 2)
	assert.Equal(t, "2026-04-01", resp["data"][0].Label)
	assert.Equal(t, "2026-05-01", resp["data"][1].Label)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestHandleCreateOverride_InvalidUserID(t *testing.T) {
	h := &Handler{}
	req := adminContext()
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("userId", "invalid")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	body := bytes.NewReader([]byte(`{"override_usd": 100.0, "expires_at": "2026-05-01T00:00:00Z", "reason": "test"}`))
	req.Body = io.NopCloser(body)

	w := httptest.NewRecorder()
	h.HandleCreateOverride(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleCreateOverride_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	h := NewHandler(store)

	userID := uuid.New()
	expiresAt := time.Now().Add(30 * 24 * time.Hour).Format(time.RFC3339)

	mock.ExpectExec("INSERT INTO budget_overrides").
		WithArgs(userID, 100.0, pgxmock.AnyArg(), pgxmock.AnyArg(), "Q2 spike").
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	req := adminContext()
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("userId", userID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	body := bytes.NewReader([]byte(`{"override_usd": 100.0, "expires_at": "` + expiresAt + `", "reason": "Q2 spike"}`))
	req.Body = io.NopCloser(body)
	req.Method = "POST"

	w := httptest.NewRecorder()
	h.HandleCreateOverride(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestHandleListOverrides_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	h := NewHandler(store)

	userID := uuid.New()
	overrideID := uuid.New()
	grantedBy := uuid.New()

	rows := pgxmock.NewRows([]string{"id", "user_id", "override_usd", "expires_at", "granted_by", "reason", "created_at"}).
		AddRow(overrideID, userID, 150.0, time.Now().Add(10*24*time.Hour), &grantedBy, "test", time.Now())

	mock.ExpectQuery("SELECT (.+) FROM budget_overrides").
		WithArgs(userID).
		WillReturnRows(rows)

	req := adminContext()
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("userId", userID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	h.HandleListOverrides(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var resp map[string]interface{}
	err = json.NewDecoder(w.Body).Decode(&resp)
	require.NoError(t, err)
	assert.Contains(t, resp, "overrides")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestHandleQueryByUser_WithProviderFilter(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	h := NewHandler(store)

	providerID := uuid.New()

	rows := pgxmock.NewRows([]string{"label", "input_tokens", "output_tokens", "total_cost_usd", "request_count"}).
		AddRow("alice", 1000, 2000, 0.05, 10)

	mock.ExpectQuery("SELECT (.+) FROM token_usage").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), providerID).
		WillReturnRows(rows)

	req := adminContext()
	req.URL.RawQuery = "date_start=2026-04-01&date_end=2026-04-30&provider_id=" + providerID.String()
	w := httptest.NewRecorder()

	h.HandleQueryByUser(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestHandleQueryByWorkspace_UsesWorkspaceSnapshots(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	h := NewHandler(store)
	workspaceID := uuid.New()

	rows := pgxmock.NewRows([]string{"label", "input_tokens", "output_tokens", "total_cost_usd", "request_count"}).
		AddRow("Deleted Project Alpha", 1200, 800, 0.11, 4)

	mock.ExpectQuery("SELECT COALESCE\\(tu.workspace_name, 'Personal'\\)").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), workspaceID).
		WillReturnRows(rows)

	req := adminContext()
	req.URL.RawQuery = "date_start=2026-04-01&date_end=2026-04-30&workspace_id=" + workspaceID.String()
	w := httptest.NewRecorder()

	h.HandleQueryByWorkspace(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "Deleted Project Alpha")
}

func TestHandleExportCSV_UsesWorkspaceSnapshotColumn(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	h := NewHandler(store)

	timestamp, _ := time.Parse(time.RFC3339, "2026-04-19T12:00:00Z")
	rows := pgxmock.NewRows([]string{"user", "workspace", "cost_center", "model_id", "input_tokens", "output_tokens", "cost_usd", "created_at"}).
		AddRow("alice", "Deleted Project Alpha", "ENG-2026-AI", "gpt-4o", 100, 200, 0.015, timestamp)

	mock.ExpectQuery("SELECT\\s+COALESCE\\(u.display_name, u.email\\) as user,\\s+COALESCE\\(tu.workspace_name, 'Personal'\\) as workspace").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(rows)

	req := adminContext()
	req.URL.RawQuery = "date_start=2026-04-01&date_end=2026-04-30"
	w := httptest.NewRecorder()

	h.HandleExportCSV(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "Deleted Project Alpha")
}
