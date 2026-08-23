package usage

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/admin"
	"github.com/redhat/chatplatform/internal/audit"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/api"
)

// ServiceAccountResolver resolves a service account by its Keycloak clientID.
// Used when an admin mints a gateway key owned by a service account rather than
// a user. *auth.ServiceAccountStore satisfies this.
type ServiceAccountResolver interface {
	GetByClientID(ctx context.Context, clientID string) (*auth.ServiceAccountRecord, error)
}

// Handler handles usage analytics API endpoints
type Handler struct {
	store           *Store
	checker         rebac.Checker                  // Phase 8: for SpiceDB budget tuple seeding (nil OK for backward compat)
	gatewayKeyStore *auth.GatewayKeyStore          // Phase 9: gateway key CRUD (nil = disabled)
	guardrailStore  *GuardrailStore                 // Phase 9: guardrail CRUD (nil = disabled)
	serviceAccounts ServiceAccountResolver          // resolve SA by clientID for SA-owned gateway keys (nil = disabled)
}

// NewHandler creates a new usage handler
func NewHandler(store *Store) *Handler {
	return &Handler{
		store:   store,
		checker: nil, // Nil OK — scoped budget endpoints will 500 if checker is not set
	}
}

// NewHandlerWithChecker creates a usage handler with a ReBAC checker for multi-scope budget support.
func NewHandlerWithChecker(store *Store, checker rebac.Checker) *Handler {
	return &Handler{
		store:   store,
		checker: checker,
	}
}

// WithGuardrailStore wires the guardrail store, enabling the guardrail CRUD
// endpoints (they are unmounted while it is nil). Must be called before
// RegisterRoutes.
func (h *Handler) WithGuardrailStore(store *GuardrailStore) *Handler {
	h.guardrailStore = store
	return h
}

// WithGatewayKeyStore wires the gateway-key store, enabling the gateway-key CRUD
// endpoints (they are unmounted while it is nil). Must be called before
// RegisterRoutes.
func (h *Handler) WithGatewayKeyStore(store *auth.GatewayKeyStore) *Handler {
	h.gatewayKeyStore = store
	return h
}

// WithServiceAccountStore wires the service-account registry resolver, enabling
// admins to mint service-account-owned gateway keys by clientID. Must be called
// before RegisterRoutes.
func (h *Handler) WithServiceAccountStore(r ServiceAccountResolver) *Handler {
	h.serviceAccounts = r
	return h
}

// UsageData represents aggregated usage data
type UsageData struct {
	Label         string  `json:"label"`
	InputTokens   int     `json:"input_tokens"`
	OutputTokens  int     `json:"output_tokens"`
	TotalCostUSD  float64 `json:"total_cost_usd"`
	RequestCount  int     `json:"request_count"`
}

// HandleQueryByUser returns usage aggregated by user
func (h *Handler) HandleQueryByUser(w http.ResponseWriter, r *http.Request) {
	dateStart, dateEnd, err := parseDateRange(r)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_DATES", err.Error())
		return
	}

	userID := r.URL.Query().Get("user_id")
	providerID := r.URL.Query().Get("provider_id")

	query := `
		SELECT COALESCE(u.display_name, u.email) as label,
		       SUM(tu.input_tokens)::int as input_tokens,
		       SUM(tu.output_tokens)::int as output_tokens,
		       COALESCE(SUM(tu.cost_usd), 0) as total_cost_usd,
		       COUNT(*)::int as request_count
		FROM token_usage tu
		JOIN users u ON tu.user_id = u.id
		WHERE tu.created_at >= $1 AND tu.created_at < $2
	`
	args := []interface{}{dateStart, dateEnd}

	if userID != "" {
		query += fmt.Sprintf(" AND tu.user_id = $%d", len(args)+1)
		args = append(args, userID)
	}
	if providerID != "" {
		providerUUID, err := uuid.Parse(providerID)
		if err == nil {
			query += fmt.Sprintf(" AND tu.provider_id = $%d", len(args)+1)
			args = append(args, providerUUID)
		}
	}

	query += " GROUP BY u.id, u.display_name, u.email ORDER BY total_cost_usd DESC"

	rows, err := h.store.pool.Query(r.Context(), query, args...)
	if err != nil {
		slog.Error("query by user failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "query failed")
		return
	}
	defer rows.Close()

	var data []UsageData
	for rows.Next() {
		var d UsageData
		if err := rows.Scan(&d.Label, &d.InputTokens, &d.OutputTokens, &d.TotalCostUSD, &d.RequestCount); err != nil {
			slog.Error("scan row failed", "error", err)
			continue
		}
		data = append(data, d)
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"data": data})
}

