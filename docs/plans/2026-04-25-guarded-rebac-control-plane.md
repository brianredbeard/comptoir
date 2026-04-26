# Guarded ReBAC Control Plane

Created: 2026-04-25
Author: codex@local
Status: Proposed
Approved: No
Iterations: 0
Worktree: No
Type: Design

## Summary

**Goal:** Deploy the platform with a strict closed-world ReBAC model while making it safe for administrators who are not familiar with SpiceDB or tuple mechanics.

**Architecture:** Keep authorization fully graph-native inside SpiceDB, but expose only guarded, typed administration workflows through the application. Reserve direct tuple repair and bootstrap operations for a trusted CLI and recovery operators.

**Tech Stack:** Go HTTP handlers, SpiceDB ReBAC schema and client, Postgres, Keycloak group sync, trusted CLI for out-of-band administration

## Problem

The current platform is between authorization models:

- Some resources use ReBAC checks consistently
- Some handlers still rely on role/group checks
- Some resource types define a SpiceDB model but do not write the tuples needed to make that model real
- Some user stories assume grant and sharing semantics that the product does not actually support

That mixed state creates three operational risks:

1. **Invisible authority paths**: administrators can sometimes act through handler-level bypasses that do not exist in the graph.
2. **Orphaned or undeletable resources**: rows can outlive the tuples needed to administer them.
3. **Operator fragility**: if we move to strict closed-world ReBAC without guardrails, a non-expert admin could remove the last viable admin path and lock out the system.

We want the stronger model:

- **No tuple -> no access**
- no hidden server-side superuser branch in normal request handling
- all normal access and admin power observable through SpiceDB

But we do **not** want administrators to manage raw tuples directly.

## Decision

Adopt a **guarded control plane**:

- Authorization remains closed-world and graph-native in SpiceDB
- Normal administrators use typed UI/API workflows, not tuple mutation
- High-risk and exceptional operations are reserved for a trusted CLI
- Recovery authority is separated from day-to-day application administration

This preserves the security and audit benefits of closed-world ReBAC while keeping the admin experience operationally safe.

## Scope

### In Scope

- Global admin and recovery model in SpiceDB schema
- Guarded UI/API workflows for routine administrative actions
- Trusted CLI for bootstrap, inspection, repair, and break-glass
- Invariant enforcement around risky permission changes
- Authorization health checks and drift detection
- Durable break-glass design
- Rollout order for moving from mixed auth to guarded closed-world auth

### Out of Scope

- Full implementation of every workflow in this document
- Migration of all existing user stories
- Frontend UX wireframes
- Provider- or IdP-specific operational runbooks

## Principles

1. **Closed world**: access is granted only through explicit tuples and computed permissions in SpiceDB.
2. **Single source of truth**: application request authorization is decided by graph checks, not ad hoc role branches.
3. **Intent over tuples**: admins express intent through typed workflows; the platform owns tuple shape.
4. **Recovery stronger than app**: break-glass and repair paths must remain usable even if the application is unhealthy.
5. **Invariant-first operations**: unsafe auth changes are rejected before they can create lockout state.
6. **Auditable privilege**: admin and recovery power must be discoverable and reviewable through durable records.

## Operating Model

Use two administrative layers with workflow-level escalation for high-risk operations:

- **Application admin** (`platform#app_admin`): day-to-day platform administration through UI and API, including high-risk auth changes through guarded workflows with invariant enforcement
- **Recovery admin** (`platform#recovery_admin`): out-of-band operator who can repair auth state through the trusted CLI

High-risk operations (promoting/demoting platform admins, transferring ownership, revoking the second-to-last admin path) are guarded at the workflow level through invariant checks and confirmation requirements — not through a separate authorization role. This is a deliberate simplification: the distinction between "routine admin" and "careful admin" is an operational concern enforced by workflow guards, not a graph-level privilege boundary. If a future compliance or separation-of-duty requirement demands that certain auth operations require a distinct principal, `security_admin` can be promoted to a first-class userset at that time. Until then, two layers are sufficient and avoid introducing a schema concept with no defined authorization semantics.

Ordinary product admins should never need to understand tuples, usersets, or schema rewrites. They should interact with workflows such as:

- add workspace member
- transfer workspace ownership
- promote platform admin (guarded: invariant check, confirmation)
- grant MCP invoke access
- revoke MCP invoke access
- inspect authorization health

## Schema Direction

### Global Platform Resource

Introduce a singleton global resource:

```zed
definition platform {
    relation app_admin: user | team#member
    relation recovery_admin: user | team#member
}
```

This resource anchors global authority without introducing handler-level bypasses.

### Resource Integration

