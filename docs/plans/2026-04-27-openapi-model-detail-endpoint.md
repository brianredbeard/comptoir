# OpenAPI Spec Missing Model-Detail Endpoint Fix Plan

Created: 2026-04-27
Author: redbeard@redhat.com
Status: VERIFIED
Approved: Yes
Iterations: 0
Worktree: No
Type: Bugfix

## Summary

**Symptom:** OpenAPI spec omits `GET /openai/v1/models/{id}` — the route is mounted at `routes.go:22` but has no spec entry.
**Trigger:** Any client reading the OpenAPI spec sees no model-detail endpoint.
**Root Cause:** `internal/platform/openapi/spec.go:64` — the paths map lists three OpenAI-compat endpoints but omits the fourth (`/models/{id}`). The existing `pathItem` helper only supports a single response code, so the 404 case can't be expressed with it.

## Investigation

- `routes.go:22` mounts `GET /models/*` → `HandleGetModel`
- `spec.go:61-63` lists `/chat/completions`, `/responses`, `/models` — no `/models/{id}`
- `HandleGetModel` (handler.go:291-349) returns 200 with `ModelDetailResponse` or 404 via `oaiproto.WriteError` when `core.ErrModelNotFound`
- The existing `pathItem()` helper hardcodes a single `"200"` response — the model-detail path needs both 200 and 404, so the entry must be built inline (same pattern as the `/prompts/{id}` entry at spec.go:44-48 which is already inline)
- Test at spec_test.go:33-61 lists expected paths but is also missing `/openai/v1/models/{id}` (and `/openai/v1/responses`, pre-existing)

## Fix Approach

**Chosen:** Inline map entry with 200+404 responses
**Why:** Matches the existing inline pattern used for `/prompts/{id}`. Keeps helpers simple — no need to complicate them for a one-off case.

**Files:** `internal/platform/openapi/spec.go`, `internal/platform/openapi/spec_test.go`
**Strategy:** Add `/openai/v1/models/{id}` path entry inline with GET method, 200 and 404 responses, tagged `openai-compat`. Add path parameter description. Update test expected paths.
**Tests:** Update `spec_test.go` expected paths list; add subtest verifying 200+404 response structure.

## Progress

- [x] Task 1: Fix — add endpoint + update tests
- [x] Task 2: Verify — full test suite + vet
      **Tasks:** 2 | **Done:** 2

## Tasks

### Task 1: Fix — Add model-detail endpoint to spec + tests

**Objective:** Add `GET /openai/v1/models/{id}` to spec with 200+404 responses; update test expected paths and add response structure test.
**Files:** `internal/platform/openapi/spec.go`, `internal/platform/openapi/spec_test.go`
**TDD:** Update test expected paths to include `/openai/v1/models/{id}` → verify FAILS → add spec entry → verify PASS
**Verify:** `go test ./internal/platform/openapi/...`

### Task 2: Verify

**Objective:** Full test suite + Go quality checks
**Verify:** `go test ./internal/platform/openapi/... && go vet ./internal/platform/openapi/...`
