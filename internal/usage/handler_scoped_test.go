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
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHandleListBudgets_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	h := NewHandler(store)

	budget := 100.0
	mock.ExpectQuery("SELECT (.+) FROM users").
		WillReturnRows(pgxmock.NewRows([]string{"id", "email", "display_name", "monthly_budget_usd", "budget_reset_day", "default_cost_center", "current_spend"}).
			AddRow(uuid.New(), "a@x.com", "A", &budget, 1, nil, 10.0))

	req := adminContext()
	w := httptest.NewRecorder()
	h.HandleListBudgets(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	var resp map[string]json.RawMessage
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	assert.Contains(t, resp, "users")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestHandleQueryByModel_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	h := NewHandler(store)

	mock.ExpectQuery("SELECT (.+) FROM token_usage").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"label", "input_tokens", "output_tokens", "total_cost_usd", "request_count"}).
			AddRow("gpt-4o", 100, 200, 0.05, 3))

	req := adminContext()
	req.URL.RawQuery = "date_start=2026-04-01&date_end=2026-04-30"
	w := httptest.NewRecorder()
	h.HandleQueryByModel(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "gpt-4o")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestHandleQueryByModel_MissingDates(t *testing.T) {
	h := &Handler{}
	req := adminContext()
	w := httptest.NewRecorder()
	h.HandleQueryByModel(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleQueryByCostCenter_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	h := NewHandler(store)

	mock.ExpectQuery("SELECT (.+) FROM token_usage").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"label", "input_tokens", "output_tokens", "total_cost_usd", "request_count"}).
			AddRow("ENG-2026", 100, 200, 0.05, 3))

	req := adminContext()
	req.URL.RawQuery = "date_start=2026-04-01&date_end=2026-04-30"
	w := httptest.NewRecorder()
	h.HandleQueryByCostCenter(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "ENG-2026")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestHandleQueryByCostCenter_WithFilters(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	h := NewHandler(store)

	providerID := uuid.New()
	// cost_center filter + provider filter → 4 args (start, end, cost_center, provider)
	mock.ExpectQuery("SELECT (.+) FROM token_usage").
		WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), "ENG-2026", providerID).
		WillReturnRows(pgxmock.NewRows([]string{"label", "input_tokens", "output_tokens", "total_cost_usd", "request_count"}).
			AddRow("ENG-2026", 100, 200, 0.05, 3))

	req := adminContext()
	req.URL.RawQuery = "date_start=2026-04-01&date_end=2026-04-30&cost_center=ENG-2026&provider_id=" + providerID.String()
	w := httptest.NewRecorder()
	h.HandleQueryByCostCenter(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestHandleListScopedBudgets_AllScopes(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	h := NewHandler(store)

	now := time.Now()
	mock.ExpectQuery("SELECT (.+) FROM budgets ORDER BY").
		WillReturnRows(budgetConfigRow().
			AddRow(uuid.New(), "workspace", uuid.New(), "monthly", 100.0, 1, "fail", true, now, now))

	req := adminContext()
	w := httptest.NewRecorder()
	h.HandleListScopedBudgets(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "budgets")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestHandleListScopedBudgets_FilterByScope(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	h := NewHandler(store)

	now := time.Now()
	mock.ExpectQuery("SELECT (.+) FROM budgets WHERE scope_type").
		WithArgs("user").
		WillReturnRows(budgetConfigRow().
			AddRow(uuid.New(), "user", uuid.New(), "daily", 5.0, 0, "warn", true, now, now))

	req := adminContext()
	req.URL.RawQuery = "scope_type=user"
	w := httptest.NewRecorder()
	h.HandleListScopedBudgets(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestHandleListScopedBudgets_InvalidScope(t *testing.T) {
	h := &Handler{}
	req := adminContext()
	req.URL.RawQuery = "scope_type=bogus"
	w := httptest.NewRecorder()
	h.HandleListScopedBudgets(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleGetScopeSpend_InvalidScopeType(t *testing.T) {
	h := &Handler{}
	req := adminContext()
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("scopeType", "bogus")
	rctx.URLParams.Add("scopeId", uuid.New().String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	h.HandleGetScopeSpend(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleGetScopeSpend_InvalidScopeID(t *testing.T) {
	h := &Handler{}
	req := adminContext()
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("scopeType", "workspace")
	rctx.URLParams.Add("scopeId", "not-a-uuid")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	h.HandleGetScopeSpend(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleGetScopeSpend_NoBudget(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	h := NewHandler(store)

	scopeID := uuid.New()
	mock.ExpectQuery("SELECT (.+) FROM budgets").
		WithArgs("workspace", scopeID).
		WillReturnError(pgx.ErrNoRows)

	req := adminContext()
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("scopeType", "workspace")
	rctx.URLParams.Add("scopeId", scopeID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	h.HandleGetScopeSpend(w, req)
	assert.Equal(t, http.StatusNotFound, w.Code)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestHandleGetScopeSpend_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	h := NewHandler(store)

	scopeID := uuid.New()
	now := time.Now()

	// GetBudget → returns a monthly budget with limit 100.
	mock.ExpectQuery("SELECT (.+) FROM budgets").
		WithArgs("workspace", scopeID).
		WillReturnRows(budgetConfigRow().
			AddRow(uuid.New(), "workspace", scopeID, "monthly", 100.0, 1, "warn", true, now, now))

	// GetScopeSpend → workspace query returns spend 150 (exceeds limit).
	mock.ExpectQuery("workspace_id = \\$1").
		WithArgs(scopeID, pgxmock.AnyArg()).
		WillReturnRows(pgxmock.NewRows([]string{"coalesce"}).AddRow(150.0))

	req := adminContext()
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("scopeType", "workspace")
	rctx.URLParams.Add("scopeId", scopeID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	h.HandleGetScopeSpend(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	var resp map[string]interface{}
	require.NoError(t, json.NewDecoder(w.Body).Decode(&resp))
	assert.Equal(t, 150.0, resp["current_spend"])
	assert.Equal(t, true, resp["exceeded"])
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestHandleSetBudget_Success(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	h := NewHandler(store)

	userID := uuid.New()
	budget := 250.0
	mock.ExpectExec("UPDATE users SET monthly_budget_usd").
		WithArgs(&budget, 15, userID).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	body, _ := json.Marshal(map[string]interface{}{"monthly_budget_usd": budget, "budget_reset_day": 15})
	req := adminContext()
	req.Body = io.NopCloser(bytes.NewReader(body))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("userId", userID.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	h.HandleSetBudget(w, req)

	assert.Equal(t, http.StatusOK, w.Code, "body: %s", w.Body.String())
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestHandleSetBudget_InvalidResetDay(t *testing.T) {
	h := NewHandler(&Store{})
	body, _ := json.Marshal(map[string]interface{}{"monthly_budget_usd": 100.0, "budget_reset_day": 40})
	req := adminContext()
	req.Body = io.NopCloser(bytes.NewReader(body))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("userId", uuid.New().String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	h.HandleSetBudget(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleSetBudget_InvalidUserID(t *testing.T) {
	h := NewHandler(&Store{})
	req := adminContext()
	req.Body = io.NopCloser(bytes.NewReader([]byte(`{"budget_reset_day":1}`)))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("userId", "not-a-uuid")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	h.HandleSetBudget(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestBudgetResourceIDForScope(t *testing.T) {
	id := uuid.New()
	cases := map[string]string{
		"workspace":       "budget-" + id.String(),
		"user":            "budget-user-" + id.String(),
		"service_account": "budget-sa-" + id.String(),
		"integration_key": "budget-key-" + id.String(),
		"provider":        "budget-provider-" + id.String(),
		"deployment":      "budget-deployment-" + id.String(),
		"unknown":         "budget-" + id.String(), // default fallback
	}
	for scope, want := range cases {
		assert.Equal(t, want, budgetResourceIDForScope(scope, id), "scope=%s", scope)
	}
}
