# UI Overhaul & Provider Management — Design Specification

**Status:** PARTIAL — Sections 1-5, 7 implemented, Sections 6, 8-13 pending
**Date:** 2026-04-17
**Type:** Feature

### Implementation Status

| Section | Status | Plan |
|---------|--------|------|
| 1. Chat Sidebar Overhaul | **VERIFIED** | [chat-sidebar-overhaul](../../plans/2026-04-17-chat-sidebar-overhaul.md) |
| 2. Provider Management Wizard | **VERIFIED** | [provider-wizard-model-governance](../../plans/2026-04-17-provider-wizard-model-governance.md), [admin-crud-completeness](../../../docs/plans/2026-04-18-admin-crud-completeness.md) |
| 3. Model Governance & Cost Controls | **VERIFIED** (schema + context enforcement + inline edit) | Same as Section 2 |
| 4. Message Management | **VERIFIED** | [message-management](../../plans/2026-04-18-message-management.md) |
| 5. Workspace Member Management | **VERIFIED** | [chat-sidebar-overhaul](../../plans/2026-04-17-chat-sidebar-overhaul.md), [admin-crud-completeness](../../../docs/plans/2026-04-18-admin-crud-completeness.md) |
| 6. Prompt Template Management | Partial (CRUD exists, slash commands not started) | — |
| 7. Document Attachment | **VERIFIED** | [file-attachment-mime](../../../docs/plans/2026-04-18-file-attachment-mime.md) |
| 8. Cost Center Accounting | Not started (schema defined, not implemented) | — |
| 9. Error Handling | Partial (context limit error, upload errors implemented) | — |
| 10. Sharing & Export | Not started (US-2.20 – US-2.24) | — |
| 11. Model Switching & Regeneration | Partial (US-2.25 done, US-2.26–2.28 pending) | — |
| 12. Feedback & Moderation | Not started (US-2.29 – US-2.33) | — |
| 13. Saved Queries & Shortcuts | Not started (US-2.34 – US-2.36) | — |
| Infra: Sidecar Elimination | **VERIFIED** | [eliminate-sidecar-any-llm-go](../../plans/2026-04-17-eliminate-sidecar-any-llm-go.md) |

## Overview

Comprehensive redesign addressing critical UI gaps identified in user story testing, informed by competitive analysis of Open WebUI and LibreChat. Covers: chat sidebar overhaul, provider management wizard, model governance with cost controls, message management, workspace collaboration, prompt templates, document attachment, and cost-center accounting.

---

## 1. Chat Sidebar Overhaul ✅ IMPLEMENTED

> **Implemented in:** [2026-04-17-chat-sidebar-overhaul.md](../../plans/2026-04-17-chat-sidebar-overhaul.md)
>
> **Frontend:** `GroupedConversationList.tsx` (workspace-grouped sidebar with collapsible sections), `ConversationContextMenu.tsx` (rename, move, fork, delete), `WorkspaceSwitcher.tsx`, `WorkspaceMemberModal.tsx` (member management with role assignment). Personal workspace always first, conversations with `workspace_id = NULL` under Personal.
>
> **Backend:** Workspace CRUD (`internal/collab/`), conversation move/fork endpoints, SpiceDB ReBAC for workspace permissions. `POST /conversations/{id}/fork`, `PUT /conversations/{id}/workspace`, workspace member endpoints.

### Grouped Conversation View

Conversations displayed in collapsible sections grouped by workspace.

```
┌─────────────────────────┐
│ [+ New Chat]            │
├─────────────────────────┤
│ ▼ Personal          ⋮   │
│   Morning chat       ⋮   │
│   Code review        ⋮   │
├─────────────────────────┤
│ ▶ Engineering Docs   ⋮   │
├─────────────────────────┤
│ ▶ Data Science       ⋮   │
└─────────────────────────┘
```

