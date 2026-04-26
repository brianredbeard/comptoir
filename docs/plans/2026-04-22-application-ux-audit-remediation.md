# Application UX Audit Remediation Plan

Created: 2026-04-22
Status: VERIFIED
Audience: Product, Design, Frontend, Backend, QA
Priority Order: New users first, then power users, then admins

## Summary

This plan documents the current application-wide UX problems in `chatplatform` and organizes them into a remediation sequence designed to reduce regressions while enabling a stronger workflow redesign.

The current product has three systemic issues:

1. Core user journeys are fragmented across screens and control regions.
2. Several features are presented as if they are fully user-ready when their UX is incomplete, misleading, or fragile.
3. Interaction complexity has outpaced both information architecture and regression coverage.

The biggest near-term risk is not visual inconsistency alone. It is the combination of:

- misleading or low-confidence workflows
- hidden or weak affordances
- interaction-heavy UI with thin test protection

This plan should be treated as a redesign guardrail, not just a polish backlog.

## Goals

1. Make first-use chat setup understandable without prior product knowledge.
2. Make conversation history browsing and cleanup reliable, readable, and fast.
3. Make documents and RAG behavior understandable and trustworthy.
4. Reorganize non-chat pages around user jobs rather than raw controls.
5. Reduce UX regressions by defining explicit acceptance criteria and test guardrails per workstream.

## Non-Goals

1. Replacing PatternFly as the design system.
2. Rewriting the entire routing architecture in the first pass.
3. Solving every admin information architecture problem before fixing the core chat journey.
4. Expanding product scope beyond current platform capabilities.

## Audit Inputs

This plan is based on:

- static review of current frontend and backend implementation
- recent UI screenshots from the running application
- direct user feedback about unintuitive chat, sidebar, prompt, tooltip, and cleanup flows

## Priority Model

### Tier 1: New User Success

Focus on:

- starting a new chat
- understanding prompts, workspaces, and help
- understanding what documents do and whether they are usable

### Tier 2: Power User Efficiency

Focus on:

- finding, filtering, and cleaning up past conversations
- reducing repetitive operations
- making dense interfaces easier to scan and trust

### Tier 3: Admin Clarity

Focus on:

- reducing tab sprawl
- grouping high-risk and high-frequency tasks
- making advanced controls easier to interpret

## Problem Inventory

## 1. Chat Entry Flow

### Problem 1.1

Severity: High

New chat setup is split across disconnected surfaces.

Current behavior:

- the sidebar `New Chat` button creates or starts the main action path
- prompt selection lives in the empty-state center panel
- model and other setup controls move depending on whether a conversation is active

User impact:

- new users do not know where to configure a chat before starting
- the most obvious action and the most important setup controls are separated
- setup state feels unstable

Remediation direction:

- unify chat setup into a single obvious "new chat setup" region
- keep model, prompt, workspace, and contextual help together
- ensure the same setup pattern exists before and immediately after chat creation

Regression guardrails:

- creating a new chat must not hide prompt selection unexpectedly
- selected model and selected prompt must remain visible at chat creation time
- empty-state and active-state setup affordances must be behaviorally consistent

## 2. Help and Learnability

### Problem 2.1

Severity: High

Help affordances are too subtle and too low-confidence.

Current behavior:

- help icons are small, low-emphasis question marks
- they do not read clearly as reliable interactive controls
- the product currently depends on users discovering them anyway

User impact:

- new users assume the help control is decorative or broken
- hover and click behavior feels unreliable
- important product concepts remain unexplained at the point of use

Remediation direction:

- replace low-confidence icon-only help triggers with stronger inline help patterns
- pair contextual help with short labels where needed
- add an explicit intro or guided entry screen that users can reopen later

Regression guardrails:

- help controls must have visible hover and focus states
- help content must be reachable by both mouse and keyboard
- first-use guidance must be discoverable without relying on tiny icons

## 3. Documents and RAG Trustworthiness

### Problem 3.1

Severity: High

The product language around document use overstates the reliability of the current user flow.

Current behavior:

- documents can be uploaded and listed
- workspace-level RAG retrieval is wired on message send when a workspace has documents
- the UI also suggests users can type `#` and select documents "to attach them for RAG context"

Risk:

- the `#` document selection flow currently models selected workspace documents like attachments
- message send validates attachment IDs against actual conversation attachments
- this creates a high risk that the user-facing story and the technical behavior are not aligned

User impact:

- users cannot confidently know whether selecting a document actually affects the message
- feature trust degrades quickly when "attached" does not mean what users think it means

Remediation direction:

- decide on one honest model:
- either workspace documents are ambient workspace context
- or selected documents are an explicit scoped context source
- the UI, help text, API behavior, and send semantics must all match that choice

Regression guardrails:

- document selection must produce a verifiable effect on the sent message path
- the selected state must survive through send
- docs marked unavailable or not-ready must be clearly blocked from use
- user-facing language must match the actual retrieval model

