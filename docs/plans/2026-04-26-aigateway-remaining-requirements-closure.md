# AI Gateway Remaining Requirements Closure Plan

> Master plan for closing AGW-R5, AGW-R6, AGW-R8, AGW-R10, AGW-R11, and AGW-R12 without
> destabilizing the Phase 1–6 kernel.

## Architecture

Keep the existing three-layer split intact:

- **Protocol adapters** — `pkg/aigateway/protocol/openai`
- **Orchestration** — `pkg/aigateway/runtime`
- **Product-specific adapters** — `internal/platform/aigateway`

The remaining work should be delivered as narrow follow-on phases that complete enforcement,
identity modeling, and operational routing rather than reworking the runtime core.

## Tech Stack

Go, any-llm-go, PostgreSQL, SpiceDB/ReBAC, chi HTTP routing, existing gateway
runtime/router/catalog/policy packages.

---

## Scope

### In scope

| ID | Area |
|----|------|
| AGW-R5 | ReBAC as the effective gateway authorization spine |
| AGW-R6 | Full discrete authorization coverage for deployments, tools, budgets, and gateway surfaces |
| AGW-R8 | True model catalog / alias / offering semantics in the runtime path |
| AGW-R10 | Full deployment-aware, health-aware, fallback-aware routing |
| AGW-R11 | Routing metadata, retries, fallback headers, and observability surfacing |
| AGW-R12 | Package/file organization cleanup needed to keep the gateway maintainable |

### Not reopened

- Phase 1 — protocol extraction
- Phase 2 — runtime facade
- Phase 3 — basic policy pipeline
- Phase 4 — deterministic router
- Phase 5 — initial catalog types
- Phase 6 — /responses

---

## Current Gap Summary

- **R5** is structurally present but not absolute. Workspace authorization is optional when no
  workspace context is supplied.
- **R6** is still partial. Budget authorization, tool authorization, and several gateway-surface
  permissions are schema-only or deferred.
- **R8** is mostly foundational. Alias and offering concepts exist, but runtime request resolution
  still depends on strict provider/model strings.
- **R10** only has the initial deterministic router. Health, cooldown, retries, and fallback
  selection are not implemented.
- **R11** is still open. The gateway does not yet expose rich routing metadata as a first-class
  product contract.
- **R12** is mostly healthy today, but the next wave of work will create pressure to centralize too
  much into runtime, router, and `internal/platform/aigateway` unless boundaries are tightened now.

---

## Design Principles

1. Preserve any-llm-go as the sole provider execution substrate.
2. Resolve model identity before routing; never infer billing identity from raw model strings.
3. Make ReBAC decisions explicit and fail-closed where the platform claims governed behavior.
4. Separate "selection" from "execution": route choice must be inspectable before provider
   invocation.
5. Keep runtime orchestration stable; prefer extending typed request/result structures over adding
   protocol-specific runtime methods.
6. Treat observability output as a product contract, not just internal telemetry.

---

## Recommended Delivery Sequence

1. Close authorization context and surface gaps first.
2. Make catalog identity real in the request path.
3. Upgrade router from deterministic selection to operational routing.
4. Add routing metadata and external observability contracts.
5. Refactor package boundaries only where the new behavior proves the current shape is too coarse.

> That order matters. If you attempt health/fallback routing before alias/offering identity and
> full policy context are real, you will embed the current string-model shortcuts more deeply.

---

## Phase A: Complete ReBAC Context Spine (R5)

### Objective

Make ReBAC the effective, unavoidable authorization layer for gateway traffic, not just a partial
post-auth guard.

### Changes

- Make workspace context first-class in gateway execution.
- Stop treating missing workspace context as a normal success path for governed endpoints.
- Distinguish three request modes explicitly:
  - workspace-scoped gateway request
  - user-scoped personal request
  - service-account/integration request
- Encode that mode in a typed gateway request context instead of inferring it ad hoc from headers
  and principal shape.
- Replace "optional workspace check" with policy-selected required checks based on request mode.
- Add a gateway-surface permission model for endpoint entry itself, not just downstream
  model/provider permissions.

### Required code-level direction