- Personal section always first, expanded by default
- Other workspaces collapsed by default
- Conversations with `workspace_id = NULL` appear under Personal
- "New Chat" creates in Personal workspace by default

### Conversation Context Menu (⋮)

- **Rename** — inline edit
- **Move to...** → submenu of accessible workspaces
- **Fork from here** — creates new conversation with messages up to this point
- **Delete** — confirm dialog

### Workspace Group Header Menu (⋮)

- **New conversation** — creates in this workspace
- **Manage members** — opens member modal
- **Workspace settings** — name, description, cost center
- **Delete workspace** — confirm dialog (only for owner)

---

## 2. Provider Management Wizard ✅ IMPLEMENTED

> **Implemented in:** [2026-04-17-provider-wizard-model-governance.md](../../plans/2026-04-17-provider-wizard-model-governance.md) (Tasks 3, 4, 7, 8, 9)
>
> **Backend:** `POST /admin/providers` (full wizard create), `POST /admin/providers/test` (credential validation via sidecar `TestProvider` RPC), `POST /admin/providers/{id}/refresh`, `PUT /admin/providers/{id}/enabled`, `GET /admin/providers/{id}/models`. Credentials stored in Vault (`SetSecret`) with AES-256-GCM encrypted DB fallback.
>
> **Frontend:** `ProviderWizard.tsx` (4-step PatternFly Wizard in modal), `ProviderTypeStep.tsx` (6 type cards), `CredentialsStep.tsx` (dynamic form per type), `TestConnectionStep.tsx` (auto-run test on mount), `ConfigureModelsStep.tsx` (model allowlist table). `ProviderList.tsx` overhauled with enable/disable toggle, refresh models, delete with confirmation.
>
> **Proto:** `TestProvider` RPC added to `ProviderService` in `provider.proto`. Sidecar `_create_temp_provider()` factory supports all 6 types.

### Step 1 — Select Provider Type

Six cards:

| Provider | Auth Options |
|----------|-------------|
| OpenAI | API Key |
| Anthropic | API Key |
| Google VertexAI | Service Account JSON (primary), Workload Identity (advanced) |
| vLLM | None, API Key, OAuth2/OIDC |
| ramalama | None, API Key, OAuth2/OIDC |
| Custom OpenAI-compatible | API Key + Base URL (required) |

### Step 2 — Credentials

Dynamic form based on type and auth method:

**API Key providers (OpenAI, Anthropic, Custom):**
- Name (unique, required — user-facing identifier everywhere)
- API Key (password field)
- Base URL (optional for OpenAI/Anthropic, required for Custom)

**VertexAI:**
- Name (required)
- Project ID, Region (dropdown)
- Auth toggle: Service Account Key (file upload) | Workload Identity (pool ID + provider ID)

**vLLM / ramalama:**
- Name (required)
- Endpoint URL (required)
- Auth method radio: None | API Key | OAuth2/OIDC
  - API Key → key field
  - OAuth2/OIDC → token endpoint URL, client ID, client secret

### Step 3 — Test Connection

- Auto-runs on entering step
- Backend `POST /api/v1/admin/providers/test` validates credentials, calls list-models
- Green check + model count on success, red X + error on failure
- Back button to fix credentials

### Step 4 — Configure Models

- Table of discovered models: Model ID, Display Name, Enabled (checkbox), Max Context (number input)
- Provider default context limit at top (applies to all without override)
- "Allow all" toggle for internal providers (vLLM, ramalama)
- External providers: nothing enabled by default (allowlist)
- Save → write credentials to Vault (or encrypted DB fallback) → insert DB rows

### Secrets Flow

1. Credentials entered in Step 2
2. Backend writes to Vault at `secret/data/chatplatform/providers/{name}`
3. Falls back to AES-256-GCM encrypted column in `model_providers` if Vault unavailable
4. DB stores Vault path OR encrypted blob — never plaintext
5. Provider name displayed everywhere, type shown as badge

