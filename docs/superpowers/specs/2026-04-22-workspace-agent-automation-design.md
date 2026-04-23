# Workspace Agent Automation Design

Created: 2026-04-22
Status: Draft
Author: Codex
Scope: Product architecture and platform design

## Summary

This design reframes `workspaces` from collaborative conversation buckets into isolated automation boundaries for teams.

The target model is:

- `workspace` = isolated runtime, billing, policy, data, tool, and schedule boundary
- `agent` = executor inside a workspace
- `published agent blueprint` = reusable product definition that other workspaces can install
- `agent install` = linked fork of a blueprint running inside a consumer workspace
- `interface` = explicit externalizable contract exposed at the workspace boundary
- `A2A` = interoperability layer at the boundary, not the internal core ontology

This keeps the platform aligned with a strict service-interface rule:

- no direct reads into another workspace
- no hidden backdoors or shared stores
- all cross-workspace interaction happens through explicit interfaces

## Design Goals

1. Transform workspaces into shared organizational automation environments rather than only multi-user chat spaces.
2. Allow teams to publish reusable agent products that other teams can install and run inside their own isolated workspace boundaries.
3. Keep billing, tool access, execution policy, schedules, and runtime selection local to the consumer workspace.
4. Preserve publisher control over the core agent behavior and interface contract.
5. Support a future internal directory of reusable automations.
6. Align the boundary layer with A2A-compatible agent interaction where useful.

## Non-Goals

1. Replacing the entire chat product model in one step.
2. Converting every internal subsystem to A2A-native semantics.
3. Allowing cross-workspace direct data access.
4. Forcing all agents to use container images as runtimes.

## Core Mental Model

### Workspace

A workspace is the bounded environment that contains work.

It owns:

- billing and cost center
- runtime policy
- local tool and connector configuration
- local schedules and triggers
- execution history and artifacts
- permissions and governance
- optional exported interfaces

A workspace may contain no agents and expose no interfaces.

That is valid and intentional. A workspace is not itself an agent.

### Agent

An agent is an executor that runs inside a workspace.

An agent may:

- execute workflows
- respond to interface calls
- run on schedules
- use configured tools and enterprise connectors
- produce artifacts and structured outputs

Agents are internal implementation elements unless deliberately published.

### Interface

An interface belongs to the workspace boundary, even if internally implemented by one or more agents.

This preserves the rule that other workspaces interact with the boundary contract, not with private implementation details.

### Published Agent Blueprint

A blueprint is the reusable product definition that a source workspace publishes.

It is not a live shared runtime service. It is the source-controlled template from which consumer workspaces create linked installs.

### Agent Install

An install is a linked fork of a blueprint inside a consumer workspace.

It runs locally inside the consumer workspace boundary and consumes local billing, local tools, and local schedules.

## Architectural Recommendation

The recommended architecture is:

- workspace-native core
- agent-product model
- A2A-compliant edge

This means:

- the internal platform is designed around workspaces, blueprints, installs, runs, interfaces, artifacts, and policies
- exported interfaces for published agents are represented in a way that can map cleanly to A2A
- A2A is used as the boundary protocol and interoperability layer, not as the only internal object model

## Why A2A Fits

A2A is a good boundary fit because it already centers:

- agent discovery
- capabilities and skills
- task-oriented execution
- stateful task progress
- structured artifacts and outputs

That maps well to published automation products.

However, A2A should not define the entire internal workspace model because:

- the platform still needs explicit workspace-local billing, policy, schedules, installs, and governance
- many internal concepts are operational or organizational concerns rather than protocol concepts

## Object Model

## 1. Workspace

Represents the isolated execution and governance boundary.

Key responsibilities:

- own cost center and billing attribution
- hold local connectors, credentials, and policies
- hold local schedules and triggers
- hold installed agents and local runs
- optionally publish interfaces

## 2. Agent Blueprint

Represents the source-controlled reusable product definition.

A blueprint contains:

- identity and metadata
- publisher workspace reference
- core instructions/personality
- declared skills and workflow definitions
- interface schema
- required tool categories or connector contracts
- execution contract
- compatibility/version metadata
- directory metadata

The blueprint is the unit that is published and versioned.

## 3. Agent Install

Represents a linked fork of a blueprint inside a consumer workspace.

An install contains:

- source blueprint reference
- installed version
- workspace-local configuration
- schedule/triggers
- local connector bindings
- selected model/runtime within constraints
- local permissions/policy bindings
- update channel state

## 4. Workspace Interface

Represents the explicit callable/exported contract at the workspace edge.

An interface contains:

- identifier
- input schema
- output/artifact schema
- invocation mode
- authn/authz policy
- exposure policy
- version

Interfaces must be designed to be externalizable.

## 5. Run

Represents an execution instance of an installed agent.

A run includes:

- run identity
- initiating actor or trigger
- referenced install version
- execution state
- billing attribution
- produced artifacts
- audit and event history

## 6. Directory Entry

Represents the discoverable internal listing for a published blueprint.

A directory entry includes:

- product name
- description
- owning workspace
- interface summary
- required execution contract
- trust/governance metadata
- installability rules

## Blueprint Content Model

The blueprint should define an execution contract, not always a literal runtime image.

Minimum blueprint content:

- agent identity and display metadata
- core instructions/personality
- workflow and skill definitions
- interface schema
- tool and connector requirements
- model/runtime requirements
- compatibility policy
- version and release metadata

### Execution Contract

The execution contract should support two fulfillment modes:

1. Hosted-model execution
2. Packaged runtime execution

Hosted-model execution is appropriate when the automation mainly needs:

- a specific hosted model or model family
- standard tools/connectors
- no custom runtime package

Packaged runtime execution is appropriate when the automation needs:

- deterministic custom runtime behavior
- custom code beyond standard orchestration
- stronger rollback guarantees

Therefore the execution contract should include:

- allowed model families or exact model requirements
- required connectors and event sources
- optional tagged runtime package/image reference

This supports examples like:

- customer service blueprint requiring a premium hosted model
- audit blueprint running on lower-cost local inference plus tool orchestration

## Source Control and Consumer Overrides

The split between publisher control and consumer overrides is:

### Publisher-Controlled

- core instructions/personality
- interface schema

### Consumer-Overridable

- schedule and triggers
- credentials and tool endpoints
- model selection within publisher-defined constraints

This keeps the linked install honest:

- the product behavior and contract remain source-defined
- operational deployment details remain local to the consumer workspace

## Versioning and Update Model

Installed agents remain linked to their source blueprint.

The update model is:

- automatic minor-version syncs
- rollbackable tagged deliveries

This is analogous to tagged container delivery without requiring every blueprint to be a container image.

### Update Rules

- patch and minor releases can auto-sync according to channel policy
- major releases require explicit compatibility handling
- installs should preserve consumer-local overrides during update
- rollback must restore prior installed version and operational configuration safely

## Scheduling Model

Schedules belong to the workspace installation, not the source blueprint.

Rationale:

- different teams may need different local schedules for the same blueprint
- schedules are an operational concern of the consumer environment
- centralized schedules would violate the local-runtime/local-billing model

The source blueprint may declare schedule compatibility or recommendations, but not authoritative auto-active schedules.

## Billing and Cost Attribution

Billing belongs to the consumer workspace in which the install runs.

This follows the “forked local instance” model:

- the source workspace publishes the blueprint
- the consumer workspace runs the install locally
- the consumer workspace pays for actual execution usage

The source workspace owns:

- maintenance
- release management
- blueprint lifecycle

The consumer workspace owns:

- runtime cost
- schedule frequency
- tool configuration
- local model choice within allowed constraints

## Cross-Workspace Interaction Model

Cross-workspace interaction must follow strict interface-only boundaries.

Rules:

1. No direct access to another workspace’s datastore
2. No privileged backchannels
3. No shared-memory or hidden coupling
4. No direct reads of another workspace’s internal agent state
5. All communication occurs through explicit service interfaces over the network

This is the Bezos-style service mandate applied to workspaces.

## Interface Style Recommendation

Because the boundary should align with A2A, published products should expose agent-shaped interfaces at the edge.

That means consumers see:

- a discoverable agent product
- declared capabilities
- task-oriented interaction
- structured outputs and artifacts

Internally, the workspace may still orchestrate several services or agents behind that interface.

So the external edge is agent-shaped, while the internal implementation remains workspace-native.

## Discovery and Sharing

Published blueprints should be discoverable through an internal directory.

The directory should support:

- workspace-owned publishing
- searchable metadata
- trust/governance signals
- install eligibility
- interface documentation
- version visibility

This turns reusable automation into an internal product layer rather than a hidden configuration artifact.

## Security and Governance

Security controls should be scoped at the workspace boundary.

Governance concerns include:

- who can publish blueprints
- who can install them
- which models are allowed
- which connectors and event sources are allowed
- what interfaces may be exported
- what data classifications are permitted

Every exported interface should be externalizable by design, even if initially used only internally.

## Migration Implications for Current Product

Current workspaces are collaboration containers for:

- conversations
- documents
- prompts
- members
- billing metadata

The future model expands them into automation boundaries.

That suggests a staged migration:

1. preserve current chat collaboration semantics
2. add workspace-level agent inventory
3. add blueprint publishing and installation
4. add workspace interfaces and run history
5. add schedules, triggers, and event connectors
6. align published interfaces with A2A

## Open Design Questions

The following remain for follow-on specs:

1. Exact workspace data model for blueprints, installs, interfaces, and runs
2. How event-driven triggers should be represented
3. How schedules and event subscriptions are audited and paused
4. Whether one workspace can publish multiple independently versioned interfaces per blueprint
5. How rollback works for in-flight runs
6. What approval flow is required for installing linked blueprints from other workspaces

## Recommended Next Planning Work

The next design/planning cycle should define:

1. Workspace domain model and database entities
2. Blueprint packaging and version lifecycle
3. Install/update/rollback mechanics
4. Interface and A2A boundary mapping
5. Scheduling and trigger model
6. Directory and discovery UX

## Acceptance Criteria for This Direction

This design direction is correct if:

1. a workspace can exist without agents or interfaces
2. published agents are reusable products, not remote privileged shared runtimes
3. installs execute inside the consumer workspace and bill locally
4. publisher-controlled behavior remains distinct from consumer-local operations
5. cross-workspace access only happens through explicit externalizable interfaces
6. A2A is used as the interoperability edge, not forced into the entire internal platform core
