# Cost Center And Chargeback Remediation Implementation Plan

**Status:** COMPLETE
**Type:** Feature
**Worktree:** Yes
**Approved:** Yes

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make usage accounting produce durable, auditable cost-center and workspace chargeback data without silently underreporting model costs.

**Architecture:** Keep `token_usage` as the system of record, but stop treating workspace and cost-center attribution as live joins. Snapshot immutable chargeback metadata at write time, validate model pricing before provider calls, and move attribution logic into `internal/usage` so chat handlers cannot bypass it. Extend audit logging around budget and cost-center mutations so accounting changes are traceable.

**Tech Stack:** Go, Chi, pgx/pgxmock, PostgreSQL migrations, existing audit middleware/logger, Go unit tests

---

## Scope

### In Scope

1. Snapshot immutable workspace attribution into `token_usage`
2. Derive `cost_center` on the server using a single precedence rule
3. Prevent silently unpriced model usage from being recorded as `$0`
4. Switch admin analytics and CSV export to snapshot-based workspace reporting
5. Audit-log budget and cost-center mutations with structured detail
6. Document the pricing and attribution rules for operators

### Out Of Scope

1. Workspace-level budgets
2. Cost-center-level budgets
3. Team budget allocation
4. Retroactively restoring deleted-workspace identity for rows that have already lost it before this migration

Those policy controls should be planned separately after this remediation lands. This plan fixes accounting integrity first.

## Attribution Rules

Use one server-side precedence rule everywhere usage is recorded:

1. If the conversation belongs to a workspace with a non-empty `workspaces.cost_center`, use that.
2. Otherwise, if the user has a non-empty `users.default_cost_center`, use that.
3. Otherwise, persist `NULL` in `token_usage.cost_center`.

Workspace identity rules:

1. Persist the live FK `workspace_id` for active joins.
2. Persist `workspace_id_snapshot` as a plain UUID copy for historical filtering after workspace deletion.
3. Persist `workspace_name` as a text snapshot for historical labeling after rename or deletion.
4. For personal chats, persist `workspace_name = 'Personal'` and `workspace_id_snapshot = NULL`.

## File Map

### Database

- Create: `internal/platform/db/migrations/000031_snapshot_usage_chargeback.up.sql`
- Create: `internal/platform/db/migrations/000031_snapshot_usage_chargeback.down.sql`

### Usage Accounting

- Modify: `internal/usage/store.go`
- Modify: `internal/usage/store_test.go`
- Modify: `internal/usage/handler.go`
- Modify: `internal/usage/handler_test.go`

### Chat Runtime

- Modify: `internal/chat/message_handler.go`
- Modify: `internal/chat/message_handler_test.go`

### Audit And Admin Mutation Paths

- Modify: `internal/audit/middleware.go`
- Modify: `internal/audit/middleware_test.go`
- Modify: `internal/admin/profile_handler.go`
- Modify: `internal/admin/profile_handler_test.go`
- Modify: `internal/collab/handler.go`

### Operator Documentation

- Modify: `docs/guides/provider-setup.md`
- Modify: `docs/guides/ramalama-provider-setup.md`

## Runtime Notes For Implementers