### Provider List (Admin Tab)

| Name | Type | Status | Models | Actions |
|------|------|--------|--------|---------|
| Production Inference | vLLM | Enabled | 3 | Edit, Refresh Models, Disable, Delete |
| Nebius EU | Custom | Enabled | 12 | Edit, Refresh Models, Disable, Delete |

"Refresh Models" re-runs Step 3 discovery, preserves existing enable/disable.

---

## 3. Model Governance & Cost Controls ✅ PARTIALLY IMPLEMENTED

> **Implemented in:** [2026-04-17-provider-wizard-model-governance.md](../../plans/2026-04-17-provider-wizard-model-governance.md) (Tasks 1, 5, 6)
>
> **Done:** `provider_models` table (migration 000013), `default_max_context_tokens` + `encrypted_credentials` + `auth_method` columns on `model_providers`. Context window enforcement in `message_handler.go` (hard reject with `CONTEXT_LIMIT_EXCEEDED`). `GET /models` returns only enabled models in `provider_name/model_id` format via `DBModelLister`. `GetModelLimit` falls back from per-model to provider default to 32768.
>
> **Not done:** `token_usage` table, cost-per-token tracking, per-message model switching, cost center accounting (Section 8), admin analytics dashboard, per-user budget limits. These require separate plans.

### Schema

```sql
-- New table
provider_models (
  id                    UUID PK,
  provider_id           UUID FK → model_providers,
  model_id              TEXT NOT NULL,
  display_name          TEXT,
  is_enabled            BOOLEAN DEFAULT false,
  max_context_tokens    INT,              -- NULL = use provider default
  cost_per_input_token  DECIMAL(12,8),    -- USD per token (optional)
  cost_per_output_token DECIMAL(12,8),
  created_at            TIMESTAMPTZ
)

-- New column on model_providers
ALTER TABLE model_providers ADD COLUMN default_max_context_tokens INT DEFAULT 32768;
```

### Model Display Format

`{provider_name} / {display_name || model_id}`

Examples: `Production Inference / granite-3b`, `OpenAI / gpt-4o-mini`

### Context Window Enforcement

- Chat API checks token count of message history + system prompt against `max_context_tokens`
- Falls back to provider `default_max_context_tokens` if per-model not set
- **Hard reject** with 400: `"Context window exceeded (32768 token limit for Production Inference / granite-3b)"`
- Frontend shows red alert banner with actionable guidance

### Per-Message Model Switching

- Model picker dropdown available per message (not just per conversation)
- Selecting a different model for a message sends to that model's provider
- Conversation stores `model_id` per message (already in schema)

---

## 4. Message Management ✅ IMPLEMENTED

> **Implemented in:** [2026-04-18-message-management.md](../../plans/2026-04-18-message-management.md)
>
> **Backend:** `HandleDeleteMessage` (soft-delete with `deleted_at`), `HandleInsertMessage` (save without AI response, role selector), `HandleGetUsage` (token count and limit). Migration 000014 adds `deleted_at` column. Audit logging for message operations.
>
> **Frontend:** `MessageList.tsx` — hover delete button, multi-select mode with bulk delete, collapsible long messages (Show more/less). `ChatInput.tsx` — Insert mode toggle with role selector (User/Assistant/System), ALT+Enter shortcut. `ContextIndicator.tsx` — token usage bar with color thresholds.

### Delete Individual Messages

- Hover on any message → small "×" button appears
- Soft-delete: sets `deleted_at` timestamp, excluded from future queries
- Audit log records `message.delete` with message ID
- Admin can query soft-deleted messages for compliance

### Insert Message Without Response (ALT+Enter)

- ALT+Enter (or toggle button) saves message WITHOUT calling the AI
- Message appears in conversation as normal
- Becomes part of context for next actual send
- Role selector appears in insert mode: User | Assistant | System
- Use cases: few-shot examples, manual context curation, correcting AI responses

