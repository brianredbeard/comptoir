# Provider Wizard & Model Governance Implementation Plan

Created: 2026-04-17
Author: sovereign@local
Status: VERIFIED
Approved: Yes
Iterations: 0
Worktree: No
Type: Feature

## Summary

**Goal:** Replace the bare-bones admin provider list with a 4-step wizard (type → credentials → test → configure models), add per-model allowlist with context limits and cost rates, store secrets in Vault with encrypted DB fallback, and enforce context window limits at chat time.

**Architecture:** New `provider_models` table for model governance. Provider credentials stored in Vault at `secret/data/chatplatform/providers/{name}` with AES-256-GCM encrypted DB fallback. Provider test endpoint calls sidecar to validate credentials. Context window enforcement in Go API before sidecar call.

**Tech Stack:** Go (pgx, vault/api, crypto/aes), React + PatternFly 6 (Wizard component), Python sidecar (model discovery).

## Scope

### In Scope

- Schema: `provider_models` table, new columns on `model_providers` and `users`
- Backend: provider test endpoint, Vault secrets write with DB fallback, model CRUD
- Backend: context window enforcement (hard reject at limit)
- Frontend: 4-step provider wizard (type cards, dynamic credentials form, connection test, model config)
- Frontend: provider list overhaul (model count, refresh, edit, disable)
- Six provider types: OpenAI, Anthropic, VertexAI, vLLM, ramalama, Custom

### Out of Scope

- Chat sidebar overhaul (separate plan)
- Message management / ALT+Enter (separate plan)
- Cost center accounting / analytics dashboard (separate plan)
- Slash commands, document attachment (separate plan)

## Context for Implementer

- **Design spec:** `docs/superpowers/specs/2026-04-17-ui-overhaul-provider-mgmt-design.md` sections 2-3
- **Existing provider store:** `internal/admin/provider_store.go` — basic CRUD, needs overhaul
- **Existing admin handler:** `internal/admin/handler.go` — provider endpoints, needs wizard support
- **Existing admin UI:** `web/src/components/admin/ProviderList.tsx` — list + delete only
- **Vault client:** `internal/platform/vault/vault.go` — GetSecret exists, needs SetSecret
- **Sidecar provider client:** `internal/platform/provider/client.go` — ListModels exists
- **Chat message handler:** `internal/chat/message_handler.go` — needs context limit check before sidecar call
- **Existing schema:** `model_providers` table (migration 000004), needs new columns

## Runtime Environment

- Go API: port 8080, `go run ./cmd/server`
- Python sidecar: port 50052 (when running)
- PostgreSQL: berstuk:5432
- Vault: optional (CHATPLATFORM_VAULT_ADDR)

## Assumptions

- Vault client can write secrets (not just read) — needs SetSecret method added
- Sidecar ListModels returns model IDs that can be stored in provider_models
- PatternFly 6 has a Wizard component suitable for multi-step forms
- Provider credentials are type-specific (API key vs service account JSON vs OAuth2)

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| VertexAI service account JSON is large (multi-KB) | Low | Low | Store as blob in Vault, not in DB column |
| Provider test times out on slow endpoints | Medium | Low | 10s timeout on test, clear error message |
| Model discovery returns hundreds of models | Low | Medium | Paginate the allowlist UI, show search/filter |

## Goal Verification

### Truths

1. Admin can create a provider via wizard, entering credentials that are stored in Vault (or encrypted DB)
2. Admin can test a provider connection and see discovered models
3. Admin can enable specific models with per-model context limits
4. Users see only enabled models in the model picker
5. Chat requests exceeding the context limit are rejected with a clear error
6. Admin can refresh models on an existing provider without re-entering credentials

### Artifacts

1. `internal/platform/db/migrations/000013_create_provider_models.up.sql`
2. `internal/admin/provider_wizard.go` — test + model discovery endpoints
3. `internal/platform/vault/vault.go` — SetSecret method
4. `web/src/components/admin/ProviderWizard.tsx`

## Progress Tracking

- [x] Task 1: Schema — provider_models table + model_providers columns
- [x] Task 2: Vault secrets — SetSecret with encrypted DB fallback
- [x] Task 3: Provider test + model discovery endpoint
- [x] Task 4: Provider CRUD overhaul — create with secrets, update, model management
- [x] Task 5: Context window enforcement in chat handler
- [x] Task 6: Model picker — serve only enabled models
- [x] Task 7: Frontend — provider wizard (Steps 1-2: type + credentials)
- [x] Task 8: Frontend — provider wizard (Steps 3-4: test + configure models)
- [x] Task 9: Frontend — provider list overhaul + edit flow
- [x] Task 10: E2E tests

**Total Tasks:** 10 | **Completed:** 10 | **Remaining:** 0

## Implementation Tasks

### Task 1: Schema — provider_models table + model_providers columns

**Objective:** Create the provider_models table for model allowlist and add new columns to model_providers.

**Dependencies:** None

**Files:**