// HandleQueryByWorkspace returns usage aggregated by workspace
func (h *Handler) HandleQueryByWorkspace(w http.ResponseWriter, r *http.Request) {
	dateStart, dateEnd, err := parseDateRange(r)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_DATES", err.Error())
		return
	}

	workspaceID := r.URL.Query().Get("workspace_id")
	providerID := r.URL.Query().Get("provider_id")

	query := `
		SELECT COALESCE(tu.workspace_name, 'Personal') as label,
		       SUM(tu.input_tokens)::int as input_tokens,
		       SUM(tu.output_tokens)::int as output_tokens,
		       COALESCE(SUM(tu.cost_usd), 0) as total_cost_usd,
		       COUNT(*)::int as request_count
		FROM token_usage tu
		WHERE tu.created_at >= $1 AND tu.created_at < $2
	`
	args := []interface{}{dateStart, dateEnd}

	if workspaceID != "" {
		workspaceUUID, err := uuid.Parse(workspaceID)
		if err == nil {
			query += fmt.Sprintf(" AND tu.workspace_id_snapshot = $%d", len(args)+1)
			args = append(args, workspaceUUID)
		}
	}
	if providerID != "" {
		providerUUID, err := uuid.Parse(providerID)
		if err == nil {
			query += fmt.Sprintf(" AND tu.provider_id = $%d", len(args)+1)
			args = append(args, providerUUID)
		}
	}

	query += " GROUP BY tu.workspace_id_snapshot, tu.workspace_name ORDER BY total_cost_usd DESC"

	rows, err := h.store.pool.Query(r.Context(), query, args...)
	if err != nil {
		slog.Error("query by workspace failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "query failed")
		return
	}
	defer rows.Close()

	var data []UsageData
	for rows.Next() {
		var d UsageData
		if err := rows.Scan(&d.Label, &d.InputTokens, &d.OutputTokens, &d.TotalCostUSD, &d.RequestCount); err != nil {
			slog.Error("scan row failed", "error", err)
			continue
		}
		data = append(data, d)
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"data": data})
}

// HandleQueryByCostCenter returns usage aggregated by cost center
func (h *Handler) HandleQueryByCostCenter(w http.ResponseWriter, r *http.Request) {
	dateStart, dateEnd, err := parseDateRange(r)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_DATES", err.Error())
		return
	}

	costCenter := r.URL.Query().Get("cost_center")
	providerID := r.URL.Query().Get("provider_id")

	query := `
		SELECT COALESCE(tu.cost_center, '(Unassigned)') as label,
		       SUM(tu.input_tokens)::int as input_tokens,
		       SUM(tu.output_tokens)::int as output_tokens,
		       COALESCE(SUM(tu.cost_usd), 0) as total_cost_usd,
		       COUNT(*)::int as request_count
		FROM token_usage tu
		WHERE tu.created_at >= $1 AND tu.created_at < $2
	`
	args := []interface{}{dateStart, dateEnd}

	if costCenter != "" {
		query += fmt.Sprintf(" AND tu.cost_center = $%d", len(args)+1)
		args = append(args, costCenter)
	}
	if providerID != "" {
		providerUUID, err := uuid.Parse(providerID)
		if err == nil {
			query += fmt.Sprintf(" AND tu.provider_id = $%d", len(args)+1)
			args = append(args, providerUUID)
		}
	}

	query += " GROUP BY tu.cost_center ORDER BY total_cost_usd DESC"

	rows, err := h.store.pool.Query(r.Context(), query, args...)
	if err != nil {
		slog.Error("query by cost center failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "query failed")
		return
	}
	defer rows.Close()

	var data []UsageData
	for rows.Next() {
		var d UsageData
		if err := rows.Scan(&d.Label, &d.InputTokens, &d.OutputTokens, &d.TotalCostUSD, &d.RequestCount); err != nil {
			slog.Error("scan row failed", "error", err)
			continue
		}
		data = append(data, d)
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"data": data})
}

// HandleQueryByModel returns usage aggregated by model
func (h *Handler) HandleQueryByModel(w http.ResponseWriter, r *http.Request) {
	dateStart, dateEnd, err := parseDateRange(r)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_DATES", err.Error())
		return
	}

	modelID := r.URL.Query().Get("model_id")
	providerID := r.URL.Query().Get("provider_id")

	query := `
		SELECT tu.model_id as label,
		       SUM(tu.input_tokens)::int as input_tokens,
		       SUM(tu.output_tokens)::int as output_tokens,
		       COALESCE(SUM(tu.cost_usd), 0) as total_cost_usd,
		       COUNT(*)::int as request_count
		FROM token_usage tu
		WHERE tu.created_at >= $1 AND tu.created_at < $2
	`
	args := []interface{}{dateStart, dateEnd}

	if modelID != "" {
		query += fmt.Sprintf(" AND tu.model_id = $%d", len(args)+1)
		args = append(args, modelID)
	}
	if providerID != "" {
		providerUUID, err := uuid.Parse(providerID)
		if err == nil {
			query += fmt.Sprintf(" AND tu.provider_id = $%d", len(args)+1)
			args = append(args, providerUUID)
		}
	}

	query += " GROUP BY tu.model_id ORDER BY total_cost_usd DESC"

	rows, err := h.store.pool.Query(r.Context(), query, args...)
	if err != nil {
		slog.Error("query by model failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "query failed")
		return
	}
	defer rows.Close()

	var data []UsageData
	for rows.Next() {
		var d UsageData
		if err := rows.Scan(&d.Label, &d.InputTokens, &d.OutputTokens, &d.TotalCostUSD, &d.RequestCount); err != nil {
			slog.Error("scan row failed", "error", err)
			continue
		}
		data = append(data, d)
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"data": data})
}