Resource types that should honor platform-wide administrative authority inherit it through the graph. For example:

```zed
definition workspace {
    relation owner: user | service_account
    relation admin: user | service_account | team#member
    relation editor: user | service_account | team#member
    relation viewer: user | service_account | team#member
    relation tool_user: user | service_account | team#member
    relation prompt_user: user | service_account | team#member
    relation document_user: user | service_account | team#member
    relation agent_runner: user | service_account | team#member
    relation integration_admin: user | service_account | team#member
    relation billing_viewer: user | service_account | team#member
    relation platform_admin: platform#app_admin

    permission manage = owner + admin + platform_admin
    permission edit = manage + editor
    permission view = edit + viewer
    permission use_tools = manage + tool_user
    permission use_prompts = manage + prompt_user
    permission use_documents = manage + document_user
    permission run_agents = manage + agent_runner
    permission manage_integrations = manage + integration_admin
    permission view_billing = manage + billing_viewer
}
```

The same pattern applies to `conversation`, `document`, `prompt_template`, `mcp_server`, and other resource types where platform-wide administrative authority is intended.

### Recovery Authority

`platform#recovery_admin` is **not** intended to participate in ordinary application request authorization. It exists for the trusted CLI and recovery workflows only.

That separation ensures:

- application admins can operate the product
- recovery operators can restore the product
- day-to-day admin power is not equivalent to break-glass power

## Guardrails for Safe Deployment

### 1. Install-Time Recovery Admin

Seed one or more recovery principals during install:

- `platform:main#recovery_admin@team:idp-recovery-admins`
- optionally `platform:main#app_admin@team:idp-platform-admins`

Requirements:

- IdP-managed group membership
- MFA enforced
- minimal membership
- not used for daily administration

This gives the system a recovery path that is independent of app correctness.

### 2. Two-Layer Admin Model

Do not collapse recovery and daily admin into a single role. Do not introduce a third schema-level role for "security admin" — high-risk operations are guarded at the workflow layer, not the authorization layer.

- `app_admin` can manage the product through normal APIs, including guarded high-risk workflows
- `recovery_admin` can bootstrap, repair, and recover authorization state

The application must not allow ordinary admins to edit or revoke recovery authority.

### 3. No Raw Tuple Editing in the UI

The product UI and normal admin API must expose only typed operations.

Examples:

- add/remove workspace member
- transfer workspace owner
- grant/revoke MCP server invoke access
- promote/demote platform admin
- repair ownership for a resource

The server translates these operations into the canonical tuple set and validates invariants before writing.

### 4. Invariant Checks Before Risky Changes

Unsafe changes must fail fast.

The system should reject:

- removing the last `app_admin`
- removing the last `recovery_admin`
- self-demotion when the actor is the last effective admin
- leaving a workspace without any owner unless ownership transfer is bundled atomically
- deleting or detaching the last access path to a managed resource without replacement
- creating a resource when required inheritance tuples cannot also be written

These invariants belong in service logic, not in UI-only validation.

### 5. Authorization Health Check

Ship a trusted command such as:

```bash
chatplatform-admin doctor
```

It should verify:

- at least one `app_admin`
- at least one `recovery_admin`
- required singleton tuples exist
- no orphaned resources are missing required inheritance edges
- DB rows and SpiceDB tuples are consistent for sampled resource types
- representative permission checks succeed for normal and admin paths

This should run:

- after initial deploy
- after every auth-related migration
- after upgrades
- on demand during incident response

### 6. Durable Break-Glass

Do not implement break-glass with a process-local sleep and delete.

Instead:

- persist break-glass grants in Postgres with `expires_at`, `reason`, `requested_by`, `approved_by`
- write the associated emergency tuple to SpiceDB
- run a reconciler that revokes expired grants
- log both grant and revoke events durably

This avoids permanent escalation if the CLI process exits early.

### 7. Out-of-Band Recovery

Recovery must not depend on a healthy application server.

Operators need:

- an IdP path to add a user to the recovery group
- CLI credentials managed outside the app runtime
- backup and restore procedures for auth-coupled state
- trusted commands to inspect, repair, and restore tuples

If recovery requires a working admin UI, it is not recovery.

### 8. Templates Over Free-Form Auth Administration

Administrative control should be modeled as a control plane, not a generic tuple editor.

Example API surface:

- `POST /admin/platform-admins`
- `DELETE /admin/platform-admins/{subject}`
- `POST /workspaces/{id}/transfer-owner`
- `POST /mcp/servers/{id}/grants`
- `DELETE /mcp/servers/{id}/grants/{subject}`
- `POST /admin/auth/repair`

Each endpoint must:

- validate the request
- enforce invariants
- write the canonical tuple set
- emit audit records