### Context Usage Indicator

```
████████░░ 12,847 / 32,768 tokens
```

- Displayed below model picker in conversation view
- Color: green < 80%, yellow 80-95%, red > 95%
- Updates after each message send/receive
- Token count from `messages.token_count` column (already tracked)

### Conversation Forking

- "Fork from here" in message context menu or conversation menu
- Creates new conversation with all messages up to the selected point
- New conversation gets its own SpiceDB owner tuple
- Original conversation unchanged
- Backend: `POST /api/v1/conversations/{id}/fork?from_message={messageId}`

---

## 5. Workspace Member Management ✅ IMPLEMENTED

> **Implemented in:** [2026-04-17-chat-sidebar-overhaul.md](../../plans/2026-04-17-chat-sidebar-overhaul.md) (modal UI), [2026-04-18-admin-crud-completeness.md](../../../docs/plans/2026-04-18-admin-crud-completeness.md) (backend member list enrichment)
>
> **Backend:** `internal/collab/member_handler.go` — `GET/POST/DELETE /workspaces/:id/members`. SpiceDB `ReadRelationships` for member list queries, enriched with user data (display_name, email) via `admin.UserStore`. `GET /users/search?email=` for member lookup.
>
> **Frontend:** `WorkspaceMemberModal.tsx` — add/remove members with role assignment (viewer/editor), owner shown but not removable. Triggered from workspace group header menu.

### Member Modal

Triggered from workspace group header ⋮ → "Manage members"

```
┌─────────────────────────────────────┐
│ Engineering Docs — Members          │
├─────────────────────────────────────┤
│ [email input         ] [Role ▾] [+]│
├─────────────────────────────────────┤
│ Alice (owner)                       │
│ Bob — Viewer              [Remove]  │
│ Charlie — Editor          [Remove]  │
├─────────────────────────────────────┤
│ Cost Center: [ENG-2026-AI  ]        │
│                            [Close]  │
└─────────────────────────────────────┘
```

- Add by email → look up user → write SpiceDB relationship
- Roles: Viewer, Editor, Admin
- Owner shown but not removable
- Only owner and admins see add/remove controls
- Cost center field (optional) — see Section 8

### Backend

- `GET /api/v1/workspaces/:id/members` — list members
- `POST /api/v1/workspaces/:id/members` — add member (email + role)
- `DELETE /api/v1/workspaces/:id/members/:userId` — remove member
- `GET /api/v1/users/search?email=...` — find user by email

---

## 6. Prompt Template Management

### Slash Commands

- Type `/` in chat input → dropdown of available prompts filtered by keystroke
- Selecting a prompt inserts its content as the system prompt
- Prompts with `{{variables}}` show a popup form before insertion

### Prompts Page

```
┌──────────────────────────────────────────────────┐
│ Prompt Templates    Workspace: [All ▾]  [Create] │
├──────────────────────────────────────────────────┤
│ Name         │ Ver │ Command │ Tags   │ Actions  │
│ Code Review  │ v2  │ /review │ eng    │ Edit Del │
│ SQL Helper   │ v1  │ /sql    │ data   │ Edit Del │
└──────────────┴─────┴─────────┴────────┴──────────┘
```

### Create/Edit Modal

- Name (required)
- Slash command (auto-generated from name, editable)
- Content (multi-line textarea)
- Tags (chip input)
- Workspace (dropdown)
- On edit: creates new version (insert, not update)

### Variables

Phase 1: `{{variable_name}}` replaced with text input popup.
Phase 2 (later): typed variables with select, number, date pickers.

---

## 7. Document Attachment ✅ IMPLEMENTED