- Create: `internal/platform/db/migrations/000013_create_provider_models.up.sql`
- Create: `internal/platform/db/migrations/000013_create_provider_models.down.sql`

**Key Decisions / Notes:**

- provider_models: id, provider_id FK, model_id TEXT, display_name, is_enabled BOOLEAN, max_context_tokens INT, cost_per_input_token DECIMAL, cost_per_output_token DECIMAL
- model_providers: add default_max_context_tokens INT DEFAULT 32768, add encrypted_credentials BYTEA, add auth_method TEXT
- UNIQUE constraint on (provider_id, model_id) to prevent duplicates

**Definition of Done:**

- [ ] Migration creates provider_models table
- [ ] Migration adds columns to model_providers
- [ ] Down migration reverses cleanly
- [ ] `go test ./...` passes

---

### Task 2: Vault Secrets — SetSecret with encrypted DB fallback

**Objective:** Add write capability to Vault client. When Vault is unavailable, encrypt credentials with AES-256-GCM and store in `encrypted_credentials` column.

**Dependencies:** Task 1

**Files:**

- Modify: `internal/platform/vault/vault.go` — add SetSecret method
- Create: `internal/platform/vault/crypto.go` — AES-256-GCM encrypt/decrypt for DB fallback
- Create: `internal/platform/vault/vault_test.go` — test encryption round-trip

**Key Decisions / Notes:**

- SetSecret writes to `secret/data/chatplatform/providers/{name}`
- Encryption key from CHATPLATFORM_ENCRYPTION_KEY env var (32 bytes, hex-encoded)
- Encrypt: AES-256-GCM with random nonce, store nonce+ciphertext in encrypted_credentials
- Provider store checks Vault first, falls back to encrypted DB column

**Definition of Done:**

- [ ] SetSecret writes to Vault when available
- [ ] Encrypt/Decrypt round-trip works with AES-256-GCM
- [ ] Provider credentials never stored in plaintext in DB
- [ ] Unit tests for encryption

---

### Task 3: Provider Test + Model Discovery Endpoint

**Objective:** `POST /api/v1/admin/providers/test` validates credentials by calling the sidecar's ListModels.

**Dependencies:** None

**Files:**

- Create: `internal/admin/provider_wizard.go` — test endpoint handler
- Modify: `internal/admin/handler.go` — register new route
- Modify: `internal/platform/provider/client.go` — add TestProvider method

**Key Decisions / Notes:**

- Request body: type, credentials (API key, endpoint, etc.)
- Backend creates a temporary sidecar provider config, calls ListModels
- Returns: { success: bool, models: [{id, name}], error?: string }
- 10-second timeout on the test call
- Does NOT save anything — just validates and discovers

**Definition of Done:**

- [ ] POST /admin/providers/test returns discovered models on success
- [ ] Returns clear error on failure (bad key, unreachable, timeout)
- [ ] Admin-only (403 for non-admin)

---

### Task 4: Provider CRUD Overhaul

**Objective:** Update provider create/update to handle secrets storage, model management, and the new schema.

**Dependencies:** Task 1, Task 2

**Files:**

- Modify: `internal/admin/provider_store.go` — new create/update with credentials
- Create: `internal/admin/model_store.go` — CRUD for provider_models
- Modify: `internal/admin/handler.go` — new create/update/refresh handlers

**Key Decisions / Notes:**

- Create: receives full wizard payload (type, credentials, enabled models with limits)
- Saves credentials to Vault (or encrypted DB), stores vault_path in model_providers
- Inserts provider_models rows for discovered models
- Refresh: re-runs model discovery, adds new models as disabled, preserves existing config
- Provider name must be unique (already enforced)

**Definition of Done:**

- [ ] Create provider saves credentials to Vault or encrypted DB
- [ ] Provider_models rows created for each discovered model
- [ ] Refresh adds new models without losing existing enable/disable decisions
- [ ] Update changes provider config without re-entering credentials

---

### Task 5: Context Window Enforcement

**Objective:** Before calling the sidecar for chat, check message token count against the model's max_context_tokens. Hard reject if exceeded.

**Dependencies:** Task 1

**Files:**

- Modify: `internal/chat/message_handler.go` — add context limit check
- Create: `internal/chat/context.go` — token counting + limit checking logic
- Modify: `internal/admin/model_store.go` — GetModelLimit method

**Key Decisions / Notes:**

- Look up model's max_context_tokens (fall back to provider default_max_context_tokens)
- Sum token_count from all messages in conversation
- If sum > limit: return 400 CONTEXT_LIMIT_EXCEEDED with model name and limit
- Frontend shows red alert banner with actionable message

**Definition of Done:**

- [ ] Chat rejects when token count exceeds model limit
- [ ] Error message includes limit value and model name
- [ ] Chat works normally when under limit
- [ ] Falls back to provider default when model has no override

---

### Task 6: Model Picker — Serve Only Enabled Models

**Objective:** `GET /api/v1/models` returns only enabled models from provider_models, formatted as `{provider_name}/{model_id}`.

**Dependencies:** Task 1, Task 4