## Trusted CLI

### Purpose

The trusted CLI exists for exceptional operations:

- bootstrap
- recovery
- inspection
- repair
- break-glass

It is not a normal administrative console.

### Minimum Command Set

```bash
chatplatform-admin bootstrap --admin-user=alice
chatplatform-admin platform grant-admin --user=bob
chatplatform-admin platform revoke-admin --user=bob
chatplatform-admin workspace transfer-owner --workspace=ws-123 --to-user=carol
chatplatform-admin inspect conversation:abc-456
chatplatform-admin break-glass --resource=mcp_server:xyz --ttl=1h --reason="incident"
chatplatform-admin repair workspace-relations --dry-run
chatplatform-admin doctor
```

### CLI Responsibilities

- talk directly to SpiceDB and, where needed, Postgres
- log intended operations before applying them
- emit durable audit records
- support dry-run for repair actions
- refuse high-risk operations without explicit confirmation

### CLI Non-Goals

- it is not the primary admin interface
- it does not replace normal UI/API workflows
- it does not expose free-form tuple editing to ordinary admins

## Canonical Tuple Invariants

Each resource type needs a canonical relation set. The platform should define these explicitly and centralize tuple writes through resource-specific writers.

Illustrative examples:

- **Conversation in workspace**
  - `conversation#owner@user:X`
  - `conversation#workspace@workspace:Y`

- **Document**
  - `document#owner@subject:X`
  - `document#workspace@workspace:Y`

- **Prompt template**
  - `prompt_template#owner@subject:X`
  - `prompt_template#workspace@workspace:Y`

- **Workspace-scoped MCP server**
  - `mcp_server#workspace@workspace:Y`
  - `mcp_server#admin@subject:X`

Handlers should not hand-roll these relation sets. Each resource type should have:

- create tuple set
- update tuple rules
- delete cleanup rules
- repair logic

## Data-Consistency Model

Closed-world ReBAC is only safe if auth and DB state move together.

Postgres and SpiceDB do not share a transaction boundary. A dual-write that says "commit success only if both succeed" defers the hard question: which side is authoritative during partial failure, and what happens on retry?

### Chosen pattern: DB-first with compensating tuple delete

For auth-coupled resource creation and updates, use this sequence:

1. **Begin Postgres transaction.** Insert or update the resource row. Include a `tuple_status` column set to `pending`.
2. **Commit the Postgres transaction.** The resource now exists in the database but is not yet authorized.
3. **Write required tuples to SpiceDB.** If this succeeds, update `tuple_status` to `synced` in a second Postgres transaction.
4. **If the SpiceDB write fails:** delete or mark the resource row as `failed` in Postgres (compensating action). The resource never becomes accessible because no tuples exist.

**Why DB-first:** Postgres is the system of record for resource existence. Tuple-first would create authorization state for resources that don't exist in the database, which is harder to diagnose and repair. DB-first with compensation means the worst case is an inaccessible row (safe under closed-world rules), not an authorized phantom.

**Why not outbox/reconciler alone:** An outbox pattern (write to DB, async worker syncs tuples) adds latency between resource creation and accessibility. For user-facing operations (create workspace, add member), the tuple must be live before the API response returns. The outbox pattern is appropriate for batch backfill and drift repair, not for interactive operations.

### Reconciler as safety net

A periodic reconciler must run alongside the synchronous path to catch:

- resources stuck in `tuple_status = pending` (SpiceDB write crashed mid-flight)
- resources stuck in `tuple_status = failed` (compensation succeeded but cleanup didn't)
- drift between DB rows and SpiceDB tuples (tuples deleted externally, rows deleted without tuple cleanup)

The reconciler is not the primary consistency mechanism — it is the backstop. The `doctor` command should report reconciler findings.

### Invariant

The app must not persist a resource in a state it cannot later authorize and administer. Under DB-first with compensation:

- A DB row with `tuple_status = synced` must have valid tuples in SpiceDB
- A DB row with `tuple_status = pending` or `failed` is not accessible (no tuples) and must be resolved by retry or cleanup
- A SpiceDB tuple must not reference a resource that does not exist in the database

This is stricter than current behavior and is a required part of the migration.

### Implementation boundary (for the implementation plan, not this design)

The DB-first flow intentionally permits temporary rows in `pending` or `failed` states. This means resource list endpoints, query paths, and any UI that enumerates resources must either exclude or special-case those states — otherwise users will see resources they cannot access, or worse, attempt operations on resources that have no authorization backing.

The eventual implementation plan must specify:

- Which resource tables get a `tuple_status` column (likely: workspace, conversation, document, prompt_template, mcp_server — any auth-coupled resource with a create path that writes tuples)
- Which resource tables use an alternative gating mechanism (e.g., resources that inherit authorization transitively through a parent and do not have their own direct tuple writes)
- How list/query handlers filter or annotate rows in non-synced states
- Whether the API surfaces `pending`/`failed` states to the client or hides them entirely

This design document does not prescribe those answers because they depend on the per-resource canonical tuple inventory defined in Phase 2 of the migration strategy.

## Audit Model

Privilege and privilege changes need two complementary audit streams:

1. **Application audit events**
   - who initiated the workflow
   - what workflow ran
   - target resource
   - reason / metadata

2. **Authorization-state audit**
   - current and historical admin tuples
   - break-glass grant and expiry records
   - repair command output

The goal is to answer:

- who had admin authority at a specific time
- who changed it
- through which workflow or trusted command

## User Experience Model

The admin experience should present intent and impact, not tuple semantics.

Examples:

- "Promote Bob to platform admin"
- "Transfer ownership of Engineering Docs to Carol"
- "Grant workspace members permission to invoke Server X"

The UI should also explain why risky actions are blocked:

- "Cannot remove the last platform admin"
- "Cannot leave workspace without an owner"
- "Cannot revoke your own final recovery path"

This is how we keep non-ReBAC-savvy admins from locking out the system.

## Migration Strategy

### Phase 1: Establish Recovery and Inspection

- add `platform` singleton schema
- seed `recovery_admin` and `app_admin`
- ship trusted CLI bootstrap and inspection commands
- add `doctor`

### Phase 2: Define Canonical Resource Invariants

- document required tuples per resource type
- centralize tuple-writing logic
- identify and backfill missing inheritance tuples

### Phase 3: Repair Existing Drift

- build repair commands with dry-run support
- backfill missing `workspace` relations and other required edges
- verify with `doctor`

### Phase 4: Guard Normal Admin Workflows

- add typed admin APIs for risky operations
- enforce invariants in service logic
- add durable audit and break-glass persistence

### Phase 5: Remove Mixed-Model Bypasses

- replace handler-level role/group bypasses with graph checks
- remove assumptions that visibility can be broader than authority unless explicitly modeled
- align user stories with shipped semantics

## Risks and Mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|------------|
| Last viable admin path is removed | Medium | Critical | Enforce last-admin invariants and seed recovery admin |
| Existing orphaned rows become inaccessible under strict closed-world checks | High | High | Run repair tooling before strict enforcement |
| Break-glass remains active after operator crash | Medium | High | Persist break-glass state and reconcile expiry durably |
| Admin UI exposes overly broad power accidentally | Medium | High | Use typed workflows only; do not expose raw tuple editing |
| Resource create path writes incomplete tuple set | High | High | Centralize canonical tuple writers and add health checks |
| Operators rely on app admin instead of recovery path during incident | Medium | Medium | Document out-of-band runbooks and keep CLI credentials external |

## Goal Verification

### Truths

1. Normal request authorization has no handler-level superadmin bypass.
2. Non-expert admins can perform routine administration without understanding tuples.
3. The system refuses auth changes that would strand the platform without viable admin or ownership paths.
4. Recovery remains possible even if the application server is unhealthy.
5. Every auth-coupled resource type has a documented canonical tuple set and repair path.
6. Break-glass elevation is durable, auditable, and automatically reversible.
7. Drift between Postgres and SpiceDB is detectable through a supported health-check command.

### Artifacts

- SpiceDB schema update for `platform`
- trusted CLI bootstrap, doctor, inspect, repair, and break-glass commands
- canonical tuple-invariant design per resource type
- guarded admin API surface for risky auth workflows
- operational runbook for recovery

## Open Questions

1. Which resource types should inherit `platform#app_admin` directly, and which should remain strictly workspace- or owner-mediated?
2. ~~Do we need a distinct `security_admin` userset in the schema, or can that remain a product-layer workflow distinction under `app_admin`?~~ **Resolved:** Security admin is a workflow-level distinction under `app_admin`, not a schema concept. High-risk operations are guarded by invariant checks and confirmation requirements, not by a separate authorization role. Promote to a first-class userset only if a compliance or separation-of-duty requirement demands it.
3. Should break-glass target only specific resource types, or any resource addressable in the graph?
4. Which existing user stories should be removed versus rewritten to reflect the guarded control-plane model?

## Recommendation

Proceed with the guarded control-plane model.

It gives us the strongest authorization semantics available in the current architecture while keeping the admin surface safe for operators who should not need to understand SpiceDB internals. The key requirement is discipline: once adopted, we must treat tuple correctness, repair tooling, and invariant enforcement as core platform features rather than follow-on cleanup.
