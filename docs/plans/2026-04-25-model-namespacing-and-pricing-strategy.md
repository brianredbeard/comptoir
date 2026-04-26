# Model Namespacing And Pricing Strategy

**Status:** Future consideration
**Date:** 2026-04-25
**Type:** Architecture / data model evolution

## Problem Statement

The platform currently uses `provider_name/model_id` as the primary model identifier across:

- chat model selection
- provider resolution
- OpenAI-compatible endpoints
- token usage recording
- pricing validation

That works for simple cases, but it breaks down once the same logical model can appear through multiple routes with different pricing, credentials, and capabilities. Examples:

- `openai/gpt-4o`
- `azure-openai/gpt-4o`
- `openrouter/openai/gpt-4o`
- `gemini/models/gemini-2.5-flash`

These strings mix several concerns into one field:

- logical model identity
- provider account / route identity
- upstream vendor model ID
- client-facing alias
- billable SKU

This creates ambiguity in pricing and attribution. The current code already contains heuristics to handle leaked upstream IDs such as `models/gemini-*`, which is a signal that the namespace boundary is too weak.

## Goal

Define a naming and storage model that supports both of these truths:

1. Different provider routes to the same underlying model should be comparable and roll up cleanly in reporting.
2. Different provider routes to the same underlying model may still be different billable offerings with different costs, auth, capabilities, and policy.

The system should optimize for internal billing and catalog correctness, while exposing compatibility aliases at API boundaries.

## Recommendation

Adopt a two-layer identity model:

- **Logical model identity**
  Represents what the model fundamentally is.
  Examples: `gpt-4o`, `claude-3-5-sonnet`, `gemini-2.5-flash`

- **Provider offering identity**
  Represents where and how that model is accessed.
  Examples:
  - `openai/gpt-4o`
  - `azure-openai/gpt-4o`
  - `openrouter/openai/gpt-4o`
  - `gemini/models/gemini-2.5-flash`

Then add a third edge-layer concept:

- **Client alias**
  Represents an inbound or outbound compatibility name used by clients or external APIs.
  Examples:
  - `gpt-4o`
  - `openai/gpt-4o`
  - `models/gemini-2.5-flash`
  - `openrouter/auto`

## Core Design Principle

**Never infer billing identity from a bare model string alone.**

Billing, token pricing, capability flags, and enable/disable policy belong to the provider offering, not the logical model and not the client alias.

## Why This Is Better

### What the current model gets right

- `provider_name/model_id` is easy to reason about in the UI
- it works as a stable route key for direct providers
- it matches how many SDKs think about provider adapters

### What the current model gets wrong

- it conflates logical equivalence and billable route identity
- it makes usage recording rely on parsing heuristics
- it does not cleanly support multiple aliases for one offering
- it makes OpenAI-compatible inbound names too powerful relative to internal pricing truth

### What the proposed model improves

- pricing is attached to the real billable unit
- reports can roll up by offering or by logical family
- aliases become explicit instead of heuristic
- OpenAI-compatible endpoints can accept flexible names without corrupting attribution

## Proposed Data Model

### 1. `model_families`

Represents the logical model identity.

Suggested fields:

- `id`
- `slug`
- `vendor`
- `base_model_name`
- `display_name`
- `notes`

Examples:

- `openai:gpt-4o`
- `anthropic:claude-3-5-sonnet`
- `google:gemini-2.5-flash`

This layer is for:

- human grouping
- cross-provider comparison
- reporting rollups
- fallback policies

This layer is **not** where pricing lives.

### 2. `provider_accounts`

Represents the configured provider endpoint / credentials / account.

This is conceptually the current `model_providers` table.

Suggested fields:

- `id`
- `name`
- `type`
- `endpoint_url`
- `vault_path`
- `encrypted_credentials`
- `auth_method`
- `is_enabled`

Examples:

- `openai`
- `azure-openai-prod`
- `openrouter`
- `gemini`
- `ramalama-local`

### 3. `provider_offerings`

Represents the billable route to a specific model through a specific provider account.

This is conceptually the current `provider_models` table, but with a stronger semantic role.

Suggested fields:

- `id`
- `provider_account_id`
- `model_family_id`
- `upstream_model_id`
- `canonical_name`
- `display_name`
- `supports_tools`
- `supports_vision`
- `supports_reasoning`
- `max_context_tokens`
- `cost_per_input_token`
- `cost_per_output_token`
- `currency`
- `is_enabled`

Examples:

- provider account `openai`, upstream model `gpt-4o`
- provider account `openrouter`, upstream model `openai/gpt-4o`
- provider account `gemini`, upstream model `models/gemini-2.5-flash`