> **Implemented in:** [2026-04-18-file-attachment-mime.md](../../../docs/plans/2026-04-18-file-attachment-mime.md)
>
> **Backend:** `internal/chat/attachment_handler.go` — `POST/GET/DELETE /conversations/{id}/attachments`, `PATCH .../mode` (Full/RAG toggle). `internal/chat/mime.go` — MIME detection with extension fallback, text/code extraction with language-aware code block wrapping. `internal/chat/attachment_rag.go` — RAG sidecar ingestion for large files. PDF text extraction via `ledongthuc/pdf`. Migration 000016 creates `message_attachments` table. Files stored at `data/uploads/` and served via `/public/uploads/`.
>
> **Frontend:** `ChatInput.tsx` — drag-and-drop zone overlay, paperclip upload button (file chooser), clipboard paste handling with MIME-correct extensions. `AttachmentChips.tsx` — pending attachment display with filename, size, Full/RAG mode toggle, remove button (memoized). `AttachmentDisplay.tsx` — inline image previews in message bubbles, non-image attachment metadata strips with download links. `DocumentPicker.tsx` — `#` command autocomplete dropdown for workspace documents (debounced, cached).
>
> **Message flow:** `SendMessageRequest` extended with `attachment_ids`. On send, attachments linked to message. Full-mode attachment content (text, code blocks) injected into LLM context. RAG-mode attachments ingested to sidecar and retrieved via filtered chunk queries. `HandleListMessages` enriches messages with attachment data.

### `#` Command in Chat

- Type `#` in chat input → dropdown of workspace documents
- Select a document to attach it to the current message context
- Smart routing based on file size:
  - **Small files** (< model context window): inject full text directly into prompt
  - **Large files** (> context window): use RAG retrieval (top-K relevant chunks)
- User can toggle per-attachment: "Full context" vs "RAG search"

### Attachment Display

- Attached documents shown as chips above the chat input
- Each chip shows: filename, mode (Full | RAG), remove button
- On send: attached context prepended to the message

---

## 8. Cost Center Accounting

### Architecture

```sql
-- New table: tracks token usage per request
token_usage (
  id              UUID PK,
  user_id         UUID FK → users,
  workspace_id    UUID FK → workspaces (nullable),
  provider_id     UUID FK → model_providers,
  model_id        TEXT,
  conversation_id UUID FK → conversations,
  message_id      UUID FK → messages,
  input_tokens    INT NOT NULL,
  output_tokens   INT NOT NULL,
  cost_usd        DECIMAL(12,8),    -- calculated from provider_models rates
  cost_center     TEXT,              -- from workspace or user default
  created_at      TIMESTAMPTZ
)

-- New column on workspaces
ALTER TABLE workspaces ADD COLUMN cost_center TEXT;

-- New column on users
ALTER TABLE users ADD COLUMN default_cost_center TEXT;
```

### How Costs Flow

1. User sends message in a workspace conversation
2. Sidecar returns `Usage` (prompt_tokens, completion_tokens) in the response
3. Go API looks up `cost_per_input_token` and `cost_per_output_token` from `provider_models`
4. Calculates `cost_usd = (input_tokens × input_rate) + (output_tokens × output_rate)`
5. Inserts `token_usage` row with cost center from workspace (or user default)
6. Cost center is a free-text string matching the org's accounting codes (e.g., "ENG-2026-AI", "DS-RESEARCH")

### Cost Center Assignment

- **Per workspace:** Set in workspace settings modal. All conversations in this workspace use this cost center.
- **Per user (default):** Set in user profile. Used when workspace has no cost center.
- **Fallback:** If neither set, cost_center is NULL (unattributed).

### Admin Analytics Dashboard

New admin tab: **Usage & Costs**

| View | What it shows |
|------|--------------|
| By user | Total tokens, total cost, breakdown by model |
| By workspace | Total cost, cost center, breakdown by user |
| By cost center | Aggregate cost across all workspaces sharing that code |
| By model | Which models consume the most tokens, cost per model |
| By time | Daily/weekly/monthly trends |

Filters: date range, user, workspace, cost center, model, provider.

