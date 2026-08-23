package usage

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pashagolub/pgxmock/v3"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// withAdminUser attaches an admin user to the context for handler tests.
func withAdminUser(ctx context.Context) context.Context {
	return auth.WithUser(ctx, &models.User{ID: uuid.New(), Email: "admin@example.com", Groups: []string{"platform-admins"}})
}

func pgxMockNoRows() error { return pgx.ErrNoRows }

func guardrailHandler(t *testing.T) (*Handler, pgxmock.PgxPoolIface) {
	t.Helper()
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	h := NewHandler(nil).WithGuardrailStore(NewGuardrailStore(mock))
	return h, mock
}

func TestHandleCreateGuardrail_MissingUser(t *testing.T) {
	h := NewHandler(nil).WithGuardrailStore(&GuardrailStore{})
	req := httptest.NewRequest(http.MethodPost, "/admin/guardrails", bytes.NewReader([]byte(`{}`)))
	w := httptest.NewRecorder()
	h.HandleCreateGuardrail(w, req)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandleCreateGuardrail_Validation(t *testing.T) {
	tests := []struct {
		name string
		body map[string]interface{}
		want int
	}{
		{
			name: "missing name",
			body: map[string]interface{}{"workspace_id": uuid.New().String(), "rule_type": "content_filter", "config": json.RawMessage(`{"a":1}`)},
			want: http.StatusBadRequest,
		},
		{
			name: "invalid workspace id",
			body: map[string]interface{}{"name": "g", "workspace_id": "nope", "rule_type": "content_filter", "config": json.RawMessage(`{"a":1}`)},
			want: http.StatusBadRequest,
		},
		{
			name: "invalid rule type",
			body: map[string]interface{}{"name": "g", "workspace_id": uuid.New().String(), "rule_type": "bogus", "config": json.RawMessage(`{"a":1}`)},
			want: http.StatusBadRequest,
		},
		{
			name: "invalid action",
			body: map[string]interface{}{"name": "g", "workspace_id": uuid.New().String(), "rule_type": "content_filter", "action": "nuke", "config": json.RawMessage(`{"a":1}`)},
			want: http.StatusBadRequest,
		},
		{
			name: "missing config",
			body: map[string]interface{}{"name": "g", "workspace_id": uuid.New().String(), "rule_type": "content_filter"},
			want: http.StatusBadRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := NewHandler(nil).WithGuardrailStore(&GuardrailStore{})
			body, _ := json.Marshal(tt.body)
			req := httptest.NewRequest(http.MethodPost, "/admin/guardrails", bytes.NewReader(body))
			req = req.WithContext(withAdminUser(req.Context()))
			w := httptest.NewRecorder()
			h.HandleCreateGuardrail(w, req)
			assert.Equal(t, tt.want, w.Code, "body: %s", w.Body.String())
		})
	}
}