- Extend runtime input from "principal + optional workspaceID + model" into a more explicit
  request envelope in `pkg/aigateway/core`.
- Keep `policy.Request` as the request-scoped evaluation object, but add:
  - gateway surface / endpoint ID
  - request mode
  - optional workspace reference
  - optional service-account or integration-key binding context
- Split current Phase 3 stages into:
  - gateway entry stage
  - workspace invoke stage
  - model use stage
  - provider use stage
  - deployment use stage
- Ensure the handler layer cannot bypass population of this context.

### Acceptance criteria

- Every request entering the runtime carries an explicit authorization context.
- There is no "workspace check skipped because header absent" path for endpoints that claim
  workspace governance.
- Service-account and user flows are both authorized through the same gateway policy model, not
  separate logic trees.
- Denials cleanly distinguish 401 authentication failures from 403 policy failures.

### Risk

Existing clients may rely on missing workspace headers. This needs an explicit compatibility
rollout: log-only mode -> warning mode -> enforce mode.

---

## Phase B: Finish Discrete Gateway Permissions (R6)

### Objective

Turn the Phase 3 schema groundwork into real enforced permissions across the whole gateway decision
surface.

### Permissions to make real

- `workspace#invoke_gateway`
- `model#use`
- `provider#use`
- `model_deployment#use`
- `tool#use`
- `budget#consume`
- `gateway_endpoint#invoke`
- gateway-key / integration-key scoped permissions where relevant

### Changes

- Introduce a policy stage family for non-routing resources:
  - tool authorization stage
  - budget authorization stage
  - endpoint authorization stage
- Budget checks must become two-step:
  - authorization: "may this actor consume this budget?"
  - enforcement: "has this budget been exhausted / exceeded?"
- Add resource mapping rules for all tool invocations, including function tools surfaced through
  completions or responses.
- Add endpoint identifiers for:
  - chat completions
  - responses
  - model list
  - model detail
  - future gateway surfaces

### Data model / adapter work

- Map deployment IDs directly to `provider_models.id`, as started in router work.
- Introduce budget resources and ownership relations in a way that supports:
  - user budget
  - workspace budget
  - service-account/integration budget
  - provider/deployment budget
- Add tool registry identity if tools are currently only represented as wire payloads.

### Acceptance criteria

- No tool-enabled request can execute a tool that the principal is not authorized to use.
- No request can consume a budget that the principal is not allowed to draw from.
- All externally mounted gateway endpoints have a policy identity and can be independently enabled
  or denied.
- Phase 3's "schema-only" resources are either enforced or explicitly removed from the schema until
  implemented.

### Risk

Tool authorization can sprawl if tool identity is not normalized first. If needed, add a small
`pkg/aigateway/tools` identity layer instead of embedding this into protocol translation.

---

## Phase C: Make Catalog Identity Real (R8)

### Objective

Move from "catalog concepts exist" to "all gateway resolution uses offering/family/alias semantics
instead of raw string conventions."

### Core decisions to finalize

- Canonical routing/billing identity: **provider offering**
- Canonical reporting identity: **model family**
- Canonical client input identity: **alias**
- Ambiguous alias behavior:
  - either reject when multiple offerings match
  - or resolve using explicit workspace/provider defaults
- Do not allow silent fallback from bare alias to arbitrary provider.

### Changes

- Extend `pkg/aigateway/catalog` from passive types/resolver into the request-path source of truth.
- Introduce persistent storage for:
  - `model_families`
  - `model_aliases`
  - evolved `provider_offerings` semantics over current `provider_models`
- Add catalog APIs/adapters to resolve:
  - alias -> offering
  - alias -> family -> default offering
  - offering -> capabilities, pricing, visibility
- Update runtime request flow:
  - inbound model becomes alias input
  - resolution returns a typed offering reference
  - router consumes offering / family intent rather than raw provider/model strings
- Update usage/accounting:
  - store `provider_offering_id`
  - store `model_family_id`
  - keep snapshots for reporting stability
- Remove legacy pricing and usage heuristics that parse provider/model strings after execution.

### Required boundary changes

- `core.RouteRequest` should stop carrying just `Model string`.
- Replace it with something like:
  - raw client model input
  - resolved offering ID
  - resolved family ID
  - compatibility alias snapshot