// HandleQueryByTime returns usage aggregated by time period (daily, weekly, monthly)
func (h *Handler) HandleQueryByTime(w http.ResponseWriter, r *http.Request) {
	dateStart, dateEnd, err := parseDateRange(r)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_DATES", err.Error())
		return
	}

	granularity := r.URL.Query().Get("granularity")
	if granularity == "" {
		granularity = "daily"
	}

	// Validate granularity
	var truncFunc string
	switch granularity {
	case "daily":
		truncFunc = "day"
	case "weekly":
		truncFunc = "week"
	case "monthly":
		truncFunc = "month"
	default:
		api.WriteError(w, http.StatusBadRequest, "INVALID_GRANULARITY", "granularity must be daily, weekly, or monthly")
		return
	}

	providerID := r.URL.Query().Get("provider_id")

	baseQuery := fmt.Sprintf(`
		SELECT DATE_TRUNC('%s', tu.created_at)::date::text as label,
		       SUM(tu.input_tokens)::int as input_tokens,
		       SUM(tu.output_tokens)::int as output_tokens,
		       COALESCE(SUM(tu.cost_usd), 0) as total_cost_usd,
		       COUNT(*)::int as request_count
		FROM token_usage tu
		WHERE tu.created_at >= $1 AND tu.created_at < $2
	`, truncFunc)

	args := []interface{}{dateStart, dateEnd}

	if providerID != "" {
		providerUUID, err := uuid.Parse(providerID)
		if err == nil {
			baseQuery += fmt.Sprintf(" AND tu.provider_id = $%d", len(args)+1)
			args = append(args, providerUUID)
		}
	}

	baseQuery += fmt.Sprintf(" GROUP BY DATE_TRUNC('%s', tu.created_at) ORDER BY label ASC", truncFunc)

	rows, err := h.store.pool.Query(r.Context(), baseQuery, args...)
	if err != nil {
		slog.Error("query by time failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "query failed")
		return
	}
	defer rows.Close()

	var data []UsageData
	for rows.Next() {
		var d UsageData
		if err := rows.Scan(&d.Label, &d.InputTokens, &d.OutputTokens, &d.TotalCostUSD, &d.RequestCount); err != nil {
			slog.Error("scan row failed", "error", err)
			continue
		}
		data = append(data, d)
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"data": data})
}

// HandleExportCSV exports usage data as CSV
func (h *Handler) HandleExportCSV(w http.ResponseWriter, r *http.Request) {
	dateStart, dateEnd, err := parseDateRange(r)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_DATES", err.Error())
		return
	}

	rows, err := h.store.pool.Query(r.Context(), `
		SELECT
			COALESCE(u.display_name, u.email) as user,
			COALESCE(tu.workspace_name, 'Personal') as workspace,
			COALESCE(tu.cost_center, '') as cost_center,
			tu.model_id,
			tu.input_tokens,
			tu.output_tokens,
			COALESCE(tu.cost_usd, 0) as cost_usd,
			tu.created_at
		FROM token_usage tu
		JOIN users u ON tu.user_id = u.id
		WHERE tu.created_at >= $1 AND tu.created_at < $2
		ORDER BY tu.created_at DESC
	`, dateStart, dateEnd)
	if err != nil {
		slog.Error("export query failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "export failed")
		return
	}
	defer rows.Close()

	w.Header().Set("Content-Type", "text/csv")
	w.Header().Set("Content-Disposition", "attachment; filename=usage-export.csv")
	w.WriteHeader(http.StatusOK)

	csvWriter := csv.NewWriter(w)
	defer csvWriter.Flush()

	// Write header
	csvWriter.Write([]string{"User", "Workspace", "Cost Center", "Model", "Input Tokens", "Output Tokens", "Cost USD", "Timestamp"})

	for rows.Next() {
		var user, workspace, costCenter, modelID string
		var inputTokens, outputTokens int
		var costUSD float64
		var createdAt time.Time

		if err := rows.Scan(&user, &workspace, &costCenter, &modelID, &inputTokens, &outputTokens, &costUSD, &createdAt); err != nil {
			slog.Error("scan row failed", "error", err)
			continue
		}

		csvWriter.Write([]string{
			user,
			workspace,
			costCenter,
			modelID,
			fmt.Sprintf("%d", inputTokens),
			fmt.Sprintf("%d", outputTokens),
			fmt.Sprintf("%.8f", costUSD),
			createdAt.Format(time.RFC3339),
		})
	}
}

