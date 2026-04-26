# Modularization Candidates

Date: 2026-04-25
Status: DRAFT

This document identifies components of the chatplatform codebase that are
candidates for extraction into standalone libraries or for internal
modularization to reduce coupling and manage growth.

Candidates are grouped into three tiers based on readiness and extraction
strategy.

---

## Tier 1 — Extract to standalone library (low effort, high reuse)

These packages are already near-library quality. Clean interfaces, minimal
internal coupling, broadly reusable outside this project.

### 1. rebac-go

**Target:** `internal/rebac`

**What it is:** A Go wrapper around Authzed/SpiceDB exposing a compact `Checker`
interface for permission checks, resource lookups, subject lookups, relationship
writes, and reads.

**Current state:** Already close to library quality. The public surface is clean,
the client encapsulates gRPC/Authzed details, and the package has focused tests.
The rest of the app depends on the `Checker` interface, not the client internals.

**Decoupling needed:** Very little. The main hard coupling is metrics naming in
`internal/rebac/client.go`, where counters and histograms are published under
`chatplatform_*`. Make the metric namespace injectable or optional. Separate pure
request/response types from any app-specific naming conventions.

**Stats:** 3 files, 369 LOC. 12 consumers via the `Checker` interface.

**Value:** High. Strongest candidate for first extraction. Any Go service using
Zanzibar-style permissions could reuse it directly.

### 2. audit-go

**Target:** `internal/audit`

**What it is:** Async, buffered audit logging with OpenTelemetry trace
correlation, Prometheus metrics, and a Postgres store. Generic fire-and-forget
event recording with configurable buffer size and a background writer.

**Current state:** Zero inbound dependencies on other `internal/` packages. Pure
infrastructure concern with its own types, middleware, store, and tests.

**Decoupling needed:** Minimal. Metric names use `chatplatform_audit_*` — make
the namespace injectable. The `Store` assumes Postgres via pgx — consider making
the storage backend pluggable (interface) or documenting the Postgres assumption
as a feature. The `Event` type and middleware are already generic.

**Stats:** 4 files, 400 LOC.

**Value:** High. Natural phase-1 companion to `rebac-go`. Any Go service needing
an audit trail could use it. The async channel-based design with OTel
correlation is the differentiator over ad-hoc slog calls.

### 3. openaicompat-go

**Target:** `internal/openaicompat`

**What it is:** An HTTP compatibility layer that exposes OpenAI-style
`/v1/chat/completions` and `/v1/models` endpoints and translates requests into
`any-llm-go` provider calls, including streaming SSE behavior.

**Current state:** Already mostly adapter-shaped. Depends on small interfaces
(`ProviderGetter`, `UsageRecorder`, `ModelLister`) and has clear request
translation responsibilities. Looks more like an embeddable transport adapter
than application business logic.

**Decoupling needed:** The main coupling is to `internal/auth` for extracting the
current user from request context, and to `internal/chat` for model listing.
Those should become generic interfaces or caller-supplied context resolvers. The
budgeting and pricing hooks are good extension points but should be optional
middleware-style concerns rather than assumed platform behavior.

**Stats:** 3 files, 501 LOC.

**Value:** High. Exposing a standard OpenAI-compatible facade over heterogeneous
providers is broadly reusable. High demand in the ecosystem.

---

## Tier 2 — Extract to standalone library (medium effort, high value)

These packages have strong reuse potential but require meaningful interface
extraction or internal restructuring before they can stand alone.

### 4. mcp-react-loop

**Target:** `internal/mcp/tool_loop.go` (and supporting types)

**What it is:** A streaming ReAct/tool loop executor for LLM tool calling over
MCP, including fragmented tool-call assembly, iteration caps, token accounting,
and SSE event emission.

**Current state:** Technically rich and already structured around interfaces
(`SSEWriter`, `ToolLoopSessionFactory`, `AuditLogger`). The core loop solves a
real integration problem — assembling streamed tool calls, executing them via
MCP sessions, and feeding results back — rather than a chatplatform-specific one.

**Decoupling needed:** The biggest coupling is to `internal/auth`,
`internal/rebac`, and `internal/mcpctrl`. Subject derivation and authorization
should move behind callbacks or middleware hooks. `ToolRouting` should become a
library-owned contract rather than reuse `mcpctrl` types directly.

**Note:** This is a surgical extraction of the execution loop only. The MCP
session factory, proxy, and server lifecycle management in `mcpctrl` are more
platform-specific and stay in the main repo.

**Stats:** Core loop is ~300 LOC within a 655 LOC package.

**Value:** High. One of the more differentiated assets in the repo. If MCP usage
grows, a robust Go execution loop for streamed tool calling is valuable on its
own.

### 5. llm-provider-registry

**Target:** `internal/platform/llm/registry.go`

**What it is:** A lazy-loading provider registry and cache for `any-llm-go`
providers, with credentials sourced from Vault or encrypted database state.

**Current state:** Coherent and focused, but infrastructure-bound. Assumes
Postgres-backed provider config and folds together provider discovery, secret
retrieval, and provider instantiation.

**Decoupling needed:** Replace direct `pgxpool` access with a
`ProviderConfigStore` interface. Split secret resolution from provider
construction. Treat cache invalidation and model resolution as separate concerns.

**Stats:** 1 production file, ~200 LOC (plus streaming helper).

**Value:** Medium-high. Multiple consumers in this codebase already
(`chat`, `openaicompat`, `agents`). A common provider bootstrap layer becomes
more valuable as those consumers continue to diverge.

### 6. llm-usage-go

**Target:** `internal/usage`

**What it is:** Token usage tracking, chargeback metadata resolution, budget
enforcement, and pricing validation. A metering/billing domain for LLM
consumption.

