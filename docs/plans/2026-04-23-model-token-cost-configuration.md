# Model Token Cost Configuration

**Status:** VERIFIED
**Date:** 2026-04-23
**Type:** Feature + Defect fix
**Verified:** 2026-04-25 — All Slice 1 tasks implemented. Backend: GetModel, UpdateModel with costs, HandleUpdateModel endpoint with route registration, CreateModels with cost columns, string-to-float parsing in HandleCreateProviderFull. Frontend: cost inputs in ConfigureModelsStep, cost display + inline edit in ProviderList, MODEL_PRICING_UNCONFIGURED error translation in useChat. All tests pass (Go + Vitest).

## Problem Statement

The platform has a complete cost-tracking pipeline: DB columns on `provider_models` (`cost_per_input_token`, `cost_per_output_token`), a `ValidatePricing` gate in the message handler that blocks chat if costs are NULL, a `LookupCostRates` function that feeds `CalculateCost` at usage-recording time, and usage dashboards that report `cost_usd` per user/workspace/cost-center/model. But there is **no way to set token costs** -- the entire write path is missing. Models without manually-inserted SQL rows will fail with `MODEL_PRICING_UNCONFIGURED`, and the usage dashboard will show $0.00 for everything.

### Existing Defect: Model update route is broken today

The frontend already calls `adminApi.updateModel()` for both enable/disable toggles and inline edits of display name and max context tokens (`ProviderList.tsx:87-104`, `api/admin.ts:124-128`). **There is no matching backend route or handler registered** -- `handler.go:RegisterRoutes` (line 452) has no `PUT /admin/providers/{id}/models/{modelId}` entry. Every model update from the UI silently fails. This plan fixes that as a defect, not just a new feature.

### Gap Summary

| Layer | Read | Write |
|-------|------|-------|
| DB schema (`provider_models`) | `cost_per_input_token DECIMAL(12,8)`, `cost_per_output_token DECIMAL(12,8)` | Columns exist, no code writes to them |
| Go struct (`ProviderModel`) | Fields present, scanned in `ListModels` | `UpdateModel` SQL omits cost columns |
| Go interface (`ModelStoreInterface`) | N/A | `UpdateModel` signature has no cost params |
| Admin handler | No `HandleUpdateModel` endpoint | **No route registered** -- frontend calls are silently failing |
| Admin store | No `GetModel(providerID, modelID)` | Cannot read-before-write for audit diffs |
| Frontend API types | `ProviderModel` has optional cost fields | `UpdateModelRequest` omits cost fields |
| Wizard (ConfigureModelsStep) | N/A | No cost inputs in model table |
| ProviderList inline edit | Displays display_name + max_context | No cost inputs |
| `ModelConfig` (wizard payload) | N/A | No cost fields |
| `CreateModels` SQL | N/A | INSERT omits cost columns |

## Design Decisions

### D1: Discovered model persistence — only enabled models are persisted at creation time

The wizard flow (`ProviderList.tsx:24-44`) filters out disabled models before sending the create request, and `CreateModels()` only inserts what it receives. **Decision: preserve this behavior.** Disabled models do not exist in the database until either (a) an admin enables them in the wizard, or (b) `RefreshModels` discovers them later (and defaults them to `is_enabled=false` for external providers, `true` for internal).

**Consequences:**
- The rate card will only show models that exist in `provider_models`. Models the provider supports but that were never enabled or refreshed will not appear.
- "Set all costs" in the wizard only applies to models currently in the table. Newly discovered models via refresh will still have NULL costs.
- This is acceptable: admins who want full coverage should use "Refresh Models" after initial setup, then set costs on the newly-added rows.

### D2: Cost field types — use `string` at API boundary, `float64` internally

The DB stores costs as `DECIMAL(12,8)`. The Go backend currently uses `*float64` for these fields, and `CalculateCost` operates on `float64`. This introduces rounding noise for very small per-token prices (e.g., `0.00000015`), which matters for chargeback audit diffs.

