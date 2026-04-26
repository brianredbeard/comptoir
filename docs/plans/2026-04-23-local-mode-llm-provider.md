# LOCAL Mode LLM Provider Configuration

Created: 2026-04-23
Status: REJECTED
Approved: No
Type: Feature
Closed: 2026-04-25
Rejection Reason: LOCAL mode formally deprecated. The real goal (easy developer startup) is an environment/bootstrap problem, not a runtime-mode problem. Standardizing on STANDARD mode with containerized local infra (podman compose) gives one provider config system, one auth model, one pricing path, and fewer conditionals throughout the codebase.

## Summary

**Goal:** Allow LOCAL mode to configure and use LLM providers without the admin console or Postgres-backed provider registry.

**Problem:** The current provider registry (`internal/platform/llm/registry.go`) stores provider credentials and enabled models in Postgres tables (`admin_providers`, `provider_models`). LOCAL mode uses SQLite and has no admin console, so there is no way to configure an AI provider — making chat nonfunctional.

**Approach:** Add env-var-based provider configuration that bypasses the database registry. LOCAL mode reads provider config from environment variables at startup and creates an in-memory registry. STANDARD/SCALED continue using the database registry unchanged.

## Proposed Configuration

```bash
# Required for chat in LOCAL mode
CHATPLATFORM_LLM_PROVIDER=openai          # openai, anthropic, ollama, vllm, ramalama
CHATPLATFORM_LLM_API_KEY=sk-...           # Provider API key (not needed for ollama/ramalama)
CHATPLATFORM_LLM_BASE_URL=                # Custom endpoint (required for ollama/vllm/ramalama)
CHATPLATFORM_LLM_MODEL=gpt-4             # Default model ID

# Optional
CHATPLATFORM_LLM_MODEL_NAME=GPT-4        # Display name in model picker
CHATPLATFORM_LLM_MAX_TOKENS=4096         # Max context tokens
```

## Tasks

### Task 1: Env-var-based provider for LOCAL mode

- Create `internal/platform/llm/env_registry.go` — reads env vars, creates a single-provider in-memory registry satisfying the same interface as the DB registry
- Wire in `cmd/server/main.go` for LOCAL mode: if `CHATPLATFORM_LLM_PROVIDER` is set, create env registry instead of nil
- Model picker should show the configured model
- Chat should work end-to-end with the configured provider

### Task 2: Ollama/ramalama zero-config detection

- If `CHATPLATFORM_LLM_PROVIDER` is not set, probe common local endpoints:
  - `http://localhost:11434` (Ollama)
  - `http://localhost:8080` (ramalama)
- If found, auto-configure with discovered models
- Log: "Detected Ollama at localhost:11434 with models: llama3, codellama"

### Task 3: LOCAL mode setup guide update

- Update `docs/guides/local-mode.md` with provider configuration examples
- Add examples for: OpenAI, Anthropic, Ollama, ramalama/vLLM
- Document the auto-detection behavior

## Risks

| Risk | Impact | Mitigation |
|------|--------|------------|
| API key in env var visible in process list | Medium | Document: use `.env` file, not shell export. Future: add `CHATPLATFORM_LLM_API_KEY_FILE` for file-based secrets |
| Multiple models per provider needed | Low | Start with single model, add `CHATPLATFORM_LLM_MODELS=model1,model2` later |
| Ollama model list changes at runtime | Low | Re-probe on model picker open, not just at startup |

## Definition of Done

- LOCAL mode with `CHATPLATFORM_LLM_PROVIDER=openai` and valid API key can send and receive chat messages
- Model picker shows the configured model
- Ollama auto-detection works when Ollama is running locally
- No changes to STANDARD/SCALED provider registry behavior
