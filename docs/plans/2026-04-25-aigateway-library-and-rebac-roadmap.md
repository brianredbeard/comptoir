# AI Gateway Library And ReBAC Roadmap

**Status:** Future consideration
**Date:** 2026-04-25
**Type:** Architecture / modularization / authorization

## Gateway Requirements Ledger

This section is the stable requirements ledger for the AI gateway effort.

Every implementation-phase plan in this track must:

- copy forward all relevant requirement IDs from this ledger
- mark each requirement as implemented, partially implemented, or deferred
- identify the destination phase for every deferred requirement

This is the primary mechanism for preventing stakeholder requirements from being lost as plans are narrowed phase by phase.

| ID | Requirement | Status In Roadmap | Primary Destination |
|----|-------------|-------------------|---------------------|
| `AGW-R1` | Preserve current `POST /openai/v1/chat/completions` behavior during extraction | Required | Phase 1 |
| `AGW-R2` | Preserve current `GET /openai/v1/models` behavior during extraction | Required | Phase 1 |
| `AGW-R3` | Extract reusable OpenAI protocol primitives into a gateway library package | Required | Phase 1 |
| `AGW-R4` | Introduce a runtime façade so handlers stop owning gateway execution flow | Deferred | Phase 2 |
| `AGW-R5` | Make ReBAC the gateway authorization spine | Deferred | Phase 3 |
| `AGW-R6` | Support discrete permissions on models, providers, deployments, tools, budgets, and gateway surfaces | Deferred | Phase 3 |
| `AGW-R7` | Keep `any-llm-go` as the execution substrate rather than reimplementing provider integrations | Required | Cross-phase |
| `AGW-R8` | Build a richer model catalog with aliases, offerings, and capability metadata | Deferred | Phase 5 |
| `AGW-R9` | Add `/openai/v1/responses` on top of the shared gateway kernel | Deferred | Phase 6 |
| `AGW-R10` | Add health-aware, fallback-aware, deployment-aware routing | Deferred | Phase 7 |
| `AGW-R11` | Add operational routing metadata such as retries, fallbacks, and routed-provider headers | Deferred | Phase 7 |
| `AGW-R12` | Keep package boundaries and file organization optimized for AI-assisted development | Required | Cross-phase |
| `AGW-R13` | Ensure phased plans do not silently drop details as work is deferred | Required | Cross-phase |

## Traceability Rules

The following rules apply to every related gateway design and implementation plan:

1. Every plan must include a `Requirements Carried Forward` section.
2. Every `Out of Scope` or `Deferred` item must reference one or more `AGW-R*` IDs.
3. Every deferred requirement must name the phase or document that picks it up next.
4. A requirement may be marked partial, but partial completion must state exactly what is and is not delivered.
5. If a requirement is intentionally changed, the roadmap must be updated first and downstream plans must reference that change explicitly.

## Problem Statement

The current OpenAI-compatible endpoint is implemented as an application-local feature in:

- [`internal/openaicompat/handler.go`](/Users/bharrington/Projects/redhat/chatui/chatplatform/internal/openaicompat/handler.go)
- [`internal/openaicompat/routes.go`](/Users/bharrington/Projects/redhat/chatui/chatplatform/internal/openaicompat/routes.go)
- [`internal/platform/llm/registry.go`](/Users/bharrington/Projects/redhat/chatui/chatplatform/internal/platform/llm/registry.go)

That implementation is a useful starting point, but it currently mixes several concerns:

- OpenAI protocol compatibility
- provider execution
- pricing and budget enforcement
- auth and PAT scope gates
- request validation
- usage recording
- model resolution

This is acceptable for one endpoint, but it will not scale cleanly as the system adds:

- `/responses`
- richer model catalog APIs
- fallback and health-aware routing
- service-account-oriented integrations
- finer-grained policy and budget enforcement
- reusable gateway functionality outside the current HTTP surface

The current design also leaves an architectural gap between application authorization and gateway behavior. ReBAC exists today for app resources, but gateway policy is still too coarse if the platform is expected to expose a forward-facing, multi-tenant AI gateway.