**Decision: transmit costs as JSON strings at the API boundary** (`"cost_per_input_token": "0.00000015"`). Parse to `float64` in the handler for internal use. This preserves the exact admin-entered value in audit logs and API responses without requiring a full decimal-math refactor of the existing pipeline.

**Implementation:**
- `UpdateModelRequest` (frontend) and `HandleUpdateModel` JSON decode use `*string` for cost fields
- `ModelConfig` (wizard payload, used by `HandleCreateProviderFull` via `CreateProviderRequest`) also uses `*string` for cost fields — string-to-float parsing happens in `HandleCreateProviderFull` before calling `CreateModels`, same as in `HandleUpdateModel`
- Both handlers parse via `strconv.ParseFloat`, validate >= 0, and pass `*float64` to the store layer
- `ProviderModel` JSON serialization uses string formatting to 8 decimal places for cost fields
- Audit log records the string representation for diffable precision
- Internal `CalculateCost` remains `float64` (consistent with existing pipeline -- a full decimal refactor is a separate effort)

### D3: NULL costs = model blocked for chat

This is the current behavior via `ValidatePricing`. This plan preserves it -- models without pricing are intentionally blocked. Alternative considered: default to $0.00 (free). Rejected because it would mask missing configuration and produce inaccurate chargeback reports.

### D4: No migration needed

The `cost_per_input_token` and `cost_per_output_token` columns already exist on `provider_models` (migration 000013). No new migration required.

## User Stories

### Admin (platform-admins group)

**US-A1: Set token costs during provider setup**
As an admin running the provider wizard, I want to enter input and output token costs per model in Step 4 (Configure Models), so that cost tracking is active from the moment the provider goes live.

**Acceptance criteria:**
- Two new columns in the wizard model table: "Input Cost" and "Output Cost"
- Values are in cost-per-token (DECIMAL(12,8)), e.g., `0.00000300` for $3/1M tokens
- Helper text shows "per token" with an example conversion (e.g., "$3.00 / 1M tokens = 0.000003")
- Costs are optional -- leaving them blank results in NULL (model will be blocked by ValidatePricing)
- Values are persisted via `CreateModels` INSERT
- Only enabled models are persisted (see D1); disabled models are omitted

**US-A2: Edit model configuration (defect fix + cost extension)**
As an admin viewing the provider model list, I want inline edits to actually persist (display name, max context, enable/disable), and I want to additionally edit input and output costs per model.

**Acceptance criteria:**
- Backend route `PUT /admin/providers/{id}/models/{modelId}` exists and is registered
- Inline edit mode adds two cost fields alongside existing display_name and max_context
- `UpdateModel` writes all fields including `cost_per_input_token` and `cost_per_output_token`
- Changes take effect immediately for new messages (no restart required)
- Audit event logged: `admin.model.update` with old and new values (requires `GetModel` read-before-write)

**US-A3: View current token costs in model list**
As an admin, I want to see current input/output costs displayed next to each model when I expand a provider, so I can quickly audit pricing configuration.

**Acceptance criteria:**
- Model row in ProviderList shows cost values (formatted as $/1M tokens for readability)
- Models with NULL costs show a warning indicator ("No pricing set — model blocked from chat")

**US-A4: Bulk-set costs for all models on a provider** *(Slice 2)*
As an admin setting up a new provider with many models at the same pricing tier, I want to set a default cost for all models at once, so I don't have to edit 20+ models individually.

**Acceptance criteria:**
- "Set all" row at the top of the model table in the wizard
- Entering values in "Set all" populates all model rows (individually overridable)
- In the provider model list (post-creation), a "Set default costs" action applies values to all models that currently have NULL costs

**US-A5: Identify models missing pricing** *(Slice 2)*
As an admin, I want to see a summary of models that are enabled but have no pricing configured, so I can fix configuration issues before users hit errors.

**Acceptance criteria:**
- Provider list shows a badge count of "X models unpriced" next to each provider
- Expanding the provider highlights unpriced models visually (warning color/icon)

### End User (chat user)