Export: CSV download for finance integration.

### Per-User Budget Limits (Optional)

- Admin can set a monthly token/cost budget per user
- When user reaches 80%: yellow warning banner
- When user reaches 100%: requests rejected with clear message
- Budget resets on configurable interval (monthly default)
- Admin override: can grant temporary increase

Schema:
```sql
-- New column on users
ALTER TABLE users ADD COLUMN monthly_budget_usd DECIMAL(10,2);
ALTER TABLE users ADD COLUMN budget_reset_day INT DEFAULT 1; -- day of month
```

---

## 9. Error Handling

### Toast Notifications

PatternFly `AlertGroup` with auto-dismiss for transient errors:

- **Red (danger):** "Context window exceeded", "Permission denied", "Sidecar unavailable"
- **Yellow (warning):** "Approaching context limit", "80% of monthly budget used"
- **Green (success):** "Document uploaded", "Workspace created", "Member added"

### Session Expiry

- When API returns 401 during an operation: show modal "Session expired — sign in again"
- Modal has "Sign in" button → redirects to `/api/v1/auth/login`
- Draft message preserved in localStorage so user doesn't lose work

### Graceful Degradation

- Sidecar down: chat shows banner "AI models unavailable" but all other features work
- SpiceDB down: fall back to owner-only access (Phase 1 behavior), log warning
- Vault down: fall back to encrypted DB for secrets

---

## 10. User Stories Added

### Message Management ✅ VERIFIED
- **US-2.7:** ✅ Alice deletes a single message from a conversation
- **US-2.8:** ✅ Alice selects and deletes multiple messages
- **US-2.9:** ✅ Alice sees context usage indicator (tokens used / limit)
- **US-2.10:** ✅ Context indicator turns yellow at 80%, red at 95%
- **US-2.11:** Partial — long messages collapsible (Show more/less); thinking blocks not yet distinct
- **US-2.12:** ✅ Deleted messages are soft-deleted; admin sees them in audit
- **US-2.13:** ✅ Alice inserts a message with ALT+Enter without triggering AI response
- **US-2.14:** ✅ Alice inserts an assistant/system message for few-shot examples

### Chat Power Features — Partially Implemented
- **US-2.15:** Alice types `/` to invoke a slash command prompt template — Not started
- **US-2.16:** ✅ Alice types `#` to attach a document to the current message
- **US-2.17:** ✅ Small attached files inject as full context; large files use RAG
- **US-2.18:** ✅ Alice switches models mid-conversation (per-conversation model picker)
- **US-2.19:** ✅ Alice forks a conversation from a specific message

### Cost Management
- **US-6.9:** Admin sets cost-per-token rates when configuring a model
- **US-6.10:** Admin views usage analytics by user, workspace, cost center, model
- **US-6.11:** Admin exports usage data as CSV for finance
- **US-6.12:** Admin sets monthly budget per user; user sees warnings at 80%
- **US-6.13:** Workspace owner assigns a cost center to a workspace

### Sharing & Export
- **US-2.20:** Alice shares a conversation via a read-only link (recipient sees thread without auth, or with auth depending on workspace visibility)
- **US-2.21:** Alice shares a single message via link (deep-link to specific message in thread)
- **US-2.22:** Alice downloads a conversation as Markdown, JSON, or PDF
- **US-2.23:** Alice copies a message to clipboard with rich formatting (MIME-aware: HTML for rich paste, plain text fallback)
- **US-2.24:** Alice copies an entire thread to clipboard with role labels and formatting

### Model Switching & Regeneration
- **US-2.25:** Alice switches the model mid-conversation via the model picker; subsequent messages use the new model
- **US-2.26:** Alice regenerates the last AI response with a different model ("Retry with..." dropdown on AI messages)
- **US-2.27:** Alice regenerates the last AI response with the same model (simple "Retry" button)
- **US-2.28:** Alice sees which model generated each AI response (model badge on each message)

