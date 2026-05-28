package usage

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/models"
)

// Task 13: Comprehensive unit tests for admin API budget endpoints

func TestHandleUpsertScopedBudget_Validation(t *testing.T) {
	tests := []struct {
		name           string
		requestBody    map[string]interface{}
		wantStatusCode int
	}{
		{
			name: "invalid scope type",
			requestBody: map[string]interface{}{
				"scope_type":           "invalid",
				"scope_id":             uuid.New().String(),
				"period_type":          "monthly",
				"limit_usd":            100.0,
				"reset_day":            1,
				"over_budget_behavior": "fail",
			},
			wantStatusCode: http.StatusBadRequest,
		},
		{
			name: "invalid scope id - not a UUID",
			requestBody: map[string]interface{}{
				"scope_type":           "workspace",
				"scope_id":             "not-a-uuid",
				"period_type":          "monthly",
				"limit_usd":            100.0,
				"reset_day":            1,
				"over_budget_behavior": "fail",
			},
			wantStatusCode: http.StatusBadRequest,
		},
		{
			name: "invalid period type",
			requestBody: map[string]interface{}{
				"scope_type":           "user",
				"scope_id":             uuid.New().String(),
				"period_type":          "yearly",
				"limit_usd":            100.0,
				"reset_day":            1,
				"over_budget_behavior": "fail",
			},
			wantStatusCode: http.StatusBadRequest,
		},
		{
			name: "invalid limit - zero",
			requestBody: map[string]interface{}{
				"scope_type":           "workspace",
				"scope_id":             uuid.New().String(),
				"period_type":          "monthly",
				"limit_usd":            0.0,
				"reset_day":            1,
				"over_budget_behavior": "fail",
			},
			wantStatusCode: http.StatusBadRequest,
		},
		{
			name: "invalid limit - negative",
			requestBody: map[string]interface{}{
				"scope_type":           "workspace",
				"scope_id":             uuid.New().String(),
				"period_type":          "monthly",
				"limit_usd":            -50.0,
				"reset_day":            1,
				"over_budget_behavior": "fail",
			},
			wantStatusCode: http.StatusBadRequest,
		},
		{
			name: "invalid reset day for monthly - too low",
			requestBody: map[string]interface{}{
				"scope_type":           "workspace",
				"scope_id":             uuid.New().String(),
				"period_type":          "monthly",
				"limit_usd":            100.0,
				"reset_day":            0,
				"over_budget_behavior": "fail",
			},
			wantStatusCode: http.StatusBadRequest,
		},
		{
			name: "invalid reset day for monthly - too high",
			requestBody: map[string]interface{}{
				"scope_type":           "workspace",
				"scope_id":             uuid.New().String(),
				"period_type":          "monthly",
				"limit_usd":            100.0,
				"reset_day":            29,
				"over_budget_behavior": "fail",
			},
			wantStatusCode: http.StatusBadRequest,
		},
		{
			name: "invalid reset day for weekly - too low",
			requestBody: map[string]interface{}{
				"scope_type":           "workspace",
				"scope_id":             uuid.New().String(),
				"period_type":          "weekly",
				"limit_usd":            100.0,
				"reset_day":            0,
				"over_budget_behavior": "fail",
			},
			wantStatusCode: http.StatusBadRequest,
		},
		{
			name: "invalid reset day for weekly - too high",
			requestBody: map[string]interface{}{
				"scope_type":           "workspace",
				"scope_id":             uuid.New().String(),
				"period_type":          "weekly",
				"limit_usd":            100.0,
				"reset_day":            8,
				"over_budget_behavior": "fail",
			},
			wantStatusCode: http.StatusBadRequest,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create handler with nil store (validation happens before DB access)
			handler := &Handler{
				store:   nil,
				checker: nil,
			}

			// Marshal request body
			body, err := json.Marshal(tt.requestBody)
			if err != nil {
				t.Fatalf("failed to marshal request body: %v", err)
			}

			// Create request
			req := httptest.NewRequest(http.MethodPut, "/admin/budgets/scoped", bytes.NewReader(body))

			// Add user to context (required by handler)
			user := &models.User{
				ID:    uuid.New(),
				Email: "admin@example.com",
			}
			ctx := auth.WithUser(req.Context(), user)
			req = req.WithContext(ctx)

			// Record response
			w := httptest.NewRecorder()

			// Call handler
			handler.HandleUpsertScopedBudget(w, req)

			// Verify status code
			if w.Code != tt.wantStatusCode {
				t.Errorf("status code = %d, want %d (body: %s)", w.Code, tt.wantStatusCode, w.Body.String())
			}
		})
	}
}