**US-U1: Understand why a model is unavailable**
As a user, when I select a model that has no pricing configured, I want a clear error message explaining the situation, not a cryptic API error.

**Acceptance criteria:**
- Current error: `MODEL_PRICING_UNCONFIGURED` / "model pricing is not configured" (HTTP 424)
- `useChat.ts` `onError` handlers translate `event.code === 'MODEL_PRICING_UNCONFIGURED'` to: "This model is not yet available. Contact your administrator to configure pricing."
- Same translation in both `streamMessage` and `regenerateMessage` error paths (both surface through `sse.ts` lines 49-52 for HTTP errors and lines 87-89 for SSE error events, landing in `useChat.ts` lines 70-77 and 117-123)

**US-U2: See cost transparency per message** *(future, out of scope)*
Listed here as a downstream story enabled by this work.

### Accountant / Finance (usage dashboard consumer)

**US-F1: View accurate cost data in usage reports**
As a finance team member viewing the usage dashboard, I want cost figures to reflect actual token pricing, so I can produce accurate chargeback reports.

**Acceptance criteria:**
- Usage dashboard by-model view shows non-zero `total_cost_usd` when pricing is configured
- CSV export includes correct `cost_usd` per row
- Costs are calculated as `(input_tokens * cost_per_input_token) + (output_tokens * cost_per_output_token)`

**US-F2: View per-model rate card** *(Slice 2)*
As a finance team member, I want to see the current pricing for each model (input and output cost per 1M tokens), so I can validate chargeback rates against vendor invoices.

**Acceptance criteria:**
- New admin API endpoint: `GET /admin/pricing/rate-card` returns all enabled models with their costs
- Response includes: provider_name, model_id, display_name, cost_per_input_token, cost_per_output_token
- UsageDashboard gains a "Rate Card" tab or section showing this data in a table
- Table is sortable by provider, model, or cost

**US-F3: Audit pricing changes**
As a finance team member, I want to see when pricing was changed and by whom, so I can reconcile cost differences across billing periods.

**Acceptance criteria:**
- `admin.model.update` audit events capture old and new cost values in the detail payload
- Requires `GetModel(providerID, modelID)` to read current state before update
- Existing audit log UI (`/admin/audit`) already renders these events

---

## Implementation Plan

### Slice 1: Must-Have (defect fix + cost write path)

Fixes the broken model update route, adds cost write support end-to-end, and translates the pricing error for users.

#### Task 1.1: Add `GetModel` store method

**File:** `internal/admin/model_store.go`

- New method: `GetModel(ctx, providerID uuid.UUID, modelID string) (*ProviderModel, error)`
- SELECT single row from `provider_models` WHERE `provider_id=$1 AND model_id=$2`
- **Not-found semantics:** return `(nil, nil)` when no row matches (not a wrapped error). This matches the existing store pattern (e.g., `documents.Store.GetByID`) and simplifies handler logic — the handler checks `model == nil` and returns 404.
- Returns current state for read-before-write audit diffs
- Add to `ModelStoreInterface` in `handler.go`

#### Task 1.2: Update `UpdateModel` with cost fields

**File:** `internal/admin/model_store.go`

- Add `costPerInputToken *float64` and `costPerOutputToken *float64` parameters to `UpdateModel`
- Update SQL: `SET display_name=$3, max_context_tokens=$4, is_enabled=$5, cost_per_input_token=$6, cost_per_output_token=$7`
- Update `ModelStoreInterface` in `handler.go` to match new signature

#### Task 1.3: Update `ModelConfig`, `CreateModels`, and `HandleCreateProviderFull`

**Files:** `internal/admin/model_store.go`, `internal/admin/handler.go`

- Add `CostPerInputToken *float64` and `CostPerOutputToken *float64` to `ModelConfig` struct
- Update `CreateModels` INSERT to include cost columns: `VALUES ($1, $2, $3, $4, $5, $6, $7)`
- `RefreshModels` unchanged -- new models default to NULL costs (correct behavior)
- In `CreateProviderRequest`, model cost fields arrive as `*string` from the frontend (see D2). Add string-to-float parsing and validation in `HandleCreateProviderFull` before passing `[]ModelConfig` to `CreateModels` -- same parse+validate logic as `HandleUpdateModel`