- Preserve protocol compatibility by translating response-facing model strings separately from
  internal billing identity.

### Acceptance criteria

- A request may specify `gpt-4o`, `openai/gpt-4o`, or another approved alias, but the gateway
  always resolves to a concrete offering before budget/routing/accounting.
- Usage rows no longer depend on string splitting to determine provider or billing identity.
- `/openai/v1/models` and `/openai/v1/models/{id}` reflect the same underlying offering/family
  catalog semantics used by runtime execution.
- Alias ambiguity is explicit and test-covered.

### Risk

This is the highest migration-risk area because it touches runtime resolution, accounting, admin
data, and API semantics. Treat it as a dedicated migration phase, not a background refactor.

---

## Phase D: Upgrade Routing to Operational Routing (R10)

### Objective

Complete the routing roadmap beyond deterministic candidate selection.

### Capabilities to add

- health-aware candidate filtering
- cooldown and temporary suppression
- retry classification
- fallback sequencing
- deployment-aware policy and cost-aware routing inputs
- configurable route preference rules per workspace or endpoint

### Architecture changes

- Split current router behavior into subcomponents:
  - candidate discovery
  - candidate authorization filter
  - candidate health filter
  - route scorer / selector
  - retry/fallback planner
- Add a health subsystem, likely in `pkg/aigateway/router` or `pkg/aigateway/telemetry`, but do
  not bury health state in `internal/platform/aigateway`.
- Represent routing plans explicitly:
  - primary deployment
  - fallback chain
  - retry policy
  - cooldown metadata
- Runtime should execute against a route plan rather than a single immediate route decision.

### Data / state needed

- deployment health status
- last failure timestamps
- cooldown expiry
- retryable vs non-retryable error classification
- optional provider/deployment weights or preference order

### Execution flow change

**Current:**

```
policy -> budget -> route -> execute
```

**Target:**

```
policy -> budget -> route-plan -> execute attempt -> classify failure ->
  retry/fallback if allowed -> record final route outcome
```

### Acceptance criteria

- A degraded deployment can be skipped without failing the whole request when an approved fallback
  exists.
- Cooldown prevents hot-loop retries on repeatedly failing upstreams.
- Routing is deterministic given health state and policy inputs.
- Authorization still applies to fallback deployments, not just the primary.

### Risk

This is where "keep any-llm-go as substrate" matters most. Retry/fallback policy belongs above
provider execution, but provider-specific error normalization may need shims.

---

## Phase E: Deliver Operational Routing Metadata (R11)

### Objective

Make routing behavior observable to clients and operators.

### Client-visible metadata

- routed provider
- routed deployment ID or stable deployment name
- retry count
- fallback used / not used
- final model / offering identity
- degraded mode indicators when applicable

### Mechanisms

- response headers for non-streaming and streaming starts
- optional response body metadata where protocol-compatible
- tracing attributes
- metrics events
- audit / usage event enrichment

### Changes

- Add a typed routing metadata object to runtime results.
- Ensure both completions and responses can surface it without protocol leakage into runtime
  internals.
- Define stable header names and semantics now; avoid ad hoc additions later.
- Add an internal "route execution record" for postmortems and analytics.

### Acceptance criteria

- Every request produces structured route outcome metadata even if no fallback occurred.
- Operators can answer:
  - which deployment actually served this request
  - whether fallback happened
  - whether retry happened
  - why a deployment was skipped
- Metadata behavior is consistent across `/chat/completions` and `/responses`.

### Risk

Header contracts can become permanent compatibility debt. Keep the set small and clearly versioned.

---

## Phase F: Package Boundary Hardening (R12)

### Objective

Keep the gateway understandable as these features land.

### Likely refactors required

- Split `internal/platform/aigateway` by responsibility once it exceeds "thin adapter" scale:
  - `internal/platform/aigateway/policyadapter`
  - `internal/platform/aigateway/catalogadapter`
  - `internal/platform/aigateway/routeradapter`
  - `internal/platform/aigateway/budgetadapter`
  - `internal/platform/aigateway/telemetryadapter`
- Split `pkg/aigateway/router` into focused files:
  - planning
  - health
  - retry/fallback
  - candidate filtering