func TestHandleUpsertScopedBudget_MissingUser(t *testing.T) {
	handler := &Handler{
		store:   nil,
		checker: nil,
	}

	reqBody := map[string]interface{}{
		"scope_type":  "workspace",
		"scope_id":    uuid.New().String(),
		"period_type": "monthly",
		"limit_usd":   100.0,
		"reset_day":   1,
	}

	body, _ := json.Marshal(reqBody)
	req := httptest.NewRequest(http.MethodPut, "/admin/budgets/scoped", bytes.NewReader(body))
	// No user in context
	w := httptest.NewRecorder()

	handler.HandleUpsertScopedBudget(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("status code = %d, want %d", w.Code, http.StatusUnauthorized)
	}
}

func TestHandleUpsertScopedBudget_InvalidJSON(t *testing.T) {
	handler := &Handler{
		store:   nil,
		checker: nil,
	}

	req := httptest.NewRequest(http.MethodPut, "/admin/budgets/scoped", bytes.NewReader([]byte("invalid json")))

	user := &models.User{
		ID:    uuid.New(),
		Email: "admin@example.com",
	}
	ctx := auth.WithUser(req.Context(), user)
	req = req.WithContext(ctx)

	w := httptest.NewRecorder()

	handler.HandleUpsertScopedBudget(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status code = %d, want %d", w.Code, http.StatusBadRequest)
	}

	var resp map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&resp); err == nil {
		if errCode, ok := resp["error"].(string); ok && errCode != "INVALID_BODY" {
			t.Errorf("error code = %q, want INVALID_BODY", errCode)
		}
	}
}

func TestHandleDeleteScopedBudget_InvalidUUID(t *testing.T) {
	handler := &Handler{
		store:   nil,
		checker: nil,
	}

	req := httptest.NewRequest(http.MethodDelete, "/admin/budgets/scoped/not-a-uuid", nil)

	// Add chi URL param
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("budgetId", "not-a-uuid")
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	user := &models.User{
		ID:    uuid.New(),
		Email: "admin@example.com",
	}
	ctx := auth.WithUser(req.Context(), user)
	req = req.WithContext(ctx)

	w := httptest.NewRecorder()

	handler.HandleDeleteScopedBudget(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("status code = %d, want %d", w.Code, http.StatusBadRequest)
	}
}

func TestHandleDeleteScopedBudget_MissingUser(t *testing.T) {
	handler := &Handler{
		store:   nil,
		checker: nil,
	}

	req := httptest.NewRequest(http.MethodDelete, "/admin/budgets/scoped/"+uuid.New().String(), nil)

	// Add chi URL param
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("budgetId", uuid.New().String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))

	// No user in context
	w := httptest.NewRecorder()

	handler.HandleDeleteScopedBudget(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Errorf("status code = %d, want %d", w.Code, http.StatusUnauthorized)
	}
}

func TestIsValidScopeType(t *testing.T) {
	tests := []struct {
		scopeType string
		want      bool
	}{
		{"user", true},
		{"workspace", true},
		{"service_account", true},
		{"integration_key", true},
		{"provider", true},
		{"deployment", true},
		{"invalid", false},
		{"", false},
		{"WORKSPACE", false}, // case sensitive
	}

	for _, tt := range tests {
		t.Run(tt.scopeType, func(t *testing.T) {
			got := isValidScopeType(tt.scopeType)
			if got != tt.want {
				t.Errorf("isValidScopeType(%q) = %v, want %v", tt.scopeType, got, tt.want)
			}
		})
	}
}