### Feedback & Moderation
- **US-2.29:** Alice votes an AI response up (thumbs up) to signal quality
- **US-2.30:** Alice votes an AI response down with a category (inaccurate, harmful, unhelpful, off-topic) and optional text feedback
- **US-2.31:** Alice flags an AI response for moderation review (reports to admin queue)
- **US-2.32:** Admin reviews flagged responses in a moderation queue with context (full thread, reporter, model, timestamp)
- **US-2.33:** Admin resolves flagged items (dismiss, acknowledge, escalate) with notes

### Saved Queries & Shortcuts
- **US-2.34:** Alice saves a message as a prompt template shortcut (prefills the chat input)
- **US-2.35:** Alice pins frequently-used queries to a "Saved" section in the sidebar
- **US-2.36:** Alice accesses saved queries via `/saved` slash command or sidebar

### Provider Management ✅ VERIFIED (playwright-cli E2E)
- **US-6.14:** ✅ Admin creates a provider via the 4-step wizard
- **US-6.15:** ✅ Admin tests provider connection and discovers available models
- **US-6.16:** ✅ Admin enables specific models with per-model context limits
- **US-6.17:** ✅ Admin refreshes model list on existing provider
- **US-6.18:** ✅ Admin configures vLLM with OAuth2/OIDC auth
- **US-6.19:** ✅ Admin configures VertexAI with service account JSON upload

---

## Summary of Schema Changes

| Table | Change | Status |
|-------|--------|--------|
| `provider_models` | **New table** — model allowlist with per-model context limits and cost rates | ✅ Migration 000013 |
| `model_providers` | Add `default_max_context_tokens`, `encrypted_credentials`, `auth_method` columns | ✅ Migration 000013 |
| `messages` | Add `deleted_at` column for soft-delete | ✅ Migration 000014 |
| `workspaces` | Add `updated_at` column | ✅ Migration 000015 |
| `message_attachments` | **New table** — file attachments linked to messages with MIME category, extracted content, Full/RAG mode | ✅ Migration 000016 |
| `messages` | Add `model_id` per-message (already exists) | ✅ Exists |
| `token_usage` | **New table** — per-request token accounting with cost center | Not started |
| `workspaces` | Add `cost_center` column | Not started |
| `users` | Add `default_cost_center`, `monthly_budget_usd`, `budget_reset_day` columns | Not started |
| `message_votes` | **New table** — user votes (up/down + category) per message | Not started |
| `message_flags` | **New table** — moderation flags with status, reporter, notes | Not started |
| `shared_links` | **New table** — conversation/message share tokens with expiry | Not started |
| `saved_queries` | **New table** — user-saved message templates/shortcuts | Not started |

## URI Namespace Reservations

| Path | Purpose | Status |
|------|---------|--------|
| `/api/v1/*` | Authenticated API endpoints | Active |
| `/public/uploads/*` | Uploaded file serving (images, documents) — no auth required | ✅ Active |
| `/public/conversations/*` | Shared conversation links (US-2.20, US-2.21) — no auth required | Reserved |
| `/healthz` | Health check | Active |
| `/metrics` | Prometheus metrics | Active |

**`/public` convention:** Any content served under `/public` is intentionally accessible without authentication. This makes security audits trivial — grep for `/public` to find all unauthenticated surface area. `/public/uploads/` serves files from `data/uploads/` (configurable via `CHATPLATFORM_UPLOAD_DIR`). Registered before the `/*` SPA wildcard in chi router to avoid the catch-all swallowing it.

## What We're NOT Building (YAGNI)

- Skills / Functions / Pipelines (Open WebUI bloat)
- Code interpreter
- Arena / ELO evaluation
- Notes workspace
- SCIM provisioning (Keycloak handles this)
- Channels with @model (interesting but premature)
- Prompt approval workflows
- Multi-language i18n