// parseDateRange parses date_start and date_end from query params
func parseDateRange(r *http.Request) (start, end time.Time, err error) {
	startStr := r.URL.Query().Get("date_start")
	endStr := r.URL.Query().Get("date_end")

	if startStr == "" || endStr == "" {
		return time.Time{}, time.Time{}, fmt.Errorf("date_start and date_end are required")
	}

	start, err = time.Parse("2006-01-02", startStr)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("invalid date_start format (expected YYYY-MM-DD)")
	}

	end, err = time.Parse("2006-01-02", endStr)
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("invalid date_end format (expected YYYY-MM-DD)")
	}

	// End date is exclusive, so add 1 day
	end = end.Add(24 * time.Hour)

	return start, end, nil
}

// HandleListBudgets returns all users with budget info
func (h *Handler) HandleListBudgets(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	users, err := h.store.ListAllUserBudgets(ctx)
	if err != nil {
		slog.Error("list budgets failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list budgets")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"users": users})
}

// HandleCreateOverride creates a temporary budget override
func (h *Handler) HandleCreateOverride(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.UserFromContext(ctx)
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "missing user context")
		return
	}

	userID, err := uuid.Parse(chi.URLParam(r, "userId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid user ID")
		return
	}

	var req struct {
		OverrideUSD float64 `json:"override_usd"`
		ExpiresAt   string  `json:"expires_at"`
		Reason      string  `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// Validate amount
	if req.OverrideUSD <= 0 {
		api.WriteError(w, http.StatusBadRequest, "INVALID_AMOUNT", "override_usd must be greater than 0")
		return
	}

	// Parse and validate expiry
	expiresAt, err := time.Parse(time.RFC3339, req.ExpiresAt)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_DATE", "expires_at must be RFC3339 format")
		return
	}
	if expiresAt.Before(time.Now()) {
		api.WriteError(w, http.StatusBadRequest, "EXPIRED_DATE", "expires_at must be in the future")
		return
	}

	if err := h.store.CreateOverride(ctx, userID, req.OverrideUSD, expiresAt, &user.ID, req.Reason); err != nil {
		slog.Error("create override failed", "error", err, "user_id", userID)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to create override")
		return
	}

	audit.LogEventWithDetail(ctx, user.ID.String(), "user", "admin.budget.override.create", "user", userID.String(), map[string]any{
		"override_usd": req.OverrideUSD,
		"expires_at":   expiresAt.Format(time.RFC3339),
		"reason":       req.Reason,
	})

	api.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// HandleListOverrides lists all overrides for a user
func (h *Handler) HandleListOverrides(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	userID, err := uuid.Parse(chi.URLParam(r, "userId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid user ID")
		return
	}

	overrides, err := h.store.ListOverrides(ctx, userID)
	if err != nil {
		slog.Error("list overrides failed", "error", err, "user_id", userID)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list overrides")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"overrides": overrides})
}

// HandleSetBudget sets a user's monthly budget
func (h *Handler) HandleSetBudget(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	userID, err := uuid.Parse(chi.URLParam(r, "userId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid user ID")
		return
	}

	var req struct {
		MonthlyBudgetUSD *float64 `json:"monthly_budget_usd"`
		BudgetResetDay   int      `json:"budget_reset_day"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// Validate reset day (1-28)
	if req.BudgetResetDay < 1 || req.BudgetResetDay > 28 {
		api.WriteError(w, http.StatusBadRequest, "INVALID_RESET_DAY", "budget_reset_day must be between 1 and 28")
		return
	}

	if err := h.store.SetUserBudget(ctx, userID, req.MonthlyBudgetUSD, req.BudgetResetDay); err != nil {
		slog.Error("set budget failed", "error", err, "user_id", userID)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to set budget")
		return
	}

	actor := auth.UserFromContext(r.Context())
	if actor != nil {
		audit.LogEventWithDetail(r.Context(), actor.ID.String(), "user", "admin.budget.set", "user", userID.String(), map[string]any{
			"monthly_budget_usd": req.MonthlyBudgetUSD,
			"budget_reset_day":   req.BudgetResetDay,
		})
	}

	api.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// HandleListScopedBudgets lists budgets by scope type (Phase 8)
func (h *Handler) HandleListScopedBudgets(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	scopeType := r.URL.Query().Get("scope_type")

	if scopeType != "" && !isValidScopeType(scopeType) {
		api.WriteError(w, http.StatusBadRequest, "INVALID_SCOPE_TYPE", "scope_type must be one of: user, workspace, service_account, integration_key, provider, deployment")
		return
	}

	// Query budgets from budgets table
	var query string
	var args []interface{}

	if scopeType != "" {
		query = `SELECT id, scope_type, scope_id, period_type, limit_usd, reset_day, over_budget_behavior, enabled, created_at, updated_at FROM budgets WHERE scope_type = $1 ORDER BY created_at DESC`
		args = []interface{}{scopeType}
	} else {
		query = `SELECT id, scope_type, scope_id, period_type, limit_usd, reset_day, over_budget_behavior, enabled, created_at, updated_at FROM budgets ORDER BY created_at DESC`
	}

	rows, err := h.store.pool.Query(ctx, query, args...)
	if err != nil {
		slog.Error("list scoped budgets failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to list budgets")
		return
	}
	defer rows.Close()

	var budgets []BudgetConfig
	for rows.Next() {
		var b BudgetConfig
		if err := rows.Scan(&b.ID, &b.ScopeType, &b.ScopeID, &b.PeriodType, &b.LimitUSD, &b.ResetDay, &b.OverBudgetBehavior, &b.Enabled, &b.CreatedAt, &b.UpdatedAt); err != nil {
			slog.Error("scan budget failed", "error", err)
			continue
		}
		budgets = append(budgets, b)
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"budgets": budgets})
}