### Problem 3.2

Severity: High

Document ingestion dependencies are opaque.

Current behavior:

- uploads create pending documents
- ingestion only advances when the RAG client is present
- the Documents page does not clearly explain missing backend capability

User impact:

- users can interpret environment misconfiguration as product breakage
- "pending" can become a silent dead end

Remediation direction:

- expose document system health and availability in the Documents workflow
- distinguish pending, processing, ready, and unavailable states clearly
- add clear failure messaging and retry guidance

Regression guardrails:

- users must always be able to tell whether the system can process documents
- broken ingestion must produce a visible explanatory state

## 4. Conversation History and Cleanup

### Problem 4.1

Severity: High

Conversation history management is still too hard for repeated use.

Current behavior:

- search, filters, selection mode, row actions, saved shortcuts, and workspace grouping all live in one narrow sidebar
- row actions are still dense and easy to miss
- similar untitled conversations remain difficult to distinguish

User impact:

- cleaning up old content is still too manual
- scanning the list remains cognitively expensive
- selection mode feels layered onto browsing rather than designed as a separate task mode

Remediation direction:

- redesign the sidebar as two distinct modes:
- browse mode for fast navigation
- manage mode for cleanup and bulk actions
- strengthen row metadata, previews, and action clarity

Regression guardrails:

- selection mode must not reduce browse clarity
- rows must remain clearly selectable and clearly activatable
- bulk operations must be visibly scoped and reversible or strongly confirmed

### Problem 4.2

Severity: High

Bulk delete is not truly implemented as a batch user workflow.

Current behavior:

- the UI exposes selection mode and multi-delete
- the frontend delete confirmation currently loops single-item deletes instead of using the available batch API

User impact:

- slower operations
- higher failure surface
- backend improvements do not materially improve the shipped experience

Remediation direction:

- use the batch delete endpoint for selected conversation deletion
- align UI copy, loading states, and success/failure handling with batch semantics

Regression guardrails:

- batch delete must be all-visible from the user point of view
- partial failures must be surfaced clearly
- the post-delete sidebar state must remain coherent

## 5. Prompt Authoring and Use

### Problem 5.1

Severity: Medium

Prompt selection and prompt management are disconnected from the chat workflow.

Current behavior:

- prompt templates are managed on a separate page
- prompt selection during chat setup is weakly integrated
- prompt versioning is present but surfaced in a dense table-first interface

User impact:

- new users do not understand how prompts relate to chat setup
- power users pay a high scanning cost to manage prompts

Remediation direction:

- connect prompt selection directly to chat creation
- make prompt choice part of the setup model, not a side control
- reframe the prompts page around create, test, enable, and version history tasks

Regression guardrails:

- prompt selection must be visible from the primary new-chat flow
- version ordering must be explicit and deterministic
- enabling or editing a prompt must not require interpreting a dense table first

## 6. Documents Page Workflow

### Problem 6.1

Severity: Medium

The Documents page exposes controls before user intent is clear.

Current behavior:

- users must infer that a workspace is required
- upload and status controls appear before the page clearly explains use and readiness

User impact:

- the page feels like an operations view, not a usable document workflow
- new users do not know what success looks like

Remediation direction:

- reframe the page around a three-step job:
- choose workspace
- upload document
- confirm readiness and how it will be used in chat

Regression guardrails:

- users must see what workspace is active
- users must see what document states mean
- users must see how ready documents become usable

## 7. Tokens Page Workflow

### Problem 7.1

Severity: Low

The Tokens page is functional but operationally rough.

Current behavior:

- scope selection is plain checkboxes
- revoke is immediate
- guidance is present but lightweight

User impact:

- users get limited support for least-privilege decisions
- destructive actions feel under-explained

Remediation direction:

- improve scope explanations
- add stronger contextual guidance and confirmation for revoke
- make token creation and one-time display more explicit

Regression guardrails:

- token value must still be clearly copyable once and only once
- revoke must be intentional and understandable

## 8. Admin Information Architecture

### Problem 8.1

Severity: Medium

Admin is still a flat tab bucket rather than a task-organized control surface.

Current behavior:

- many unrelated admin areas are represented as peer tabs
- usage frequency and risk are not reflected in structure

User impact:

- scanning cost is too high
- infrequent admins have weak orientation
- high-risk actions are not clearly separated from reference views

Remediation direction:

- reorganize admin around task groups
- use sectioned navigation or grouped tabs
- prioritize common tasks and isolate advanced or destructive workflows

Regression guardrails:

- existing admin capabilities must remain reachable
- deep sections must be easier, not harder, to locate
- admin navigation changes must be documented in-product

## 9. Systemic Design and Reliability Issues

### Problem 9.1

Severity: High

Error handling is inconsistent across frontend APIs.

Current behavior:

- several API wrappers call `fetch(...).then(r => r.json())` without checking `r.ok`

User impact:

- failures can surface as silent or malformed success paths
- product trust suffers because users cannot tell what failed

Remediation direction:

- standardize API error handling
- ensure user-visible flows receive explicit success, warning, and failure states

Regression guardrails:

- any redesigned workflow must include error-state design
- API helpers should not silently treat error payloads as success payloads

### Problem 9.2

Severity: Medium

UI complexity is outpacing test coverage.

Current behavior:

- interaction-heavy surfaces are still lightly tested
- recent features have relied on manual or ad hoc verification claims

User impact:

- regressions are likely during redesign
- confidence in change safety is lower than it should be

Remediation direction:

- pair each workstream with contract-level UI tests
- add browser-level coverage for critical interaction journeys

Regression guardrails:

- every reworked workflow needs at least one interaction-level test path
- high-risk user flows need browser coverage, not only smoke tests

## Redesign Guardrails

These rules apply across all workstreams:

1. Keep PatternFly as the design system baseline.
2. Prefer workflow-oriented restructuring over cosmetic patching.
3. Do not present a feature as complete if system dependency or backend behavior is conditional.
4. Do not use help text to paper over broken or ambiguous interaction models.
5. Do not merge browse mode and manage mode if the result reduces clarity.
6. Use one honest mental model per feature.

## Delivery Sequence

## Phase 0: Safety and Truthfulness

1. Fix misleading or broken RAG/document selection semantics.
2. Standardize frontend API error handling across all API client modules (`api/*.ts`). This is a first pass targeting the `requestJson`/`requestVoid`/`requestForm` family — it does not claim to cover every fetch call in the codebase, but establishes the pattern and fixes the known-broken paths.
3. Add visibility for document ingestion availability and failure states.

## Phase 1: New User Chat Success

1. Unify new-chat setup.
2. Strengthen help and onboarding.
3. Make prompt selection part of the primary chat entry workflow.

## Phase 2: Power User History Management

1. Redesign conversation history into browse and manage modes.
2. Use real batch operations.
3. Improve row identity, previews, and cleanup flows.

## Phase 3: Supporting Workflows

1. Rework Documents page around the actual user job.
2. Rework Prompts page around create-test-enable-version tasks.
3. Improve Tokens page clarity and confirmations.

## Phase 4: Admin Restructure

1. Group admin by task families.
2. Separate frequent, advanced, and high-risk actions more clearly.

## Test and Regression Matrix

Each phase should define explicit tests for:

1. happy path
2. empty state
3. loading state
4. error state
5. destructive action flow
6. keyboard accessibility
7. responsive layout behavior

### Environment Prerequisites for Browser-Level Tests

Browser-level coverage requires the following environment to be running and accessible:

1. **PostgreSQL** — chatplatform database with migrations applied
2. **Keycloak** — OAuth provider with test realm and test users (alice/alice, bob/bob, admin/admin)
3. **SpiceDB** — authorization service with chatplatform schema loaded
4. **Go backend** — `chatplatform-server` built and running on `:8080`, loading `.env.dev`
5. **RAG sidecar** (optional) — Python AI sidecar on `:50052` for document ingestion tests. Without it, document upload tests verify the "unavailable" state path only.
6. **Vite dev server** — frontend on `:5173` with API proxy to `:8080` for testing uncommitted UI changes

Test users authenticate via Keycloak OAuth. The Vite proxy forwards `/api/*` to the backend but does NOT proxy `/readyz` — health check tests must hit `:8080` directly or accept the "unknown" state through the dev server.

### Minimum Required Browser-Level Coverage

1. start a new chat with model and prompt selection
2. search and manage past conversations
3. upload a document and observe readiness state
4. use a document or document-scoped context in chat
5. create and apply a prompt template
6. perform at least one primary admin task in each grouped admin area

## Definition of Success

This remediation effort is successful when:

1. a new user can start a configured chat without guessing where prompt selection lives
2. a user can tell whether document/RAG functionality is available and what a selected document does
3. a power user can clean up many conversations without repetitive menu-driven friction
4. a user can trust help affordances to explain features at the point of need
5. non-chat pages guide the user through the job they came to do
6. redesign work ships with interaction-level regression coverage

## Phase Status

| Phase | Status | Plan |
|-------|--------|------|
| Phase 0: Safety and Truthfulness | VERIFIED | `2026-04-22-ux-audit-phase0-safety-truthfulness.md` |
| Phase 1: New User Chat Success | VERIFIED | `2026-04-22-new-user-chat-success.md` |
| Phase 2: Power User History Management | VERIFIED | `2026-04-22-power-user-history-management.md` |
| Phase 3: Supporting Workflows | VERIFIED | `2026-04-22-supporting-workflows.md` |
| Phase 4: Admin Restructure | VERIFIED | `2026-04-23-admin-restructure.md` |