**Files:**

- Modify: `internal/chat/handler.go` — update HandleListModels
- Create: `internal/admin/model_store.go` — ListEnabledModels query (if not already created in Task 4)

**Key Decisions / Notes:**

- Query: SELECT pm.*, mp.name as provider_name FROM provider_models pm JOIN model_providers mp ON pm.provider_id = mp.id WHERE pm.is_enabled = true AND mp.is_enabled = true
- Return format: { id: "provider_name/model_id", name: display_name || model_id, provider: provider_name }
- If no provider_models exist (no providers configured), return empty list
- Model picker in frontend already consumes this endpoint

**Definition of Done:**

- [ ] GET /models returns only enabled models
- [ ] Format is provider_name/model_id
- [ ] Disabled models and disabled providers excluded
- [ ] Empty list when no providers configured

---

### Task 7: Frontend — Provider Wizard Steps 1-2

**Objective:** Build the first two wizard steps: provider type selection (cards) and dynamic credentials form.

**Dependencies:** None (frontend only)

**Files:**

- Create: `web/src/components/admin/ProviderWizard.tsx` — wizard container
- Create: `web/src/components/admin/ProviderTypeStep.tsx` — type cards
- Create: `web/src/components/admin/CredentialsStep.tsx` — dynamic form
- Modify: `web/src/components/admin/ProviderList.tsx` — "Add Provider" button opens wizard

**Key Decisions / Notes:**

- PatternFly Wizard component for multi-step flow
- Step 1: six cards (OpenAI, Anthropic, VertexAI, vLLM, ramalama, Custom)
- Step 2: form fields change based on type + auth method
- API Key: name, key, optional base URL
- VertexAI: name, project ID, region, auth method toggle, file upload or WIF fields
- vLLM/ramalama: name, endpoint, auth method radio (None/API Key/OAuth2)
- Custom: name, base URL (required), API key

**Definition of Done:**

- [ ] Six provider type cards render with icons/descriptions
- [ ] Selecting a card advances to Step 2
- [ ] Step 2 form adapts to selected type
- [ ] VertexAI shows file upload for service account JSON
- [ ] vLLM/ramalama shows auth method radio
- [ ] npm run build succeeds

---

### Task 8: Frontend — Provider Wizard Steps 3-4

**Objective:** Connection test with auto-run and model configuration with allowlist.

**Dependencies:** Task 3 (test endpoint), Task 7

**Files:**

- Create: `web/src/components/admin/TestConnectionStep.tsx`
- Create: `web/src/components/admin/ConfigureModelsStep.tsx`
- Modify: `web/src/api/admin.ts` — add testProvider, createProviderFull, refreshModels

**Key Decisions / Notes:**

- Step 3: auto-calls POST /admin/providers/test on mount, shows spinner then result
- Green check + "N models discovered" on success, red X + error on failure
- Back button to fix credentials
- Step 4: table of discovered models with: checkbox, model ID, display name input, max context input
- Provider default context limit at top
- "Allow all" toggle for vLLM/ramalama
- Save calls the new create endpoint with full payload

**Definition of Done:**

- [ ] Connection test auto-runs and shows result
- [ ] Failed test shows error and allows going back
- [ ] Model table shows discovered models with checkboxes
- [ ] Per-model context limit input works
- [ ] Allow all toggle checks all boxes
- [ ] Save creates provider with all config

---

### Task 9: Frontend — Provider List Overhaul

**Objective:** Replace bare provider table with rich list showing model count, status, and actions.

**Dependencies:** Task 4, Task 7

**Files:**

- Modify: `web/src/components/admin/ProviderList.tsx` — full overhaul
- Modify: `web/src/api/admin.ts` — update provider list to include model counts

**Key Decisions / Notes:**

- Columns: Name, Type (badge), Status (enabled/disabled toggle), Models (count), Actions
- Actions: Edit (opens wizard in edit mode), Refresh Models, Disable/Enable, Delete
- "Add Provider" button opens wizard
- Edit mode: wizard pre-populated, Step 2 shows "credentials saved" (not the actual key)
- Refresh: calls refresh endpoint, shows updated model count

**Definition of Done:**

- [ ] Provider list shows model count per provider
- [ ] Enable/disable toggle works
- [ ] Refresh Models button discovers new models
- [ ] Edit opens pre-populated wizard
- [ ] Delete with confirmation

---

### Task 10: E2E Tests

**Objective:** End-to-end tests for provider creation, model governance, and context enforcement.

**Dependencies:** Tasks 1-6

**Files:**

- Create: `test/e2e/provider_wizard_test.go`

**Key Decisions / Notes:**

- Test: admin creates provider via API with credentials
- Test: admin enables specific models
- Test: GET /models returns only enabled models
- Test: chat with oversized context is rejected
- Test: non-admin cannot create providers

**Definition of Done:**

- [ ] Provider CRUD with secrets works end-to-end
- [ ] Model allowlist filters model picker
- [ ] Context limit enforcement works
- [ ] All E2E tests pass
