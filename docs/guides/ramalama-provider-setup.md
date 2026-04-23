# Setting Up ramalama as a Provider

This guide covers running a local AI model with [ramalama](https://github.com/containers/ramalama) and configuring it as a provider in Chat Platform.

## Prerequisites

- macOS with Apple Silicon (M1/M2/M3/M4) or Intel
- [ramalama](https://github.com/containers/ramalama/blob/main/docs/MACOS_INSTALL.md) installed
- `llama-run` available (from `brew install llama.cpp`, or built from [source](https://github.com/ggml-org/llama.cpp) with `-DGGML_METAL=ON` for GPU)
- Chat Platform server running

## 1. Pull and Serve a Model

```bash
# Pull a model (Ollama format)
ramalama pull tinyllama

# Start the OpenAI-compatible API server
ramalama serve -p 8888 tinyllama
```

The server starts on `http://localhost:8888` with Metal GPU acceleration. You'll see output confirming the Metal backend loaded:

```
ggml_metal_device_init: GPU name: MTL0
main: server is listening on http://0.0.0.0:8888
```

Verify it works:

```bash
curl http://localhost:8888/v1/models
```

### Other Models

```bash
ramalama pull granite-code:3b    # Red Hat Granite for code
ramalama pull mistral:7b         # Mistral 7B
ramalama pull llama3:8b          # Meta Llama 3 8B
```

### Port Selection

The Chat Platform server uses port 8080 by default. Pick a different port for ramalama (e.g., 8888, 8000, 11434).

## 2. Start the Chat Platform Server

The Go server connects directly to ramalama via any-llm-go — no Python sidecar needed for chat.

```bash
./chatplatform-server
# or: go run ./cmd/server
```

The server loads `.env.dev` automatically.

## 4. Configure via Admin Wizard

1. Sign in as an admin user
2. Navigate to **Admin** > **Providers** tab
3. Click **Add Provider**

### Step 1 — Select Provider Type

Select **ramalama** from the provider type cards.

### Step 2 — Credentials

| Field | Value |
|-------|-------|
| Provider Name | `Local ramalama` (or any descriptive name) |
| Endpoint URL | `http://localhost:8888/v1` |

No authentication is needed for local ramalama — the auth section is omitted for this provider type.

### Step 3 — Test Connection

The wizard auto-tests the connection and discovers available models. You should see:

- Green check: "Connection successful"
- Model list: `tinyllama:latest` (or whichever model you're serving)

If the test fails, verify ramalama is running and the endpoint URL is correct.

### Step 4 — Configure Models

- Check the models you want to enable
- Set **Display Name** (e.g., "TinyLlama" instead of `tinyllama:latest`)
- Set **Max Context** tokens (TinyLlama supports 2048)
- Set the **Default Context Limit** at the top
- **Set pricing to `0`** — for local models that should remain billable at zero cost, configure explicit `0` token rates. Do not leave pricing fields blank; blank rates are treated as unconfigured.

Click **Save** to create the provider.

## 5. Chat with Your Model

1. Go to **Chat**
2. Click the model picker dropdown
3. Select your ramalama model (e.g., `Local ramalama / TinyLlama`)
4. Start a conversation

Messages stream in real-time through: **Browser → Go API (SSE) → gRPC sidecar → ramalama → llama.cpp (Metal GPU)**

## Architecture

```
┌─────────┐     ┌──────────────┐     ┌──────────────┐
│ Browser │────▶│ Go API :8080 │────▶│ ramalama     │
│  (SSE)  │◀────│ (any-llm-go) │◀────│   :8888      │
└─────────┘     └──────────────┘     └──────────────┘
                       │                    │
                  PostgreSQL            llama.cpp
                  berstuk:5432       (Apple Metal GPU)
```

**Simplified:** The Python sidecar is eliminated for chat. The Go server uses mozilla-ai/any-llm-go to call provider APIs directly.

## Troubleshooting

### "llama-run: command not found"

ramalama needs `llama-run` from llama.cpp:

```bash
brew install llama.cpp
```

If Homebrew's version doesn't include `llama-run`, build from source:

```bash
cd /tmp && git clone --depth 1 https://github.com/ggml-org/llama.cpp
cd llama.cpp && cmake -B build -DGGML_METAL=ON
cmake --build build --target llama-run -j$(sysctl -n hw.ncpu)
sudo cp build/bin/llama-run /usr/local/bin/
```

### "invalid argument" with colon in model path

This is a known issue with `llama-run` and Ollama-style model names (e.g., `tinyllama:latest`). Use `ramalama serve` (which uses `llama-server`) instead of `ramalama run`.

### Streaming returns empty

Ensure both services are running:

```bash
lsof -i :8080   # Go API
lsof -i :8888   # ramalama
```

Check server logs for provider errors. The Go server calls ramalama directly — no sidecar needed.

### Context limit exceeded

ramalama models have fixed context windows (TinyLlama: 2048 tokens). Set the max context in the wizard's Step 4 to match. The server rejects messages exceeding this limit with a clear error.

## Running Multiple Models

Serve different models on different ports:

```bash
ramalama serve -p 8888 tinyllama &
ramalama serve -p 8889 granite-code:3b &
```

Add each as a separate provider in the wizard, or add multiple ports under one provider by configuring the sidecar with multiple endpoints.