**Current state:** Coherent domain with its own store, types, and business rules
(budgets, overrides, cost-center attribution). Depends on `admin`, `audit`, and
`auth` through narrow read interfaces.

**Decoupling needed:** Extract the admin and auth dependencies into interfaces
(`PricingReader`, `BudgetReader`, `PrincipalResolver`). The audit dependency is
optional — make it a hook. The Postgres store is the core; keep it but behind an
interface if multi-backend support is needed.

**Stats:** 3 files, 1,039 LOC.

**Value:** Medium-high. LLM metering is a universal concern for any platform
proxying LLM calls. Budget enforcement and chargeback attribution are the
differentiators. Deserves its own extraction rather than being folded into
`openaicompat` as optional middleware.

### 7. chatplatform-web-sdk

**Target:** `web/src/api/` and `web/src/api/interfaces.ts`

**What it is:** The frontend's typed API client layer covering admin, agents,
prompts, usage, workspaces, documents, attachments, SSE streaming, and token
management.

**Current state:** Already acting like an SDK boundary. The most-imported
internal module (`api/client` has 22 inbound imports). The SSE streaming client,
typed API functions, and error handling form a complete client layer.

**Decoupling needed:** Consolidate auth handling, error mapping, SSE parsing, and
endpoint typing into a first-class client package. Keep React hooks and page
concerns out of it. The `interfaces.ts` types need to be the canonical shared
contract.

**Stats:** 22 files, 1,984 LOC.

**Value:** Medium-high. If a second frontend, CLI webview, or browser extension
is built, this pays off immediately. Even without that, formalizing the boundary
prevents UI state logic from leaking into transport code.

---

## Tier 3 — Internal modularization (not yet library candidates)

These packages need internal restructuring to manage complexity. They are not
ready for standalone extraction but will benefit from clearer internal
boundaries. Modularizing them reduces coupling and makes future extraction
possible.

### 8. agents-runtime

**Target:** `internal/agents`

**What it is:** A workspace automation subsystem covering blueprints, installs,
interfaces, runs, schedules, execution engine, worker pool, and A2A discovery.

**Current state:** Effectively a sub-platform (4,961 LOC, 19 files) with its own
storage model, execution engine, scheduling, routing, and HTTP API. The
`StoreInterface` in `handler.go` is too broad and mixes multiple subdomains.

**Modularization approach:** Split internally into narrower packages: blueprints,
interfaces, runs, schedules, and engine. Each gets its own store interface. After
that split, the execution engine and scheduler could become a reusable library,
while the HTTP/admin/workspace surface stays app-specific.

**Value:** High internal value. Best candidate for reducing monolith complexity.
Low immediate external-library readiness.

### 9. chat-core

**Target:** `internal/chat`

**What it is:** Core chat logic for conversations, messages, attachments, image
handling, RAG attachment flow, MCP tool integration, and streaming responses.

**Current state:** Carrying too many responsibilities. `message_handler.go`
combines request validation, authorization, attachment validation, document
scoping, provider dispatch, usage checks, and streaming orchestration. Modular in
filename only; behavior is still concentrated.

**Modularization approach:** Split into internal services along natural seams:
conversation service, message send pipeline, attachment service, document context
service, and streaming orchestration. The HTTP handlers should become thin
adapters over those services.

**Stats:** 17 files, 3,509 LOC.

**Value:** Very high internal value. This is where modularization will pay down
the most future complexity.

### 10. auth-core

**Target:** `internal/auth` plus `internal/authz`

**What it is:** Authentication, session management, PAT handling, OIDC
integration, group sync, and lightweight authorization helpers.

**Current state:** Contains reusable primitives (context principal handling,
middleware, PAT logic) mixed with deployment-specific providers (local auth,
OIDC/Keycloak). Consumers would inherit too much they don't want.

**Modularization approach:** Separate protocol-agnostic auth primitives from
deployment-specific providers. Likely split: `principal` (context propagation),
`sessions`, `pat`, `oidc`, `local-auth`, and `authz-helpers`.

**Stats:** 19 + 1 files, 2,027 + 97 LOC.

**Value:** Medium-high. Good internal modularization target. Possible future
shared library for other Go services in the same product family.

---

## Explicitly not on this list

### runtime-kit (`internal/platform/runtime` + `internal/platform/config`)

Dropped. Tightly framed around chatplatform's exact deployment modes. The
provider-selection pattern is reusable but the concrete implementation is not.
Revisit only if multiple binaries or sibling services become real.

### platform-api-types (`pkg/models` + `pkg/api`)

Kept in-repo. At 4 files and 580 LOC, the coordination overhead of a separate
repo exceeds the benefit. If the system splits into multiple deployable services,
consider an internal split into `apierrors` and `apitypes`. Do not let `pkg/`
become a dumping ground — keep it narrowly scoped to wire contracts and shared
DTOs.

---

## Suggested sequencing

| Phase | Candidates | Effort | Notes |
|-------|-----------|--------|-------|
| **1** | rebac-go, audit-go | Low | Prove the extraction pattern. Both are near-zero coupling. |
| **2** | openaicompat-go | Low | High ecosystem demand. Small surface area. |
| **3** | mcp-react-loop, llm-provider-registry | Medium | Interface extraction needed. High differentiation value. |
| **4** | llm-usage-go, chatplatform-web-sdk | Medium | Metering is universal; SDK enables new consumers. |
| **5** | agents-runtime (internal split) | High | Split internally first. Extract engine/scheduler later. |
| **6** | chat-core, auth-core (internal splits) | High | Ongoing complexity management. Not extraction targets yet. |