#### Task 1.4: Add `HandleUpdateModel` endpoint and register route

**File:** `internal/admin/handler.go`

- New handler: `HandleUpdateModel(w, r)` parsing `{id}` (provider UUID) and `{modelId}` (model ID string) from URL params
- JSON body with cost fields as `*string` (see D2): parse via `strconv.ParseFloat`, validate >= 0
- Read current model via `GetModel` before update (for audit diff); if `nil`, return 404
- Call `h.models.UpdateModel(...)` with all fields
- **Response contract:** return the updated `ProviderModel` as JSON (HTTP 200). The frontend `adminRequest()` (`admin.ts:58`) always parses a JSON body, so returning 204 would break the client. Returning the full model row also lets the UI update in place without local state reconstruction.
- Log `admin.model.update` audit event with detail payload containing old and new values (using string representations for cost precision)
- **Register route:** `r.With(AdminOnly).Put("/admin/providers/{id}/models/{modelId}", h.HandleUpdateModel)` in `RegisterRoutes` -- this is the critical defect fix

#### Task 1.5: Update frontend API types

**File:** `web/src/api/admin.ts`

- Add `cost_per_input_token?: string` and `cost_per_output_token?: string` to `UpdateModelRequest`
- Add cost fields to the models array in `CreateProviderFullRequest`

#### Task 1.6: Add cost inputs to ConfigureModelsStep (wizard)

**File:** `web/src/components/admin/ConfigureModelsStep.tsx`

- Add `costPerInputToken` and `costPerOutputToken` (both `string | undefined`) to `ModelRow` interface
- Add two columns to the model table: "Input Cost (per token)" and "Output Cost (per token)"
- Wire values through `onModelsChange` callback
- Empty inputs produce `undefined` (not `"0"`)

#### Task 1.7: Add cost display and editing to ProviderList

**File:** `web/src/components/admin/ProviderList.tsx`

- Display cost values in model rows (formatted as $/1M tokens for readability: `cost * 1_000_000`, show 2 decimal places)
- Show "No pricing" warning text for NULL costs
- Add cost input fields to inline edit mode (alongside existing display_name and max_context)
- Wire cost values through `adminApi.updateModel()`
- Update `editValues` state to include cost fields
- Update `handleSaveModel` to pass cost values

#### Task 1.8: Translate pricing error in useChat

**File:** `web/src/hooks/useChat.ts`

- In both `onError` handlers (lines 70-77 for `streamMessage`, lines 117-123 for `regenerateMessage`):
  - Check `event.code === 'MODEL_PRICING_UNCONFIGURED'`
  - Replace `event.message` with: "This model is not yet available. Contact your administrator to configure pricing."
  - All other error codes pass through unchanged

### Slice 2: Follow-up (polish and tooling)

Deferred to a separate effort after Slice 1 is verified.

#### Task 2.1: Bulk "Set all costs" in wizard
- "Set all" header row in ConfigureModelsStep populates all model rows

#### Task 2.2: Provider-level unpriced badges
- Badge on provider row showing "X models unpriced"
- Warning highlight on individual unpriced model rows

#### Task 2.3: Rate card endpoint and UI
- `GET /admin/pricing/rate-card` backend endpoint
- "Rate Card" tab in UsageDashboard with sortable table

#### Task 2.4: Decision on persisting disabled discovered models
- Evaluate whether `handleWizardSave` should persist all discovered models (with `is_enabled=false`) instead of filtering them out, to ensure complete rate card coverage at creation time

---

## Tests

### Slice 1 Tests

**T1: `model_store_test.go` — GetModel**
- Returns model by provider_id + model_id
- Returns `(nil, nil)` for non-existent model (not an error)