## Goal

Design a reusable internal Go library that becomes the gateway kernel for chatplatform, while keeping:

1. `any-llm-go` as the underlying provider execution abstraction.
2. ReBAC as the authorization spine for discrete control over models, tools, providers, budgets, and gateway surfaces.
3. The codebase optimized for incremental, AI-assisted development rather than centralized, accretive gateway code.

## High-Level Recommendation

Introduce a library-first gateway architecture with three explicit layers:

1. **Execution substrate:** `any-llm-go`
2. **Gateway kernel:** new internal reusable Go library in this repo
3. **Product adapters:** chatplatform-specific auth, persistence, budgets, audit, admin, and HTTP mounting

This is intentionally different from building a large monolithic proxy package.

The key design principle is:

**Provider-specific request execution belongs in `any-llm-go`. Routing, policy, protocol compatibility, cataloging, and authorization belong in the gateway kernel. Product governance belongs in chatplatform adapters.**

## Relationship To `any-llm-go`

`any-llm-go` is the lower-level provider abstraction layer.

It already provides the normalized interfaces chatplatform uses today:

- provider construction for upstream systems
- normalized completion request/response types
- streaming interfaces
- provider-specific translation logic

The chatplatform code already uses this layering implicitly in [`internal/platform/llm/registry.go`](/Users/bharrington/Projects/redhat/chatui/chatplatform/internal/platform/llm/registry.go), where provider constructors like `openai.New()`, `anthropic.New()`, and `gemini.New()` are used to execute normalized requests.

The proposed gateway library should sit **above** `any-llm-go`, not replace or fork it.

### Recommended stack

`chatplatform product`
-> `chatplatform adapters`
-> `gateway library`
-> `any-llm-go`
-> upstream LLM providers

### Responsibilities by layer

#### `any-llm-go`

- upstream provider integrations
- provider-specific HTTP / SDK translation
- normalized completion / stream primitives
- provider-level capability surface

#### Gateway library

- OpenAI-compatible request normalization and rendering
- model alias resolution
- logical model and deployment routing
- health, retry, fallback, and cooldown behavior
- shared policy pipeline
- usage event generation
- protocol-level headers and observability signals

#### Chatplatform adapters

- PAT / OIDC / service-account principal resolution
- ReBAC-backed authorization
- workspace / user / provider / service-account budgets
- provider configuration persistence
- audit logging and governance
- admin APIs and UI

### Design constraint

The gateway library should not reimplement provider-specific transformations that already belong in `any-llm-go`, except where a hard compatibility gap upstream requires an adapter shim.

## Why LiteLLM Still Matters

LiteLLM is a useful reference point for gateway product lessons, but not as a structural template.

The most relevant lessons from `../litellm/` are:

- routing must be a first-class subsystem
- policy should be centralized into a reusable pre-call pipeline
- model discovery should be treated as an API product surface
- routing and fallback behavior should be observable by clients
- budgets should become multi-dimensional

The main caution from LiteLLM is architectural:

**avoid building a giant centralized proxy module that accumulates unrelated responsibilities.**

The Go implementation should preserve narrower packages and explicit seams.

## Proposed Gateway Library Structure

Create a new top-level library namespace, for example:

- `pkg/aigateway/core`
- `pkg/aigateway/protocol/openai`
- `pkg/aigateway/router`
- `pkg/aigateway/policy`
- `pkg/aigateway/catalog`
- `pkg/aigateway/runtime`
- `pkg/aigateway/telemetry`
- `pkg/aigateway/testing`

Then add product-specific adapters under:

- `internal/platform/aigateway/authadapter`
- `internal/platform/aigateway/budgetadapter`
- `internal/platform/aigateway/catalogadapter`
- `internal/platform/aigateway/provideradapter`
- `internal/platform/aigateway/auditadapter`
- `internal/platform/aigateway/http`

### Package responsibilities

#### `pkg/aigateway/core`