- Introduce `pkg/aigateway/telemetry` if routing metadata and health state start polluting
  runtime/router files.
- Keep `pkg/aigateway/core` narrow. It should hold stable domain contracts, not every execution
  detail.
- Avoid letting `internal/openaicompat/handler.go` become the second orchestrator as /responses
  and future endpoints grow.

### Anti-patterns to prevent

- Router importing policy or catalog implementation details directly
- Protocol packages owning business policy
- Runtime becoming a dumping ground for model resolution, health, budget, and telemetry logic
- Large "misc adapter" files in `internal/platform/aigateway`

### Acceptance criteria

- Each package has a single clear purpose.
- Runtime orchestration remains readable at a glance.
- Policy, catalog, routing, and telemetry can be tested largely independently.
- New gateway surfaces can mount onto the kernel without copying orchestration logic.

---

## Concrete Phase Plan

| Phase | Name | Requirements | Outcome |
|-------|------|-------------|---------|
| 7A | Authorization Closure | R5, R6 | Request context model, gateway surface + workspace entry semantics, deployment/tool/budget policy stages |
| 7B | Catalog Identity Migration | R8 | Offering/family/alias persistence + runtime resolution, usage/pricing attribution |
| 8A | Operational Router | R10 | Health state, cooldowns, retry/fallback planning |
| 8B | Routing Metadata + Telemetry | R11 | Headers, route records, metrics/traces, client-visible metadata |
| Continuous | Boundary Cleanup | R12 | Package refactors proven necessary by new capabilities |

---

## Testing Plan

For all phases, add tests at four levels:

### Unit tests

- policy stage decisions
- alias resolution
- route planning
- retry/fallback state transitions
- metadata assembly

### Runtime integration tests

- authorized vs unauthorized flows
- budget authorization + budget exhaustion
- alias input -> offering resolution -> routed deployment
- fallback success after primary failure
- routing metadata on success and error

### Protocol integration tests

- completions headers / SSE behavior
- responses headers / typed events
- denial/error mapping consistency

### End-to-end degraded-provider tests

- unhealthy deployment skipped
- retryable failure triggers fallback
- non-retryable failure stops cleanly
- unauthorized fallback deployment is excluded

---

## Migration / Rollout Plan

1. Add new identity and policy paths behind configuration flags.
2. Emit dual-write or shadow metadata for usage/accounting during the catalog migration.
3. Run authorization in observe/log mode before enforce mode for workspace-entry hardening.
4. Seed ReBAC tuples and verify coverage before turning on strict deployment authorization.
5. Roll out health/fallback routing in staged environments before enabling automatic fallback in
   production.
6. Keep existing endpoint wire behavior stable unless explicitly versioned.

---

## Definition of Done by Requirement

| Requirement | Definition of Done |
|------------|-------------------|
| R5 | Every gateway request is evaluated through explicit policy context. No silent workspace-policy bypass remains. |
| R6 | Models, providers, deployments, tools, budgets, and gateway surfaces all have enforced permissions, not just schema placeholders. |
| R8 | Runtime resolution, budgeting, and accounting operate on offering/family/alias semantics rather than raw string heuristics. |
| R10 | Router supports health, cooldown, retry, and fallback with deterministic planning. |
| R11 | Route execution metadata is exposed consistently through headers, traces, metrics, and usage/audit records. |
| R12 | Package boundaries remain narrow enough that each gateway subsystem can be changed and tested independently. |

---

## Implementation Specs

This plan decomposes into four concrete implementation specs:

1. [`aigateway-authorization-closure.md`](2026-04-26-aigateway-authorization-closure.md) — Phases A+B (R5, R6)
2. [`aigateway-catalog-identity-migration.md`](2026-04-26-aigateway-catalog-identity-migration.md) — Phase C (R8)
3. [`aigateway-operational-router.md`](2026-04-26-aigateway-operational-router.md) — Phase D (R10)
4. [`aigateway-routing-metadata-and-telemetry.md`](2026-04-26-aigateway-routing-metadata-and-telemetry.md) — Phase E (R11)

Phase F (R12 boundary cleanup) is threaded through each spec rather than standing alone.