**T2: `model_store_test.go` — UpdateModel with cost fields**
- Updates model with both cost values set
- Updates with NULL costs (clearing pricing)
- Updates with only one cost set (independently nullable)
- Cost values at boundary: 0.0, very small (0.00000001), large values
- Existing fields (display_name, max_context_tokens, is_enabled) still work

**T3: `model_store_test.go` — CreateModels with cost fields**
- Creates models with cost values
- Creates models without cost values (NULL default)

**T4: `handler_test.go` — HandleUpdateModel**
- 200: valid update with costs
- 200: valid update clearing costs (explicit null)
- 200: update without cost fields (backwards compatible with existing frontend calls for enable/disable)
- 400: negative cost values rejected
- 400: non-numeric cost string rejected
- 400: invalid provider ID
- 400: invalid request body
- 404: model not found (`GetModel` returns `nil, nil`)
- Verify response body is the updated `ProviderModel` JSON (not status text)
- Verify audit event detail includes `old_cost_per_input_token`, `new_cost_per_input_token` (string format)

**T5: Existing test updates**
- Update `mockModelStoreI.UpdateModel` signature in `handler_test.go` to include cost params
- Add `GetModel` to `mockModelStoreI`
- Fix pre-existing `collab/store_test.go:179` failure (wrong arg count for `store.Update`)

**T6: `ConfigureModelsStep.test.tsx`**
- Renders cost input columns
- Cost values flow through `onModelsChange` callback
- Empty cost inputs produce `undefined` (not empty string or 0)

**T7: `ProviderList.test.tsx`**
- Displays formatted cost ($/1M) in expanded model row
- Shows "No pricing" for NULL costs
- Inline edit saves cost values via `adminApi.updateModel`
- Enable/disable toggle still works (backwards compat with existing partial implementation)

**T8: `useChat.ts` error translation**
- `MODEL_PRICING_UNCONFIGURED` code produces user-friendly message
- Other error codes pass through unchanged

### E2E Verification (manual or browser automation)

**T9: Full cost pipeline**
1. Create a provider with models and costs via wizard
2. Verify `ValidatePricing` passes for the configured model
3. Send a message, verify `token_usage.cost_usd` is non-zero
4. Query usage dashboard, verify cost data appears
5. Export CSV, verify cost column has values
6. Update cost via admin UI inline edit, verify new messages use new rate
7. Clear cost (set to null), verify model is blocked with user-friendly error

---

## Files Modified (Slice 1)

| File | Changes |
|------|---------|
| `internal/admin/model_store.go` | `GetModel` method, `ModelConfig` + cost fields, `UpdateModel` + cost params, `CreateModels` + cost columns |
| `internal/admin/handler.go` | `ModelStoreInterface` + `GetModel` + cost params, `HandleUpdateModel` handler, route registration |
| `internal/admin/handler_test.go` | Mock signature updates, `HandleUpdateModel` tests |
| `internal/admin/model_store_test.go` | Tests for `GetModel`, cost in `UpdateModel` and `CreateModels` |
| `internal/collab/store_test.go` | Fix pre-existing `store.Update` arg count (line 179) |
| `web/src/api/admin.ts` | `UpdateModelRequest` + cost string fields, wizard model config + cost fields |
| `web/src/components/admin/ConfigureModelsStep.tsx` | Cost input columns |
| `web/src/components/admin/ConfigureModelsStep.test.tsx` | Cost input tests |
| `web/src/components/admin/ProviderList.tsx` | Cost display, inline edit cost fields |
| `web/src/components/admin/ProviderList.test.tsx` | Cost display + edit tests |
| `web/src/hooks/useChat.ts` | `MODEL_PRICING_UNCONFIGURED` error translation |

## Out of Scope

- Model picker hiding/graying unpriced models
- Per-message cost display to end users
- Automated cost import from vendor APIs
- Historical cost versioning (only current rate stored; audit log provides history)
- Cost alerts/notifications when pricing changes
- Full decimal-math refactor of `CalculateCost` pipeline (separate effort if needed)