func TestHandleCreateGuardrail_Success(t *testing.T) {
	h, mock := guardrailHandler(t)
	defer mock.Close()

	wsID := uuid.New()
	newID := uuid.New()
	now := time.Now()

	mock.ExpectQuery("SELECT COUNT").
		WithArgs(wsID).
		WillReturnRows(pgxmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery("INSERT INTO guardrails").
		WithArgs(wsID, "block-secrets", "", "content_filter", pgxmock.AnyArg(), "block", 0, true).
		WillReturnRows(pgxmock.NewRows([]string{"id", "created_at", "updated_at"}).AddRow(newID, now, now))

	body, _ := json.Marshal(map[string]interface{}{
		"workspace_id": wsID.String(),
		"name":         "block-secrets",
		"rule_type":    "content_filter",
		"config":       json.RawMessage(`{"threshold":0.5}`),
	})
	req := httptest.NewRequest(http.MethodPost, "/admin/guardrails", bytes.NewReader(body))
	req = req.WithContext(withAdminUser(req.Context()))
	w := httptest.NewRecorder()
	h.HandleCreateGuardrail(w, req)

	assert.Equal(t, http.StatusCreated, w.Code, "body: %s", w.Body.String())
	var g Guardrail
	require.NoError(t, json.NewDecoder(w.Body).Decode(&g))
	assert.Equal(t, newID, g.ID)
	assert.Equal(t, "block", g.Action) // defaulted
	assert.True(t, g.Enabled)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestHandleCreateGuardrail_StoreDisabled(t *testing.T) {
	h := NewHandler(nil) // no guardrail store
	body, _ := json.Marshal(map[string]interface{}{
		"workspace_id": uuid.New().String(),
		"name":         "g",
		"rule_type":    "content_filter",
		"config":       json.RawMessage(`{"a":1}`),
	})
	req := httptest.NewRequest(http.MethodPost, "/admin/guardrails", bytes.NewReader(body))
	req = req.WithContext(withAdminUser(req.Context()))
	w := httptest.NewRecorder()
	h.HandleCreateGuardrail(w, req)
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
}

func TestHandleListGuardrails_Success(t *testing.T) {
	h, mock := guardrailHandler(t)
	defer mock.Close()

	wsID := uuid.New()
	now := time.Now()
	mock.ExpectQuery("SELECT (.+) FROM guardrails").
		WithArgs(wsID).
		WillReturnRows(pgxmock.NewRows([]string{"id", "workspace_id", "name", "description", "rule_type", "config", "action", "priority", "enabled", "created_at", "updated_at"}).
			AddRow(uuid.New(), wsID, "g1", "", "content_filter", json.RawMessage(`{}`), "block", 1, true, now, now))

	req := httptest.NewRequest(http.MethodGet, "/admin/guardrails?workspace_id="+wsID.String(), nil)
	req = req.WithContext(withAdminUser(req.Context()))
	w := httptest.NewRecorder()
	h.HandleListGuardrails(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "g1")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestHandleListGuardrails_MissingWorkspaceID(t *testing.T) {
	h := NewHandler(nil).WithGuardrailStore(&GuardrailStore{})
	req := httptest.NewRequest(http.MethodGet, "/admin/guardrails", nil)
	req = req.WithContext(withAdminUser(req.Context()))
	w := httptest.NewRecorder()
	h.HandleListGuardrails(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleUpdateGuardrail_Success(t *testing.T) {
	h, mock := guardrailHandler(t)
	defer mock.Close()

	id := uuid.New()
	wsID := uuid.New()
	now := time.Now()

	// Get existing.
	mock.ExpectQuery("SELECT (.+) FROM guardrails WHERE id").
		WithArgs(id).
		WillReturnRows(pgxmock.NewRows([]string{"id", "workspace_id", "name", "description", "rule_type", "config", "action", "priority", "enabled", "created_at", "updated_at"}).
			AddRow(id, wsID, "old", "", "content_filter", json.RawMessage(`{}`), "block", 1, true, now, now))
	// Update.
	mock.ExpectExec("UPDATE guardrails SET").
		WithArgs(id, "new-name", "", "content_filter", pgxmock.AnyArg(), "warn", 1, false).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))

	enabled := false
	body, _ := json.Marshal(map[string]interface{}{"name": "new-name", "action": "warn", "enabled": &enabled})
	req := httptest.NewRequest(http.MethodPut, "/admin/guardrails/"+id.String(), bytes.NewReader(body))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("guardrailId", id.String())
	req = req.WithContext(context.WithValue(withAdminUser(req.Context()), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	h.HandleUpdateGuardrail(w, req)

	assert.Equal(t, http.StatusOK, w.Code, "body: %s", w.Body.String())
	var g Guardrail
	require.NoError(t, json.NewDecoder(w.Body).Decode(&g))
	assert.Equal(t, "new-name", g.Name)
	assert.Equal(t, "warn", g.Action)
	assert.False(t, g.Enabled)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestHandleUpdateGuardrail_NotFound(t *testing.T) {
	h, mock := guardrailHandler(t)
	defer mock.Close()

	id := uuid.New()
	mock.ExpectQuery("SELECT (.+) FROM guardrails WHERE id").
		WithArgs(id).
		WillReturnError(pgxMockNoRows())

	req := httptest.NewRequest(http.MethodPut, "/admin/guardrails/"+id.String(), bytes.NewReader([]byte(`{"name":"x"}`)))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("guardrailId", id.String())
	req = req.WithContext(context.WithValue(withAdminUser(req.Context()), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	h.HandleUpdateGuardrail(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestHandleUpdateGuardrail_InvalidID(t *testing.T) {
	h := NewHandler(nil).WithGuardrailStore(&GuardrailStore{})
	req := httptest.NewRequest(http.MethodPut, "/admin/guardrails/bad", bytes.NewReader([]byte(`{}`)))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("guardrailId", "bad")
	req = req.WithContext(context.WithValue(withAdminUser(req.Context()), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	h.HandleUpdateGuardrail(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleDeleteGuardrail_Success(t *testing.T) {
	h, mock := guardrailHandler(t)
	defer mock.Close()

	id := uuid.New()
	mock.ExpectExec("DELETE FROM guardrails").
		WithArgs(id).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))

	req := httptest.NewRequest(http.MethodDelete, "/admin/guardrails/"+id.String(), nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("guardrailId", id.String())
	req = req.WithContext(context.WithValue(withAdminUser(req.Context()), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	h.HandleDeleteGuardrail(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestHandleDeleteGuardrail_InvalidID(t *testing.T) {
	h := NewHandler(nil).WithGuardrailStore(&GuardrailStore{})
	req := httptest.NewRequest(http.MethodDelete, "/admin/guardrails/bad", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("guardrailId", "bad")
	req = req.WithContext(context.WithValue(withAdminUser(req.Context()), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	h.HandleDeleteGuardrail(w, req)
	assert.Equal(t, http.StatusBadRequest, w.Code)
}