1. The chat write path currently passes `costCenter := ""` from [internal/chat/message_handler.go](/Users/bharrington/Projects/redhat/chatui/chatplatform/internal/chat/message_handler.go#L1254). That must disappear; attribution belongs in `internal/usage`.
2. The current admin workspace report groups by `LEFT JOIN workspaces ws` in [internal/usage/handler.go](/Users/bharrington/Projects/redhat/chatui/chatplatform/internal/usage/handler.go#L95). That is the exact behavior that collapses deleted workspaces into `Personal`.
3. `LookupCostRates()` currently falls back to zero cost on lookup failure in [internal/usage/store.go](/Users/bharrington/Projects/redhat/chatui/chatplatform/internal/usage/store.go#L36). This is the silent underreporting path that must stop.
4. `audit.LogEvent()` currently cannot attach change detail. Add a structured-detail helper instead of overloading generic action names.

## Verification Targets

After the full plan lands, all of these must be true:

1. Usage rows recorded for workspace chats retain historical workspace label even after the workspace is renamed or deleted.
2. Usage rows for workspace chats pick up workspace cost center first, then user default, then `NULL`.
3. Usage rows for personal chats use `Personal` plus the user's default cost center when present.
4. Attempting to send/regenerate with an enabled model that has missing pricing returns an API error before the provider call starts.
5. Workspace analytics and CSV export keep showing historical workspace names after deletion.
6. Budget changes, budget overrides, self cost-center changes, admin cost-center changes, and workspace cost-center changes appear in the audit log.

## Implementation Tasks

### Task 1: Snapshot Immutable Chargeback Metadata In `token_usage`

**Files:**
- Create: `internal/platform/db/migrations/000031_snapshot_usage_chargeback.up.sql`
- Create: `internal/platform/db/migrations/000031_snapshot_usage_chargeback.down.sql`
- Modify: `internal/usage/store.go`
- Modify: `internal/usage/store_test.go`

- [x] **Step 1: Write failing tests for chargeback metadata resolution and the new insert shape**

Add these tests to `internal/usage/store_test.go`:

```go
func TestUsageStore_Record_SnapshotsWorkspaceMetadata(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	userID := uuid.New()
	workspaceID := uuid.New()
	providerID := uuid.New()
	inputRate := 0.00001
	outputRate := 0.00002

	mock.ExpectQuery("SELECT (.+) FROM provider_models").
		WithArgs("TestProvider", "gpt-4o").
		WillReturnRows(pgxmock.NewRows([]string{"cost_per_input_token", "cost_per_output_token", "id"}).
			AddRow(&inputRate, &outputRate, providerID))

	mock.ExpectQuery("SELECT ws.name, COALESCE").
		WithArgs(userID, workspaceID).
		WillReturnRows(pgxmock.NewRows([]string{"name", "cost_center"}).
			AddRow("Engineering", "ENG-2026-AI"))

	mock.ExpectExec("INSERT INTO token_usage").
		WithArgs(
			userID,
			&workspaceID,
			&workspaceID,
			"Engineering",
			providerID,
			"gpt-4o",
			pgxmock.AnyArg(),
			pgxmock.AnyArg(),
			100,
			200,
			0.005,
			"ENG-2026-AI",
		).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	err = store.Record(context.Background(), userID, &workspaceID, "TestProvider", "gpt-4o", uuid.New(), uuid.New(), 100, 200)
	require.NoError(t, err)
}

func TestUsageStore_Record_UsesUserDefaultCostCenterForPersonalChats(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}
	userID := uuid.New()
	providerID := uuid.New()
	inputRate := 0.0
	outputRate := 0.0

	mock.ExpectQuery("SELECT (.+) FROM provider_models (.+) WHERE pm.model_id").
		WithArgs("tinyllama:latest").
		WillReturnRows(pgxmock.NewRows([]string{"cost_per_input_token", "cost_per_output_token", "id"}).
			AddRow(&inputRate, &outputRate, providerID))

	mock.ExpectQuery("SELECT NULLIF\\(BTRIM\\(default_cost_center\\), ''\\)").
		WithArgs(userID).
		WillReturnRows(pgxmock.NewRows([]string{"default_cost_center"}).
			AddRow("USER-OPS"))

	mock.ExpectExec("INSERT INTO token_usage").
		WithArgs(
			userID,
			nil,
			nil,
			"Personal",
			providerID,
			"tinyllama:latest",
			pgxmock.AnyArg(),
			pgxmock.AnyArg(),
			10,
			20,
			0.0,
			"USER-OPS",
		).
		WillReturnResult(pgxmock.NewResult("INSERT", 1))

	err = store.Record(context.Background(), userID, nil, "", "tinyllama:latest", uuid.New(), uuid.New(), 10, 20)
	require.NoError(t, err)
}
```

- [x] **Step 2: Run the focused usage-store tests and confirm they fail**

Run:

```bash
go test ./internal/usage -run 'TestUsageStore_Record' -count=1
```

Expected:

```text
FAIL
--- FAIL: TestUsageStore_Record_SnapshotsWorkspaceMetadata
    store_test.go:...: unexpected argument count for INSERT INTO token_usage
```

- [x] **Step 3: Add the migration and centralize attribution resolution inside `Store.Record`**

Create `internal/platform/db/migrations/000031_snapshot_usage_chargeback.up.sql`:

```sql
ALTER TABLE token_usage
    ADD COLUMN IF NOT EXISTS workspace_id_snapshot UUID,
    ADD COLUMN IF NOT EXISTS workspace_name TEXT;

UPDATE token_usage tu
SET
    workspace_id_snapshot = tu.workspace_id,
    workspace_name = COALESCE(ws.name, 'Personal'),
    cost_center = COALESCE(
        NULLIF(BTRIM(tu.cost_center), ''),
        NULLIF(BTRIM(ws.cost_center), ''),
        NULLIF(BTRIM(u.default_cost_center), '')
    )
FROM users u
LEFT JOIN workspaces ws ON ws.id = tu.workspace_id
WHERE tu.user_id = u.id;

UPDATE token_usage
SET workspace_name = 'Personal'
WHERE workspace_name IS NULL;

ALTER TABLE token_usage
    ALTER COLUMN workspace_name SET NOT NULL;

CREATE INDEX IF NOT EXISTS idx_token_usage_workspace_snapshot
    ON token_usage (workspace_id_snapshot);
```

Create `internal/platform/db/migrations/000031_snapshot_usage_chargeback.down.sql`:

```sql
DROP INDEX IF EXISTS idx_token_usage_workspace_snapshot;

ALTER TABLE token_usage
    DROP COLUMN IF EXISTS workspace_name,
    DROP COLUMN IF EXISTS workspace_id_snapshot;
```

Modify `internal/usage/store.go`:

```go
type ChargebackMetadata struct {
	WorkspaceIDSnapshot *uuid.UUID
	WorkspaceName       string
	CostCenter          *string
}

func (s *Store) resolveChargebackMetadata(ctx context.Context, userID uuid.UUID, workspaceID *uuid.UUID) (ChargebackMetadata, error) {
	if workspaceID == nil {
		var costCenter *string
		err := s.pool.QueryRow(ctx, `
			SELECT NULLIF(BTRIM(default_cost_center), '')
			FROM users
			WHERE id = $1
		`, userID).Scan(&costCenter)
		if err != nil {
			return ChargebackMetadata{}, fmt.Errorf("resolve personal chargeback metadata: %w", err)
		}

		return ChargebackMetadata{
			WorkspaceIDSnapshot: nil,
			WorkspaceName:       "Personal",
			CostCenter:          costCenter,
		}, nil
	}

	var meta ChargebackMetadata
	err := s.pool.QueryRow(ctx, `
		SELECT
			ws.name,
			COALESCE(
				NULLIF(BTRIM(ws.cost_center), ''),
				NULLIF(BTRIM(u.default_cost_center), '')
			)
		FROM users u
		JOIN workspaces ws ON ws.id = $2
		WHERE u.id = $1
	`, userID, *workspaceID).Scan(&meta.WorkspaceName, &meta.CostCenter)
	if err != nil {
		return ChargebackMetadata{}, fmt.Errorf("resolve workspace chargeback metadata: %w", err)
	}

	meta.WorkspaceIDSnapshot = workspaceID
	return meta, nil
}

func (s *Store) Record(ctx context.Context, userID uuid.UUID, workspaceID *uuid.UUID, providerName, modelID string, conversationID, messageID uuid.UUID, inputTokens, outputTokens int) error {
	inputRate, outputRate, providerID, err := s.LookupCostRates(ctx, providerName, modelID)
	if err != nil {
		return err
	}

	meta, err := s.resolveChargebackMetadata(ctx, userID, workspaceID)
	if err != nil {
		return err
	}

	costUSD := CalculateCost(inputTokens, outputTokens, inputRate, outputRate)

	_, err = s.pool.Exec(ctx, `
		INSERT INTO token_usage (
			user_id,
			workspace_id,
			workspace_id_snapshot,
			workspace_name,
			provider_id,
			model_id,
			conversation_id,
			message_id,
			input_tokens,
			output_tokens,
			cost_usd,
			cost_center
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
	`, userID, workspaceID, meta.WorkspaceIDSnapshot, meta.WorkspaceName, providerID, modelID, conversationID, messageID, inputTokens, outputTokens, costUSD, meta.CostCenter)
	if err != nil {
		return fmt.Errorf("record usage: %w", err)
	}
	return nil
}
```

- [x] **Step 4: Run the focused usage-store tests and then the full usage package**

Run:

```bash
go test ./internal/usage -run 'TestUsageStore_Record' -count=1
go test ./internal/usage -count=1
```

Expected:

```text
ok  	github.com/redhat/chatplatform/internal/usage
```

- [x] **Step 5: Commit the schema and attribution change**

Run:

```bash
git add internal/platform/db/migrations/000031_snapshot_usage_chargeback.up.sql \
        internal/platform/db/migrations/000031_snapshot_usage_chargeback.down.sql \
        internal/usage/store.go \
        internal/usage/store_test.go
git commit -m "feat: snapshot chargeback metadata in usage records"
```

### Task 2: Enforce Pricing Before Provider Calls

**Files:**
- Modify: `internal/chat/message_handler.go`
- Modify: `internal/chat/message_handler_test.go`
- Modify: `internal/usage/store.go`
- Modify: `internal/usage/store_test.go`

- [x] **Step 1: Write failing tests for pricing validation and the new handler rejection path**

Add to `internal/usage/store_test.go`:

```go
func TestUsageStore_ValidatePricing_ReturnsErrorWhenRatesMissing(t *testing.T) {
	mock, err := pgxmock.NewPool()
	require.NoError(t, err)
	defer mock.Close()

	store := &Store{pool: mock}

	mock.ExpectQuery("SELECT (.+) FROM provider_models").
		WithArgs("openai", "gpt-4o").
		WillReturnRows(pgxmock.NewRows([]string{"cost_per_input_token", "cost_per_output_token", "id"}).
			AddRow(nil, nil, uuid.New()))

	err = store.ValidatePricing(context.Background(), "openai/gpt-4o")
	require.ErrorIs(t, err, ErrPricingNotConfigured)
}
```

Add to `internal/chat/message_handler_test.go`:

```go
func TestHandleSendMessage_RejectsUnpricedModelBeforeStreaming(t *testing.T) {
	id := uuid.New()
	conv := &models.Conversation{ID: id, ModelID: "openai/gpt-4o"}
	store := &mockConvStore{convs: map[uuid.UUID]*models.Conversation{id: conv}}
	usageStore := &mockUsageStore{validatePricingErr: ErrPricingNotConfigured}

	h := NewMessageHandler(&mockMsgStore{}, store, nil, &mockCheckerChat{allowed: true}, nil, nil).
		WithUsageStore(usageStore)

	req := httptest.NewRequest("POST", "/conversations/"+id.String()+"/messages", bytes.NewReader([]byte(`{"content":"hello"}`)))
	req.Header.Set("Accept", "text/event-stream")
	req = req.WithContext(chatUserCtx())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id.String())
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()

	h.HandleSendMessage(w, req)

	assert.Equal(t, http.StatusFailedDependency, w.Code)
	assert.Contains(t, w.Body.String(), "MODEL_PRICING_UNCONFIGURED")
	assert.False(t, usageStore.recordCalled)
}
```

- [x] **Step 2: Run the focused chat and usage tests to verify failure**

Run:

```bash
go test ./internal/usage -run 'TestUsageStore_ValidatePricing' -count=1
go test ./internal/chat -run 'TestHandleSendMessage_RejectsUnpricedModelBeforeStreaming' -count=1
```

Expected:

```text
FAIL
undefined: ErrPricingNotConfigured
```

- [x] **Step 3: Add pricing validation to the usage store and call it before streaming/regeneration**

Modify `internal/usage/store.go`:

```go
var ErrPricingNotConfigured = errors.New("pricing not configured")

func (s *Store) ValidatePricing(ctx context.Context, fullModelID string) error {
	providerName := ""
	modelID := fullModelID

	parts := strings.SplitN(fullModelID, "/", 2)
	if len(parts) == 2 && parts[0] != "models" {
		providerName = parts[0]
		modelID = parts[1]
	}

	inputRate, outputRate, _, err := s.LookupCostRates(ctx, providerName, modelID)
	if err != nil {
		return ErrPricingNotConfigured
	}
	if inputRate == nil || outputRate == nil {
		return ErrPricingNotConfigured
	}
	return nil
}

func (s *Store) LookupCostRates(ctx context.Context, providerName, modelID string) (inputRate *float64, outputRate *float64, providerID uuid.UUID, err error) {
	// keep existing queries
	// but do not convert lookup failures into zero-dollar fallback in Record
}
```

Modify the `UsageRecorder` interface and call sites in `internal/chat/message_handler.go`:

```go
type UsageRecorder interface {
	Record(ctx context.Context, userID uuid.UUID, workspaceID *uuid.UUID, providerName, modelID string, conversationID, messageID uuid.UUID, inputTokens, outputTokens int) error
	ValidatePricing(ctx context.Context, fullModelID string) error
	GetUserBudget(ctx context.Context, userID uuid.UUID) (budget *float64, resetDay int, currentSpend float64, err error)
	GetActiveOverrideAmount(ctx context.Context, userID uuid.UUID) (overrideUSD *float64, err error)
}
```

Add preflight validation in both send and regenerate paths:

```go
if h.usageStore != nil {
	if err := h.usageStore.ValidatePricing(r.Context(), conv.ModelID); err != nil {
		api.WriteError(w, http.StatusFailedDependency, "MODEL_PRICING_UNCONFIGURED", "model pricing is not configured")
		return
	}
}
```

Update `recordUsage()` to call the shorter `Record(...)` signature:

```go
if err := store.Record(ctx, userID, conv.WorkspaceID, providerName, modelID, conv.ID, messageID, promptTokens, completionTokens); err != nil {
	slog.Error("failed to record usage", "error", err, "provider", providerName, "model", modelID)
}
```

Update the usage-store mock in `internal/chat/message_handler_test.go`:

```go
type mockUsageStore struct {
	baseBudget         *float64
	resetDay           int
	currentSpend       float64
	overrideUSD        *float64
	validatePricingErr error
	recordCalled       bool
}

func (m *mockUsageStore) ValidatePricing(ctx context.Context, fullModelID string) error {
	return m.validatePricingErr
}
```

- [x] **Step 4: Run the focused tests and then the broader package tests**

Run:

```bash
go test ./internal/usage -run 'TestUsageStore_(ValidatePricing|Record)' -count=1
go test ./internal/chat -run 'TestHandleSendMessage_RejectsUnpricedModelBeforeStreaming|TestCheckUserBudget_WithOverride' -count=1
go test ./internal/chat ./internal/usage -count=1
```

Expected:

```text
ok  	github.com/redhat/chatplatform/internal/chat
ok  	github.com/redhat/chatplatform/internal/usage
```

- [x] **Step 5: Commit the pricing guardrail**

Run:

```bash
git add internal/chat/message_handler.go \
        internal/chat/message_handler_test.go \
        internal/usage/store.go \
        internal/usage/store_test.go
git commit -m "feat: reject chat requests for unpriced models"
```

### Task 3: Switch Analytics And CSV Export To Snapshot-Based Workspace Reporting

**Files:**
- Modify: `internal/usage/handler.go`
- Modify: `internal/usage/handler_test.go`

- [x] **Step 1: Write failing tests that prove workspace labels now come from `token_usage` snapshots**

Add to `internal/usage/handler_test.go`:

```go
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

	rows := pgxmock.NewRows([]string{"user", "workspace", "cost_center", "model_id", "input_tokens", "output_tokens", "cost_usd", "created_at"}).
		AddRow("alice", "Deleted Project Alpha", "ENG-2026-AI", "gpt-4o", 100, 200, 0.015, "2026-04-19T12:00:00Z")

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
```

- [x] **Step 2: Run the focused handler tests and verify they fail**

Run:

```bash
go test ./internal/usage -run 'TestHandle(QueryByWorkspace_UsesWorkspaceSnapshots|ExportCSV_UsesWorkspaceSnapshotColumn)' -count=1
```

Expected:

```text
FAIL
query did not match expected regexp
```

- [x] **Step 3: Replace live workspace joins with snapshot columns in analytics queries**

Modify `internal/usage/handler.go`:

```go
query := `
	SELECT COALESCE(tu.workspace_name, 'Personal') as label,
	       SUM(tu.input_tokens)::int as input_tokens,
	       SUM(tu.output_tokens)::int as output_tokens,
	       COALESCE(SUM(tu.cost_usd), 0) as total_cost_usd,
	       COUNT(*)::int as request_count
	FROM token_usage tu
	WHERE tu.created_at >= $1 AND tu.created_at < $2
`

if workspaceID != "" {
	workspaceUUID, err := uuid.Parse(workspaceID)
	if err == nil {
		query += fmt.Sprintf(" AND tu.workspace_id_snapshot = $%d", len(args)+1)
		args = append(args, workspaceUUID)
	}
}

query += " GROUP BY tu.workspace_id_snapshot, tu.workspace_name ORDER BY total_cost_usd DESC"
```

Update CSV export:

```go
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
```

- [x] **Step 4: Run all usage handler tests**

Run:

```bash
go test ./internal/usage -run 'TestHandle' -count=1
go test ./internal/usage -count=1
```

Expected:

```text
ok  	github.com/redhat/chatplatform/internal/usage
```

- [x] **Step 5: Commit the analytics query changes**

Run:

```bash
git add internal/usage/handler.go internal/usage/handler_test.go
git commit -m "fix: use workspace snapshots in usage reporting"
```

### Task 4: Audit Budget And Cost-Center Mutations With Structured Detail

**Files:**
- Modify: `internal/audit/middleware.go`
- Modify: `internal/audit/middleware_test.go`
- Modify: `internal/admin/profile_handler.go`
- Modify: `internal/admin/profile_handler_test.go`
- Modify: `internal/usage/handler.go`
- Modify: `internal/collab/handler.go`

- [x] **Step 1: Write failing tests for structured audit detail**

Add to `internal/audit/middleware_test.go`:

```go
func TestLogEventWithDetail(t *testing.T) {
	logger := &Logger{
		eventCh: make(chan *Event, 10),
	}
	ctx := WithLogger(context.Background(), logger)

	LogEventWithDetail(ctx, "user-123", "user", "admin.budget.set", "user", "res-456", map[string]any{
		"monthly_budget_usd": 100.0,
		"budget_reset_day":   15,
	})

	select {
	case event := <-logger.eventCh:
		assert.JSONEq(t, `{"budget_reset_day":15,"monthly_budget_usd":100}`, string(event.Detail))
	default:
		assert.Fail(t, "event should be in channel")
	}
}
```

Extend `internal/admin/profile_handler_test.go` with a request that includes an audit logger in context and asserts the handler still returns `200 OK`. The behavior will stay the same, but the audit package test above proves detail serialization.

- [x] **Step 2: Run the audit middleware tests and confirm failure**

Run:

```bash
go test ./internal/audit -run 'TestLogEventWithDetail' -count=1
```

Expected:

```text
FAIL
undefined: LogEventWithDetail
```

- [x] **Step 3: Implement `LogEventWithDetail` and use it in profile, workspace, budget, and override handlers**

Modify `internal/audit/middleware.go`:

```go
func LogEventWithDetail(ctx context.Context, actorID, actorType, action, resourceType, resourceID string, detail any) {
	logger := LoggerFromContext(ctx)
	if logger == nil {
		return
	}

	var payload json.RawMessage
	if detail != nil {
		encoded, err := json.Marshal(detail)
		if err == nil {
			payload = encoded
		}
	}

	logger.Log(ctx, &Event{
		ActorID:      actorID,
		ActorType:    actorType,
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		Detail:       payload,
	})
}
```

Use it in `internal/admin/profile_handler.go`:

```go
audit.LogEventWithDetail(r.Context(), user.ID.String(), "user", "user.profile.update_cost_center", "user", user.ID.String(), map[string]any{
	"default_cost_center": req.DefaultCostCenter,
})
```

Use it in the admin override path:

```go
actor := auth.UserFromContext(r.Context())
if actor != nil {
	audit.LogEventWithDetail(r.Context(), actor.ID.String(), "user", "admin.user.update_cost_center", "user", userID.String(), map[string]any{
		"default_cost_center": req.DefaultCostCenter,
	})
}
```

Use it in `internal/usage/handler.go`:

```go
actor := auth.UserFromContext(r.Context())
if actor != nil {
	audit.LogEventWithDetail(r.Context(), actor.ID.String(), "user", "admin.budget.set", "user", userID.String(), map[string]any{
		"monthly_budget_usd": req.MonthlyBudgetUSD,
		"budget_reset_day":   req.BudgetResetDay,
	})
}
```

and:

```go
audit.LogEventWithDetail(ctx, user.ID.String(), "user", "admin.budget.override.create", "user", userID.String(), map[string]any{
	"override_usd": req.OverrideUSD,
	"expires_at":   expiresAt.Format(time.RFC3339),
	"reason":       req.Reason,
})
```

Use it in `internal/collab/handler.go` when updating workspaces:

```go
appAudit.LogEventWithDetail(r.Context(), user.ID.String(), "user", "workspace.update", "workspace", id.String(), map[string]any{
	"name":        req.Name,
	"description": req.Description,
	"cost_center": req.CostCenter,
})
```

- [x] **Step 4: Run audit, admin, collab, and usage tests**

Run:

```bash
go test ./internal/audit -count=1
go test ./internal/admin -count=1
go test ./internal/collab -count=1
go test ./internal/usage -count=1
```

Expected:

```text
ok  	github.com/redhat/chatplatform/internal/audit
ok  	github.com/redhat/chatplatform/internal/admin
ok  	github.com/redhat/chatplatform/internal/collab
ok  	github.com/redhat/chatplatform/internal/usage
```

- [x] **Step 5: Commit the audit coverage change**

Run:

```bash
git add internal/audit/middleware.go \
        internal/audit/middleware_test.go \
        internal/admin/profile_handler.go \
        internal/admin/profile_handler_test.go \
        internal/usage/handler.go \
        internal/collab/handler.go
git commit -m "feat: audit chargeback and budget mutations"
```

### Task 5: Update Operator Documentation And Run End-To-End Verification

**Files:**
- Modify: `docs/guides/provider-setup.md`
- Modify: `docs/guides/ramalama-provider-setup.md`

- [x] **Step 1: Add operator-facing documentation for pricing and attribution rules**

Update `docs/guides/provider-setup.md` with a short section like:

```md
## Pricing Requirements For Chargeback

Usage accounting now rejects chat requests for models that do not have explicit pricing configured.

- Set both `cost_per_input_token` and `cost_per_output_token` for every enabled model.
- Use explicit `0` values for intentionally free or internally hosted models.
- Blank pricing fields are treated as unconfigured and will block usage.

## Cost Center Precedence

Usage rows derive `cost_center` in this order:

1. Workspace cost center
2. User default cost center
3. Unassigned (`NULL`)
```

Update `docs/guides/ramalama-provider-setup.md` with:

```md
For local models that should remain billable at zero cost, configure explicit `0` token rates. Do not leave pricing fields blank; blank rates are treated as unconfigured.
```

- [x] **Step 2: Run the full targeted verification suite**

Run:

```bash
go test ./internal/audit ./internal/admin ./internal/chat ./internal/collab ./internal/usage -count=1
```

Expected:

```text
ok  	github.com/redhat/chatplatform/internal/audit
ok  	github.com/redhat/chatplatform/internal/admin
ok  	github.com/redhat/chatplatform/internal/chat
ok  	github.com/redhat/chatplatform/internal/collab
ok  	github.com/redhat/chatplatform/internal/usage
```

- [x] **Step 3: Run the application-level manual verification checklist**

Run the app and verify:

```bash
go run ./cmd/chatplatform
```

Manual checks:

1. Create a workspace with `cost_center = ENG-2026-AI`.
2. Set a user's `default_cost_center = USER-OPS`.
3. Send one message in the workspace and one message in a personal chat.
4. Confirm `/admin/usage/by-workspace` shows the workspace row by snapshot name.
5. Delete the workspace and confirm the prior usage row still appears under the original workspace name.
6. Remove pricing from an enabled model and confirm the next send request returns `MODEL_PRICING_UNCONFIGURED`.
7. Update a budget and a profile cost center, then confirm `/admin/audit` shows `admin.budget.set`, `admin.budget.override.create`, `user.profile.update_cost_center`, or `admin.user.update_cost_center` with JSON detail.

- [x] **Step 4: Commit the docs and verification notes**

Run:

```bash
git add docs/guides/provider-setup.md docs/guides/ramalama-provider-setup.md
git commit -m "docs: document chargeback pricing and attribution rules"
```

## Rollout Order

1. Apply migration in a staging environment.
2. Backfill existing rows.
3. Populate explicit zero pricing for any intentionally free models.
4. Deploy the application change.
5. Run the manual checklist against staging before production rollout.

## Residual Risks

1. Rows that already lost workspace identity before this migration cannot be reconstructed automatically.
2. Strict pricing validation can block existing models if operators have been relying on blank pricing fields. That is intentional, but staging should catch it before production.
3. This plan does not create workspace or cost-center budgets. If those are required, open a follow-on plan after this lands.

## Self-Review

### Spec Coverage

1. Immutable workspace attribution: Task 1 and Task 3
2. Server-side cost-center precedence: Task 1
3. Pricing guardrail: Task 2
4. Snapshot-based reporting: Task 3
5. Audit trail for accounting mutations: Task 4
6. Operator docs and rollout steps: Task 5

No gaps found against the remediation goals in this plan.

### Placeholder Scan

1. No `TODO`, `TBD`, or deferred implementation placeholders appear in tasks.
2. Every task has explicit files, commands, and concrete code snippets.
3. The only deferred work is explicitly marked out of scope: workspace/team/cost-center budgets.

### Type Consistency

1. `Record(...)` consistently drops the `costCenter` argument after Task 1.
2. `ValidatePricing(...)` is introduced in Task 2 and referenced consistently in `UsageRecorder` and tests.
3. `workspace_id_snapshot` and `workspace_name` are used consistently across migration, store, and handler tasks.

Plan complete and saved to `docs/superpowers/plans/2026-04-23-cost-center-chargeback-remediation.md`. Two execution options:

**1. Subagent-Driven (recommended)** - I dispatch a fresh subagent per task, review between tasks, fast iteration

**2. Inline Execution** - Execute tasks in this session using executing-plans, batch execution with checkpoints

**Which approach?**