This is the layer where:

- pricing lives
- capability flags live
- governance lives
- usage attribution lives

### 4. `model_aliases`

Represents compatibility names that resolve to either an offering or a family.

Suggested fields:

- `id`
- `alias`
- `provider_offering_id` nullable
- `model_family_id` nullable
- `resolution_strategy`
- `is_public`

Examples:

- alias `gpt-4o` -> family
- alias `openai/gpt-4o` -> offering
- alias `models/gemini-2.5-flash` -> offering
- alias `gemini-2.5-flash` -> family

## Resolution Rules

When a client sends a model string:

1. Try exact alias match to `provider_offering`
2. If not found, try exact alias match to `model_family`
3. If family match succeeds, resolve via configured default-offering policy
4. If multiple offerings are valid and no default exists, reject as ambiguous
5. Do not silently invent billing identity from the raw string

This is especially important for the OpenAI-compatible endpoint, where inbound names should be treated as aliases, not as canonical billing IDs.

## Recommended API Behavior

### Chat UI / internal conversation APIs

Continue to surface a provider-qualified route key in the UI, because users need predictable routing and admins need predictable pricing.

Recommended user-visible selection value:

- `provider_account_name/upstream_model_id`

But record the resolved `provider_offering_id` internally.

### OpenAI-compatible endpoint

Accept flexible client-facing aliases, but resolve them through the alias table before dispatch.

Recommended behavior:

- request body `model` is an alias input
- handler resolves alias -> `provider_offering`
- pricing and budget checks run against resolved offering
- usage records store offering identity and family identity
- response may return the client alias or canonical route depending on compatibility mode

## Usage Accounting Recommendation

Record both layers on every token usage row:

- `provider_offering_id` for billing truth
- `model_family_id` for reporting rollups

Recommended additional denormalized fields:

- `provider_account_name_snapshot`
- `upstream_model_id_snapshot`
- `client_alias_snapshot`
- `logical_model_slug_snapshot`

This keeps historical reports stable even if aliases or display names change later.

## Migration From Current Structure

### Current structure

- `model_providers` = provider accounts
- `provider_models` = enabled provider/model rows with pricing

### Proposed evolution

- keep `model_providers`, but treat it explicitly as `provider_accounts`
- evolve `provider_models` into `provider_offerings`
- add `model_families`
- add `model_aliases`

### Transitional approach

Phase 1:

- keep current `provider_name/model_id` API contract
- add `model_family_id` to `provider_models`
- add alias resolution only for OpenAI-compatible endpoint

Phase 2:

- add `provider_offering_id` to usage rows
- snapshot both offering and family metadata
- stop relying on string parsing for pricing attribution

Phase 3:

- migrate all internal resolution flows to offering IDs first, strings second
- reserve string model names for external compatibility only

## Impact On Current Code

The following parts of the codebase would benefit most:

- `internal/platform/llm/registry.go`
  Today resolves from a string key and assumes `provider/model` semantics.

- `internal/chat/message_handler.go`
  Today contains heuristics for raw upstream model IDs when recording usage.

- `internal/openaicompat/handler.go`
  Should treat `model` as an alias input rather than a canonical pricing key.

- `internal/admin/model_store.go`
  Already contains the right place to evolve pricing and enabled-model governance into offering-level records.

## Comparison To External Libraries

Provider adapter libraries commonly expose a friendly public model string while still routing through provider-specific adapters internally. That pattern is directionally correct for chatplatform, but the platform has one extra requirement those libraries often do not own directly:

- pricing and usage attribution across multiple provider routes

That is why chatplatform should not rely on a single string namespace alone. External compatibility names are useful, but they are not sufficient as the system of record.

## Recommended Decision

For future work, adopt this rule:

- **Canonical internal billing identity = provider offering**
- **Canonical comparison/reporting identity = logical model family**
- **Canonical external compatibility identity = alias**

This preserves flexibility without losing cost correctness.

## Open Questions

1. Should aliases be globally unique, or namespaced by endpoint type?
2. Should a bare alias like `gpt-4o` be allowed if multiple providers expose it?
3. Should admins choose a default offering per family, or should the platform require explicit provider-qualified routing?
4. Should usage dashboards default to roll up by family or by offering?
5. Should message records continue to store string `model_id`, or migrate to `provider_offering_id` plus snapshots?

## Recommendation For Now

Do not refactor the current schema immediately.

Instead:

- keep `provider_name/model_id` as the current operational route key
- stop adding more heuristics around raw model strings
- plan a future migration toward offering/family/alias separation before expanding the OpenAI-compatible endpoint and cross-provider pricing features much further