- request / response domain types
- canonical gateway errors
- model, deployment, provider, and usage event identifiers
- route decision objects

#### `pkg/aigateway/protocol/openai`

- OpenAI request decoding
- OpenAI error rendering
- JSON response rendering
- SSE streaming output
- `/v1/models` and future `/v1/models/{id}`
- future `/v1/responses`

#### `pkg/aigateway/router`

- logical model resolution
- candidate deployment selection
- routing policies
- health / fallback / cooldown orchestration

#### `pkg/aigateway/policy`

- ordered preflight and postflight policy pipeline
- authorization hooks
- pricing presence checks
- budget consumption checks
- rate limiting and guardrails

#### `pkg/aigateway/catalog`

- model metadata
- aliases
- capability flags
- parameter support
- deployment metadata and visibility

#### `pkg/aigateway/runtime`

- façade used by handlers and tests
- orchestration of policy -> routing -> execution -> accounting

#### `pkg/aigateway/telemetry`

- routing headers
- tracing attributes
- metrics events
- retry / fallback annotations

#### `pkg/aigateway/testing`

- fakes
- contract fixtures
- golden protocol outputs
- deterministic streaming harnesses

## ReBAC As The Authorization Spine

ReBAC should become the primary authorization model for gateway behavior, not merely an app-level check around workspace endpoints.

The existing building blocks already exist:

- [`internal/rebac/types.go`](/Users/bharrington/Projects/redhat/chatui/chatplatform/internal/rebac/types.go)
- [`internal/rebac/client.go`](/Users/bharrington/Projects/redhat/chatui/chatplatform/internal/rebac/client.go)
- [`internal/authz/authorize.go`](/Users/bharrington/Projects/redhat/chatui/chatplatform/internal/authz/authorize.go)

The gateway library should consume a generic authorization interface, while chatplatform implements it with the existing ReBAC checker.

### Core principle

Every meaningful gateway operation should be expressed as:

- subject
- resource
- permission
- optional PAT scope gate

This allows chatplatform to enforce discrete control over:

- which workspace a subject may use as a gateway context
- which models are visible and invocable
- which provider routes are available
- which MCP servers or tools may be invoked
- which prompts or documents may be referenced
- which budget container may be consumed
- which usage reports or analytics surfaces may be viewed

### Gateway resource types

Recommended ReBAC resource types:

- `workspace`
- `conversation`
- `document`
- `prompt`
- `mcp_server`
- `model`
- `model_deployment`
- `provider`
- `gateway_key`
- `budget`
- `usage_report`
- `guardrail`
- `agent`
- `gateway_endpoint`

Recommended subject types:

- `user`
- `service_account`

This aligns with the current principal mapping logic in [`internal/authz/authorize.go`](/Users/bharrington/Projects/redhat/chatui/chatplatform/internal/authz/authorize.go).

### Recommended gateway permissions

- `workspace#invoke_gateway`
- `workspace#manage_gateway_keys`
- `workspace#view_usage`
- `model#use`
- `model#view_metadata`
- `provider#use`
- `provider#manage`
- `model_deployment#use`
- `mcp_server#invoke`
- `mcp_server#admin`
- `document#read`
- `prompt#use`
- `guardrail#apply`
- `budget#consume`
- `budget#admin`
- `gateway_key#use`
- `gateway_key#revoke`
- `usage_report#view`

### PAT scopes vs ReBAC

PAT scopes remain useful, but only as coarse upper bounds.

Recommended split:

- PAT scope: answers whether the token may attempt a class of action
- ReBAC: answers whether the principal may perform the action on a specific resource

Example:

- PAT scope `chat:write`
- ReBAC `workspace:123#invoke_gateway@user:alice`

This follows the current pattern already used in [`internal/authz/authorize.go`](/Users/bharrington/Projects/redhat/chatui/chatplatform/internal/authz/authorize.go).

### How ReBAC shapes routing

ReBAC should influence deployment selection, not only request rejection.

Recommended routing flow:

1. Client requests logical model alias
2. Catalog resolves alias to logical model or offering candidates
3. Authorization filters candidates by `model#use`, `provider#use`, or `model_deployment#use`
4. Budget policy filters candidates further
5. Router selects from only authorized, healthy, budget-valid candidates

This avoids the anti-pattern of routing across all available deployments and discovering authorization failures too late.

## Model Catalog And Routing Direction

The current model listing path in [`internal/chat/model_lister_adapter.go`](/Users/bharrington/Projects/redhat/chatui/chatplatform/internal/chat/model_lister_adapter.go) is too thin for a gateway product.

The gateway catalog should become the source of truth for:

- public model aliases
- logical model families
- provider offerings / deployments
- capability flags
- parameter support
- pricing metadata
- visibility / authorization filters

This complements the separate model identity recommendation in:

- [`docs/plans/2026-04-25-model-namespacing-and-pricing-strategy.md`](/Users/bharrington/Projects/redhat/chatui/chatplatform/docs/plans/2026-04-25-model-namespacing-and-pricing-strategy.md)

The two efforts should be designed together.

## Endpoint Direction

The current OpenAI-compatible scope should be treated as phase one, not the final shape.

### Current

- `POST /openai/v1/chat/completions`
- `GET /openai/v1/models`

### Recommended next protocol steps

1. enrich `GET /openai/v1/models`
2. add `GET /openai/v1/models/{id}`
3. add routing metadata headers
4. add `POST /openai/v1/responses`
5. later consider embeddings, files, and realtime

The existing OpenAPI listing in [`internal/platform/openapi/spec.go`](/Users/bharrington/Projects/redhat/chatui/chatplatform/internal/platform/openapi/spec.go) should eventually be generated from the new gateway protocol package rather than maintained by hand.

## Design Rules To Keep The Codebase Friendly For AI-Assisted Development

The gateway library should be designed for small, local reasoning surfaces.

### Rules

1. Keep package responsibilities narrow and explicit.
2. Keep interfaces stable at system boundaries.
3. Avoid giant centralized handler or proxy files.
4. Prefer policy stages over branching endpoint logic.
5. Keep adapters thin and product-specific.
6. Keep normalized request / response / error types canonical and singular.
7. Use contract tests and golden protocol fixtures heavily.
8. Add short package-local README files describing purpose and invariants.
9. Encode invariants in tests instead of comments and tribal knowledge.
10. Keep generated assets and handwritten logic clearly separated.

### Boundary constraints

- `pkg/aigateway/core` must not import `internal/*`
- `pkg/aigateway/protocol/openai` must not know about Postgres, Vault, or SpiceDB
- `pkg/aigateway/router` must not depend on HTTP handlers
- `internal/platform/aigateway/*` owns DB, auth, audit, and ReBAC implementations
- HTTP handlers should only translate protocol <-> runtime calls

## Roadmap

### Phase 0: Capture and align

- Requirements focus:
  - `AGW-R7`
  - `AGW-R12`
  - `AGW-R13`
- Write this architecture plan
- Align model namespacing, routing, budget, and ReBAC vocabulary
- Decide final package names and boundaries before moving code

### Phase 1: Extract protocol primitives

- Requirements focus:
  - `AGW-R1`
  - `AGW-R2`
  - `AGW-R3`
  - `AGW-R7`
  - partial `AGW-R12`
  - `AGW-R13`
- Move OpenAI-compatible request / response / error shaping into `pkg/aigateway/protocol/openai`
- Preserve current behavior with contract tests
- Replace `internal/openaicompat` logic with thin adapters that call the new protocol package

### Phase 2: Introduce runtime façade

- Requirements focus:
  - `AGW-R4`
  - `AGW-R7`
  - partial `AGW-R12`
  - `AGW-R13`
- Create `pkg/aigateway/runtime`
- Move the current request flow out of [`internal/openaicompat/handler.go`](/Users/bharrington/Projects/redhat/chatui/chatplatform/internal/openaicompat/handler.go) into runtime orchestration
- Define interfaces for:
  - catalog
  - router
  - executor
  - usage recorder
  - authorizer
  - budget checker

