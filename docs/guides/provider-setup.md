# Provider Setup Guide

Chat Platform supports multiple AI model providers. This guide covers configuring each provider type.

## Provider Types

| Provider | Auth | Use Case |
|----------|------|----------|
| **OpenAI** | API Key | GPT-4o, GPT-4, GPT-3.5 |
| **Anthropic** | API Key | Claude Opus, Sonnet, Haiku |
| **Google Gemini** | API Key | Gemini models via AI Studio |
| **Google VertexAI** | Service Account JSON | Gemini via Google Cloud (enterprise) |
| **vLLM** | None / API Key / OAuth2 | Self-hosted inference at scale |
| **ramalama** | None | Local models on your machine |
| **Custom** | API Key + Base URL | Any OpenAI-compatible endpoint |

## Quick Setup

### Cloud Providers (OpenAI, Anthropic, Gemini)

1. Get an API key from the provider's dashboard
2. **Admin** > **Providers** > **Add Provider**
3. Select the provider type, enter name + API key
4. Test connection — models are discovered automatically
5. Enable the models you want users to access

### Local Models (ramalama)

See [ramalama Provider Setup](ramalama-provider-setup.md) for the full walkthrough.

```bash
ramalama pull tinyllama
ramalama serve -p 8888 tinyllama
# Then add via wizard: endpoint = http://localhost:8888/v1
```

### Self-Hosted (vLLM)

```bash
# Start vLLM server
python -m vllm.entrypoints.openai.api_server \
  --model meta-llama/Llama-3-8B --port 8000

# Then add via wizard: endpoint = http://your-server:8000/v1
```

vLLM supports three auth methods:
- **None** — open access (internal networks)
- **API Key** — shared secret
- **OAuth2/OIDC** — enterprise SSO integration

### Custom OpenAI-Compatible

Any server implementing the [OpenAI API spec](https://platform.openai.com/docs/api-reference) works:
- Ollama (`http://localhost:11434/v1`)
- LocalAI
- LiteLLM proxy
- Nebius, Together, Groq, etc.

## Model Governance

After adding a provider, configure which models are available to users:

- **Enable/disable models** — only enabled models appear in the chat model picker
- **Context limits** — per-model or provider-default token limits, enforced server-side
- **Display names** — user-friendly names instead of model IDs
- **Refresh models** — re-discover models without re-entering credentials

## Pricing Requirements For Chargeback

Usage accounting now rejects chat requests for models that do not have explicit pricing configured.

- Set both `cost_per_input_token` and `cost_per_output_token` for every enabled model.
- Use explicit `0` values for intentionally free or internally hosted models.
- Blank pricing fields are treated as unconfigured and will block usage.

## Cost Center Precedence

Usage rows derive `cost_center` in this order:

1. Workspace cost center
2. User default cost center
3. Unassigned (`NULL`)

## Credential Storage

Credentials are stored securely:

1. **Vault** (preferred) — stored at `secret/data/chatplatform/providers/{name}`
2. **Encrypted DB** (fallback) — AES-256-GCM encrypted in the `model_providers` table

Set `CHATPLATFORM_VAULT_ADDR` and `CHATPLATFORM_VAULT_TOKEN` for Vault. Otherwise, set `CHATPLATFORM_ENCRYPTION_KEY` (64-char hex string) for the DB fallback:

```bash
# Generate a key
openssl rand -hex 32

# Add to .env.dev
CHATPLATFORM_ENCRYPTION_KEY=<your-64-char-hex-key>
```

## Architecture

The Go server uses [mozilla-ai/any-llm-go](https://github.com/mozilla-ai/any-llm-go) to call provider APIs directly via HTTP — no Python sidecar needed for chat. Providers are configured via the Admin wizard, credentials stored in Vault or encrypted DB, and any-llm-go handles format differences between provider APIs.

**Note:** The Python sidecar (`ai-sidecar/`) is still used for **RAG** (document embeddings and retrieval). It's no longer needed for chat.
