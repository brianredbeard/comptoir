package usage

import (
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
	"github.com/redhat/chatplatform/pkg/api"
)

// Handler handles usage analytics API endpoints
type Handler struct {
	store *Store
}

// NewHandler creates a new usage handler
func NewHandler(store *Store) *Handler {
	return &Handler{store: store}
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
		SELECT DATE_TRUNC('%s', tu.created_at)::date as label,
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
}