### Phase 3: Add ReBAC-backed policy pipeline

- Requirements focus:
  - `AGW-R5`
  - `AGW-R6`
  - `AGW-R13`
- Introduce ordered preflight policy stages
- Implement chatplatform authorization adapter using existing `rebac.Checker`
- Add first-class checks for:
  - gateway invoke
  - model use
  - provider / deployment use
  - budget consume
- Keep PAT scope enforcement as an upper-bound gate

### Phase 4: Replace direct provider lookup with routing

- Requirements focus:
  - `AGW-R10` (initial slice)
  - `AGW-R13`
- Introduce logical model -> deployment routing
- Make the initial router simple and deterministic
- Filter candidates by authorization, health, and budget
- Remove the unsafe “first enabled provider” fallback behavior

### Phase 5: Build richer model catalog

- Requirements focus:
  - `AGW-R8`
  - `AGW-R10` (catalog support for routing)
  - `AGW-R13`
- Add logical model / offering / alias concepts
- Expand `/openai/v1/models`
- Add `/openai/v1/models/{id}`
- Surface capability and pricing metadata
- Integrate with namespacing and pricing work

### Phase 6: Expand protocol surface

- Requirements focus:
  - `AGW-R9`
  - `AGW-R13`
- Implement `/openai/v1/responses`
- Share the same runtime, policy, and routing layers
- Only add further endpoints once they use the shared kernel

### Phase 7: Operational hardening

- Requirements focus:
  - `AGW-R10`
  - `AGW-R11`
  - `AGW-R13`
- add retry / fallback / routed-provider headers
- add health and cooldown tracking
- add richer metrics and traces
- add integration tests for degraded upstream behavior

### Phase 8: Budget and governance expansion

- Requirements focus:
  - `AGW-R6`
  - `AGW-R13`
- workspace budgets
- service-account or integration key budgets
- provider / deployment budgets
- chargeback tags and visibility controls

## Proposed First Implementation Slice

If this work starts immediately, the recommended first slice is:

1. Extract OpenAI error and SSE rendering into `pkg/aigateway/protocol/openai`
2. Introduce `pkg/aigateway/runtime` with a minimal execution path
3. Add a chatplatform authorizer adapter backed by existing ReBAC interfaces
4. Convert current `chat/completions` endpoint to call runtime
5. Preserve behavior with existing tests plus golden protocol tests

This keeps risk controlled while creating the core seam needed for all later work.

## Requirements-To-Phase Summary

| Requirement | Phase Ownership |
|-------------|-----------------|
| `AGW-R1` | Phase 1 |
| `AGW-R2` | Phase 1 |
| `AGW-R3` | Phase 1 |
| `AGW-R4` | Phase 2 |
| `AGW-R5` | Phase 3 |
| `AGW-R6` | Phase 3, then Phase 8 for expanded budget/governance coverage |
| `AGW-R7` | Cross-phase invariant |
| `AGW-R8` | Phase 5 |
| `AGW-R9` | Phase 6 |
| `AGW-R10` | Phase 4 initial routing, Phase 5 catalog support, Phase 7 operational hardening |
| `AGW-R11` | Phase 7 |
| `AGW-R12` | Cross-phase invariant |
| `AGW-R13` | Cross-phase invariant |

## Related Documentation

- [`docs/plans/2026-04-25-model-namespacing-and-pricing-strategy.md`](/Users/bharrington/Projects/redhat/chatui/chatplatform/docs/plans/2026-04-25-model-namespacing-and-pricing-strategy.md)
- [`docs/plans/2026-04-25-guarded-rebac-control-plane.md`](/Users/bharrington/Projects/redhat/chatui/chatplatform/docs/plans/2026-04-25-guarded-rebac-control-plane.md)
- [`docs/superpowers/plans/2026-04-24-openai-compatible-completions-endpoint.md`](/Users/bharrington/Projects/redhat/chatui/chatplatform/docs/superpowers/plans/2026-04-24-openai-compatible-completions-endpoint.md)
