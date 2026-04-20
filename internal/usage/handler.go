package usage

import (
	"encoding/csv"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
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
		query += " AND tu.user_id = $3"
		args = append(args, userID)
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

	query := `
		SELECT COALESCE(ws.name, 'Personal') as label,
		       SUM(tu.input_tokens)::int as input_tokens,
		       SUM(tu.output_tokens)::int as output_tokens,
		       COALESCE(SUM(tu.cost_usd), 0) as total_cost_usd,
		       COUNT(*)::int as request_count
		FROM token_usage tu
		LEFT JOIN workspaces ws ON tu.workspace_id = ws.id
		WHERE tu.created_at >= $1 AND tu.created_at < $2
	`
	args := []interface{}{dateStart, dateEnd}

	if workspaceID != "" {
		query += " AND tu.workspace_id = $3"
		args = append(args, workspaceID)
	}

	query += " GROUP BY ws.id, ws.name ORDER BY total_cost_usd DESC"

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
		query += " AND tu.cost_center = $3"
		args = append(args, costCenter)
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
		query += " AND tu.model_id = $3"
		args = append(args, modelID)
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
			COALESCE(ws.name, 'Personal') as workspace,
			COALESCE(tu.cost_center, '') as cost_center,
			tu.model_id,
			tu.input_tokens,
			tu.output_tokens,
			COALESCE(tu.cost_usd, 0) as cost_usd,
			tu.created_at
		FROM token_usage tu
		JOIN users u ON tu.user_id = u.id
		LEFT JOIN workspaces ws ON tu.workspace_id = ws.id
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

// RegisterRoutes mounts usage analytics routes
func (h *Handler) RegisterRoutes(r chi.Router) {
	r.Get("/admin/usage/by-user", h.HandleQueryByUser)
	r.Get("/admin/usage/by-workspace", h.HandleQueryByWorkspace)
	r.Get("/admin/usage/by-cost-center", h.HandleQueryByCostCenter)
	r.Get("/admin/usage/by-model", h.HandleQueryByModel)
	r.Get("/admin/usage/export", h.HandleExportCSV)
}