// HandleUpsertScopedBudget creates or updates a scoped budget (Phase 8)
// Task 12: workspace_id is automatically derived for workspace-scoped budgets (scope_type="workspace").
// For other scope types, workspace_id can be explicitly provided (e.g., for integration_key budgets).
func (h *Handler) HandleUpsertScopedBudget(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.UserFromContext(ctx)
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "missing user context")
		return
	}

	var req struct {
		ScopeType          string  `json:"scope_type"`
		ScopeID            string  `json:"scope_id"`
		PeriodType         string  `json:"period_type"`
		LimitUSD           float64 `json:"limit_usd"`
		ResetDay           int     `json:"reset_day"`
		OverBudgetBehavior string  `json:"over_budget_behavior"`
		WorkspaceID        *string `json:"workspace_id,omitempty"` // For SpiceDB seeding
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_BODY", "invalid request body")
		return
	}

	// Validate scope_type
	if !isValidScopeType(req.ScopeType) {
		api.WriteError(w, http.StatusBadRequest, "INVALID_SCOPE_TYPE", "scope_type must be one of: user, workspace, service_account, integration_key, provider, deployment")
		return
	}

	// Validate scope_id (must be valid UUID)
	scopeID, err := uuid.Parse(req.ScopeID)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_SCOPE_ID", "scope_id must be a valid UUID")
		return
	}

	// Validate period_type
	if req.PeriodType != "daily" && req.PeriodType != "weekly" && req.PeriodType != "monthly" {
		api.WriteError(w, http.StatusBadRequest, "INVALID_PERIOD_TYPE", "period_type must be one of: daily, weekly, monthly")
		return
	}

	// Validate limit_usd
	if req.LimitUSD <= 0 {
		api.WriteError(w, http.StatusBadRequest, "INVALID_LIMIT", "limit_usd must be greater than 0")
		return
	}

	// Validate reset_day based on period_type
	if req.PeriodType == "monthly" && (req.ResetDay < 1 || req.ResetDay > 28) {
		api.WriteError(w, http.StatusBadRequest, "INVALID_RESET_DAY", "reset_day for monthly period must be between 1 and 28")
		return
	}
	if req.PeriodType == "weekly" && (req.ResetDay < 1 || req.ResetDay > 7) {
		api.WriteError(w, http.StatusBadRequest, "INVALID_RESET_DAY", "reset_day for weekly period must be between 1 (Monday) and 7 (Sunday)")
		return
	}

	// Validate over_budget_behavior
	if req.OverBudgetBehavior == "" {
		req.OverBudgetBehavior = "fail" // default when omitted
	} else if req.OverBudgetBehavior != "fail" && req.OverBudgetBehavior != "fallback" {
		api.WriteError(w, http.StatusBadRequest, "INVALID_OVER_BUDGET_BEHAVIOR", "over_budget_behavior must be 'fail' or 'fallback'")
		return
	}

	// Validate scope_id FK: ensure scope entity exists
	var exists bool
	switch req.ScopeType {
	case "workspace":
		err = h.store.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workspaces WHERE id = $1)`, scopeID).Scan(&exists)
	case "user":
		err = h.store.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id = $1)`, scopeID).Scan(&exists)
	case "provider":
		err = h.store.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM model_providers WHERE id = $1)`, scopeID).Scan(&exists)
	case "deployment":
		err = h.store.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM provider_models WHERE id = $1)`, scopeID).Scan(&exists)
	case "service_account", "integration_key":
		// No DB table for SAs (Keycloak-only) or integration keys (not implemented yet)
		// Accept any UUID — authorization enforced by SpiceDB, not DB FK
		exists = true
	default:
		exists = true
	}

	if err != nil {
		slog.Error("scope entity existence check failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to validate scope entity")
		return
	}

	if !exists {
		api.WriteError(w, http.StatusNotFound, "SCOPE_NOT_FOUND", fmt.Sprintf("%s with id %s not found", req.ScopeType, scopeID))
		return
	}

	// Task 21: Seed SpiceDB tuples BEFORE DB upsert for transactional semantics
	// If SpiceDB fails, DB row is never created, keeping state consistent
	if h.checker != nil {
		var workspaceID *uuid.UUID

		// Task 12: Auto-derive workspace_id for workspace-scoped budgets
		if req.ScopeType == "workspace" {
			workspaceID = &scopeID
		} else if req.WorkspaceID != nil {
			// Explicit workspace_id provided (for integration_key budgets, etc.)
			wsID, parseErr := uuid.Parse(*req.WorkspaceID)
			if parseErr != nil {
				api.WriteError(w, http.StatusBadRequest, "INVALID_WORKSPACE_ID", "workspace_id must be a valid UUID")
				return
			}
			// Validate workspace exists
			var wsExists bool
			err = h.store.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM workspaces WHERE id = $1)`, wsID).Scan(&wsExists)
			if err != nil {
				slog.Error("workspace existence check failed", "error", err)
				api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to validate workspace")
				return
			}
			if !wsExists {
				api.WriteError(w, http.StatusNotFound, "WORKSPACE_NOT_FOUND", "workspace not found")
				return
			}
			workspaceID = &wsID
		}

		if err := h.seedBudgetTuples(ctx, req.ScopeType, scopeID, workspaceID); err != nil {
			slog.Error("failed to seed budget tuples", "error", err, "scope_type", req.ScopeType, "scope_id", scopeID)
			api.WriteError(w, http.StatusInternalServerError, "REBAC_SYNC_FAILED", "failed to create authorization tuples")
			return
		}
	}

	// Upsert budget — use xmax to detect create vs update
	var budgetID uuid.UUID
	var wasUpdate bool
	err = h.store.pool.QueryRow(ctx, `
		INSERT INTO budgets (scope_type, scope_id, period_type, limit_usd, reset_day, over_budget_behavior)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (scope_type, scope_id)
		DO UPDATE SET
			period_type = EXCLUDED.period_type,
			limit_usd = EXCLUDED.limit_usd,
			reset_day = EXCLUDED.reset_day,
			over_budget_behavior = EXCLUDED.over_budget_behavior,
			updated_at = NOW()
		RETURNING id, (xmax != 0) AS was_update
	`, req.ScopeType, scopeID, req.PeriodType, req.LimitUSD, req.ResetDay, req.OverBudgetBehavior).Scan(&budgetID, &wasUpdate)

	if err != nil {
		slog.Error("upsert scoped budget failed", "error", err)
		// Task 21: Compensate — delete SpiceDB tuples we just wrote to avoid orphaned state
		if h.checker != nil {
			budgetResourceID := budgetResourceIDForScope(req.ScopeType, scopeID)
			if cleanupErr := h.deleteBudgetTuples(ctx, budgetResourceID); cleanupErr != nil {
				slog.Warn("failed to clean up budget tuples after DB failure", "error", cleanupErr)
			}
		}
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to upsert budget")
		return
	}

	// Audit log (distinguish create vs update)
	eventType := "admin.budget.scoped.create"
	if wasUpdate {
		eventType = "admin.budget.scoped.update"
	}
	audit.LogEventWithDetail(ctx, user.ID.String(), "user", eventType, "budget", budgetID.String(), map[string]any{
		"scope_type":           req.ScopeType,
		"scope_id":             req.ScopeID,
		"period_type":          req.PeriodType,
		"limit_usd":            req.LimitUSD,
		"reset_day":            req.ResetDay,
		"over_budget_behavior": req.OverBudgetBehavior,
	})

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{"budget_id": budgetID.String()})
}

// seedBudgetTuples inlines the SeedBudgetTuples logic to avoid circular dependency.
func (h *Handler) seedBudgetTuples(ctx context.Context, scopeType string, scopeID uuid.UUID, workspaceID *uuid.UUID, ownerUserID ...uuid.UUID) error {
	var updates []rebac.RelationshipUpdate

	budgetResourceID := budgetResourceIDForScope(scopeType, scopeID)

	// workspace relation
	if workspaceID != nil {
		updates = append(updates, rebac.RelationshipUpdate{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "budget",
			ResourceID:   budgetResourceID,
			Relation:     "workspace",
			SubjectType:  "workspace",
			SubjectID:    workspaceID.String(),
		})
	}

	// consumer relation (grant strategy by scope_type)
	// Phase 8: Workspace budgets derive consume from workspace relation, not wildcard grants
	// This prevents cross-tenant authorization
	switch scopeType {
	case "workspace":
		// Workspace budget: consume permission derived from `workspace->gateway_invoker` via schema
		// No consumer grant needed — workspace relation alone provides authorization
		// (budget#consume = manage + consumer, budget.workspace relates to workspace, no explicit consumer needed)
		// Actually, consume = manage + consumer, so we need consumer relation OR manage.
		// Let me reconsider: the issue is `user:*` grants global access.
		// Better: don't grant consumer at all for workspace budgets — rely on admin relation instead.
		// Or: grant consumer to workspace members via the workspace relation indirection.
		//
		// Looking at the schema again: workspace budgets should grant admin relation to workspace,
		// which makes workspace->manage resolve the budget#manage permission, which is part of budget#consume.
		updates = append(updates, rebac.RelationshipUpdate{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "budget",
			ResourceID:   budgetResourceID,
			Relation:     "admin",
			SubjectType:  "workspace",
			SubjectID:    workspaceID.String(),
		})

	case "user":
		updates = append(updates, rebac.RelationshipUpdate{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "budget",
			ResourceID:   budgetResourceID,
			Relation:     "consumer",
			SubjectType:  "user",
			SubjectID:    scopeID.String(),
		})
	case "service_account":
		updates = append(updates, rebac.RelationshipUpdate{
			Operation:    rebac.RelationshipCreate,
			ResourceType: "budget",
			ResourceID:   budgetResourceID,
			Relation:     "consumer",
			SubjectType:  "service_account",
			SubjectID:    scopeID.String(),
		})
	case "integration_key":
		// Integration key budget: grant admin to workspace + consumer to key owner
		if workspaceID != nil {
			updates = append(updates, rebac.RelationshipUpdate{
				Operation:    rebac.RelationshipCreate,
				ResourceType: "budget",
				ResourceID:   budgetResourceID,
				Relation:     "admin",
				SubjectType:  "workspace",
				SubjectID:    workspaceID.String(),
			})
		}
		// Task 5: Grant consumer to key owner for BudgetAuthzStage authorization
		if len(ownerUserID) > 0 {
			updates = append(updates, rebac.RelationshipUpdate{
				Operation:    rebac.RelationshipCreate,
				ResourceType: "budget",
				ResourceID:   budgetResourceID,
				Relation:     "consumer",
				SubjectType:  "user",
				SubjectID:    ownerUserID[0].String(),
			})
		}
	}

	if len(updates) == 0 {
		return nil
	}

	return h.checker.WriteRelationships(ctx, updates)
}

func budgetResourceIDForScope(scopeType string, scopeID uuid.UUID) string {
	switch scopeType {
	case "workspace":
		return "budget-" + scopeID.String()
	case "user":
		return "budget-user-" + scopeID.String()
	case "service_account":
		return "budget-sa-" + scopeID.String()
	case "integration_key":
		return "budget-key-" + scopeID.String()
	case "provider":
		return "budget-provider-" + scopeID.String()
	case "deployment":
		return "budget-deployment-" + scopeID.String()
	default:
		return "budget-" + scopeID.String()
	}
}

// deleteBudgetTuples deletes all SpiceDB relationships for a budget resource.
// Task 21: Used for cleanup during compensation and delete operations.
func (h *Handler) deleteBudgetTuples(ctx context.Context, budgetResourceID string) error {
	rels, err := h.checker.ReadRelationships(ctx, rebac.ReadRelationshipsRequest{
		ResourceType: "budget",
		ResourceID:   budgetResourceID,
		Relation:     "", // empty = all relations
	})
	if err != nil {
		return fmt.Errorf("read budget tuples: %w", err)
	}

	if len(rels) == 0 {
		return nil // No tuples to delete
	}

	var deletes []rebac.RelationshipUpdate
	for _, rel := range rels {
		deletes = append(deletes, rebac.RelationshipUpdate{
			Operation:    rebac.RelationshipDelete,
			ResourceType: rel.ResourceType,
			ResourceID:   rel.ResourceID,
			Relation:     rel.Relation,
			SubjectType:  rel.SubjectType,
			SubjectID:    rel.SubjectID,
		})
	}

	return h.checker.WriteRelationships(ctx, deletes)
}

func isValidScopeType(st string) bool {
	switch st {
	case "user", "workspace", "service_account", "integration_key", "provider", "deployment":
		return true
	}
	return false
}

// HandleDeleteScopedBudget deletes a scoped budget (Phase 8)
func (h *Handler) HandleDeleteScopedBudget(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.UserFromContext(ctx)
	if user == nil {
		api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "missing user context")
		return
	}

	budgetID, err := uuid.Parse(chi.URLParam(r, "budgetId"))
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_ID", "invalid budget ID")
		return
	}

	// Get budget info for audit and SpiceDB cleanup
	var scopeType string
	var scopeID uuid.UUID
	err = h.store.pool.QueryRow(ctx, `
		SELECT scope_type, scope_id FROM budgets WHERE id = $1
	`, budgetID).Scan(&scopeType, &scopeID)
	if err != nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "budget not found")
		return
	}

	// Task 21: Delete SpiceDB tuples BEFORE DB row for transactional semantics
	if h.checker != nil {
		budgetResourceID := budgetResourceIDForScope(scopeType, scopeID)
		if err := h.deleteBudgetTuples(ctx, budgetResourceID); err != nil {
			slog.Error("failed to delete budget tuples", "error", err, "budget_id", budgetID)
			api.WriteError(w, http.StatusInternalServerError, "REBAC_DELETE_FAILED", "failed to delete authorization tuples")
			return
		}
	}

	// Delete budget row (only after SpiceDB cleanup succeeds)
	_, err = h.store.pool.Exec(ctx, `DELETE FROM budgets WHERE id = $1`, budgetID)
	if err != nil {
		slog.Error("delete scoped budget failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to delete budget")
		return
	}

	// Audit log
	audit.LogEventWithDetail(ctx, user.ID.String(), "user", "admin.budget.scoped.delete", "budget", budgetID.String(), map[string]any{
		"scope_type": scopeType,
		"scope_id":   scopeID.String(),
	})

	api.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// HandleGetScopeSpend returns current spend for a scope (Phase 8)
func (h *Handler) HandleGetScopeSpend(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	scopeType := chi.URLParam(r, "scopeType")
	scopeIDStr := chi.URLParam(r, "scopeId")

	if !isValidScopeType(scopeType) {
		api.WriteError(w, http.StatusBadRequest, "INVALID_SCOPE_TYPE", "invalid scope type")
		return
	}

	scopeID, err := uuid.Parse(scopeIDStr)
	if err != nil {
		api.WriteError(w, http.StatusBadRequest, "INVALID_SCOPE_ID", "invalid scope ID")
		return
	}

	// Get budget to determine period
	budget, err := h.store.GetBudget(ctx, scopeType, scopeID)
	if err != nil {
		slog.Error("get budget failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to get budget")
		return
	}

	if budget == nil {
		api.WriteError(w, http.StatusNotFound, "NOT_FOUND", "no budget configured for this scope")
		return
	}

	// Calculate period
	periodStart, _ := CalculateBudgetPeriodTyped(time.Now(), budget.PeriodType, budget.ResetDay)

	// Get spend
	spend, err := h.store.GetScopeSpend(ctx, scopeType, scopeID, periodStart)
	if err != nil {
		slog.Error("get scope spend failed", "error", err)
		api.WriteError(w, http.StatusInternalServerError, "INTERNAL", "failed to get spend")
		return
	}

	api.WriteJSON(w, http.StatusOK, map[string]interface{}{
		"scope_type":    scopeType,
		"scope_id":      scopeID.String(),
		"period_type":   budget.PeriodType,
		"limit_usd":     budget.LimitUSD,
		"current_spend": spend,
		"exceeded":      spend >= budget.LimitUSD,
	})
}

// RegisterRoutes mounts usage analytics routes
func (h *Handler) RegisterRoutes(r chi.Router) {
	r.With(admin.AdminOnly).Get("/admin/usage/by-user", h.HandleQueryByUser)
	r.With(admin.AdminOnly).Get("/admin/usage/by-workspace", h.HandleQueryByWorkspace)
	r.With(admin.AdminOnly).Get("/admin/usage/by-cost-center", h.HandleQueryByCostCenter)
	r.With(admin.AdminOnly).Get("/admin/usage/by-model", h.HandleQueryByModel)
	r.With(admin.AdminOnly).Get("/admin/usage/by-time", h.HandleQueryByTime)
	r.With(admin.AdminOnly).Get("/admin/usage/export", h.HandleExportCSV)
	r.With(admin.AdminOnly).Get("/admin/budgets", h.HandleListBudgets)
	r.With(admin.AdminOnly).Put("/admin/budgets/{userId}", h.HandleSetBudget)
	r.With(admin.AdminOnly).Post("/admin/budgets/{userId}/override", h.HandleCreateOverride)
	r.With(admin.AdminOnly).Get("/admin/budgets/{userId}/overrides", h.HandleListOverrides)

	// Phase 8: Multi-scope budget endpoints
	r.With(admin.AdminOnly).Get("/admin/budgets/scoped", h.HandleListScopedBudgets)
	r.With(admin.AdminOnly).Put("/admin/budgets/scoped", h.HandleUpsertScopedBudget)
	r.With(admin.AdminOnly).Delete("/admin/budgets/scoped/{budgetId}", h.HandleDeleteScopedBudget)
	r.With(admin.AdminOnly).Get("/admin/budgets/scoped/{scopeType}/{scopeId}/spend", h.HandleGetScopeSpend)

	// Phase 9: Gateway key management (ReBAC-authorized)
	if h.gatewayKeyStore != nil {
		r.With(admin.AdminOnly).Post("/admin/gateway-keys", h.HandleCreateGatewayKey)
		r.With(admin.AdminOnly).Get("/admin/gateway-keys", h.HandleListGatewayKeys)
		r.With(admin.AdminOnly).Delete("/admin/gateway-keys/{keyId}", h.HandleRevokeGatewayKey)
	}

	// Phase 9: Guardrail management (ReBAC-authorized)
	if h.guardrailStore != nil {
		r.With(admin.AdminOnly).Post("/admin/guardrails", h.HandleCreateGuardrail)
		r.With(admin.AdminOnly).Get("/admin/guardrails", h.HandleListGuardrails)
		r.With(admin.AdminOnly).Put("/admin/guardrails/{guardrailId}", h.HandleUpdateGuardrail)
		r.With(admin.AdminOnly).Delete("/admin/guardrails/{guardrailId}", h.HandleDeleteGuardrail)
	}
}
