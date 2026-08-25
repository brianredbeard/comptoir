# Comptoir Single-Host Deployment on berstuk (ROCm) Design

Created: 2026-08-24
Status: Draft
Author: Claude (Opus 4.8) with Brian 'redbeard' Harrington
Scope: Deployment architecture — full comptoir stack on one GPU host via rootless podman quadlets

## Summary

Deploy the complete comptoir (chatplatform) stack — API server, Postgres/pgvector,
SpiceDB, Keycloak, Vault, and the RAG sidecar — onto a single host (**berstuk**,
`192.168.137.20`) as **rootless podman quadlets**, using the host's established
**`/srv/containers/<service>`** convention for durable storage. GPU inference is
provided by the host's **existing Ollama** service (registered as an
OpenAI-compatible provider); RAG embeddings run on the **AMD Radeon AI PRO R9700
(gfx1201 / RDNA4)** GPU via a ROCm-enabled sidecar image.

The deliverable is not just running infrastructure but **repeatable documentation**:
a deployment guide describing how to stand up comptoir on any host using this
opinionated `/srv` layout, with an explicit account of why the layout is
**congruent with SELinux enforcing mode**, which is what makes day-2 management
low-friction.

## Target Host: verified facts

Probed 2026-08-24 over SSH (`bharrington@berstuk`):

| Property | Value |
|---|---|
| OS | Fedora 43, kernel 7.1.3, SELinux enforcing |
| GPU | AMD Radeon AI PRO R9700, **gfx1201** (RDNA4/Navi 48), 32 GB VRAM |
| ROCm | No host rpm; ROCm userspace delivered via container images (comfyui runs `:rocm7`) |
| GPU devices | `/dev/kfd` (render 666), `/dev/dri/{card0,card1,renderD128,renderD129}` |
| User | `bharrington` uid 1000, in groups `video`(39), `render`(105), `podman`(1001) |
| podman | 5.8.4 rootless, **Linger=yes** (user-systemd survives logout) |
| Storage | `/srv/containers` root:podman, `drwxrwsr-x` (setgid), group-writable; `/srv/models -> /mnt/bcache0/models`; 361 GB free on `/` |
| Existing services | 33 under `/srv/containers` (forgejo, quay, comfyui, postgres, ollama, traefik, …) |
| Existing inference | **Ollama** host systemd service on `:11434` serving 8 models (llama3.1, gpt-oss:20b, qwen3:32b, gemma3:27b, qwen3-coder:30b, phi4:14b, deepseek-r1:32b, mistral:7b) |
| Images already local | `pgvector:pg16`, `authzed/spicedb`, `authzed/zed`, `keycloak:latest`, `rocm/pytorch:rocm6.4.4…pytorch2.5.1`, `vllm/vllm-openai-rocm:gemma4` |
| Host ports in use | 22,53,3000,3080,5432,5900,**8080**,8188,8225,8443,9000,9001,9090,**11434**,… |
| Host ports free | **8180, 8200, 50051, 50052, 8000** |

Proven GPU-passthrough incantation (from the working `comfyui.container` on this host):

```ini
AddDevice=/dev/kfd
AddDevice=/dev/dri
GroupAdd=39            # video
GroupAdd=105           # render
SecurityLabelDisable=true
PodmanArgs=--ipc=host --cap-add=SYS_PTRACE --security-opt=seccomp=unconfined
Environment=HSA_OVERRIDE_GFX_VERSION=12.0.1
Environment=HIP_VISIBLE_DEVICES=0
```

## Design Goals

1. Full comptoir stack running on berstuk as rootless user-systemd quadlets, started at boot via linger.
2. All durable state under `/srv/containers/chatplatform/` following the host convention (group `podman`, setgid, `:Z` relabeled).
3. GPU used for RAG embeddings; LLM inference served by the pre-existing Ollama with no new inference infrastructure.
4. No secrets baked into unit files — rootless podman secrets throughout.
5. Runs cleanly under **SELinux enforcing** with no custom policy modules and no host relabeling beyond `:Z`.
6. A reusable deployment guide + SELinux-congruence rationale as a first-class artifact.

## Non-Goals

- **vLLM on gfx1201 is out of scope.** Ollama is the chosen backend. A vLLM-on-RDNA4 de-risk spike is noted as future work only.
- No Kubernetes/OpenShift; this is single-host podman.
- No changes to application authz/business logic — config and deployment only.
- No multi-host HA and no public TLS/ACME yet — traefik fronts the stack over **HTTP** for now; TLS termination is a documented later step.

## Architecture

### Topology

Everything — including the Go API server — runs on berstuk. The laptop is only a
browser/SSH client. All inter-service traffic stays on a dedicated
`chatplatform.network` podman network. **Nothing is host-published except the
existing traefik reverse proxy**, which fronts the entire stack on a single
hostname (`comptoir.berstuk.lan`) with path-prefix routing — so every request
exercises the proxy hop (`X-Forwarded-*`, OIDC-behind-proxy, secure cookies).

```
                    laptop browser
                         │  http://comptoir.berstuk.lan/            (SPA + /api → api)
                         │  http://comptoir.berstuk.lan/auth/...    (OIDC → keycloak)
                         ▼
┌──────────────────────── berstuk (rootless podman, SELinux enforcing) ─────────────────────────┐
│   ┌──────────┐  traefik (file provider, :80/:443) — the ONLY host-published service            │
│   │ traefik  │──┐  Host(comptoir.berstuk.lan) && PathPrefix(/auth) ▶ chatplatform-keycloak:8080│
│   └──────────┘  └  Host(comptoir.berstuk.lan)                      ▶ chatplatform-api:8080      │
│  chatplatform.network (internal — traefik joins it)                                             │
│   ┌───────────┐  ┌─────────┐  ┌──────────┐  ┌────────┐  ┌────────────────────┐                  │
│   │ postgres  │◀─│ spicedb │  │ keycloak │  │ vault  │  │ sidecar (ROCm/GPU)  │                  │
│   │ pgvector  │  └─────────┘  │ /auth    │  └───┬────┘  └─────────┬──────────┘                  │
│   └─────┬─────┘               └────┬─────┘      │                 │                             │
│         │        ┌─────────────────┴────────────┴─────────────────┘                            │
│         └───────▶│ chatplatform-api (Go)  ── host.containers.internal:11434 ▶ Ollama (host svc) │
│                  └──────────────────────────────────────────────────────────────────────────┘  │
└─────────────────────────────────────────────────────────────────────────────────────────────────┘
```

### Storage layout (`/srv/containers/chatplatform/`)

Created once with the host convention (`root:podman`, `chmod g+s`):

```
/srv/containers/chatplatform/
├── postgres/data/         # PGDATA — app, spicedb, and keycloak databases (:Z)
├── vault/
│   ├── config/            # vault.hcl (file storage backend, :Z or :ro,Z)
│   └── data/              # durable Vault storage (:Z)
├── keycloak/import/       # realm export JSON (:ro,Z) — data itself lives in Postgres
├── spicedb/schema.zed     # loaded on first boot (:ro,Z)
├── sidecar/hf-cache/      # embedding model cache (:Z); large weights may symlink to /srv/models
└── secrets/               # 0600 source files, imported as podman secrets, then removable
```

### Components

All are `.container` quadlets in `~/.config/containers/systemd/`, ordered with
`After=`/`Requires=`, health-gated where the image supports it.

1. **chatplatform-postgres** — `pgvector:pg16` (local). PGDATA bind →
   `/srv/containers/chatplatform/postgres/data:Z`. `init.sql` creates the app DB,
   `chatplatform_spicedb`, and `keycloak` DBs + roles. DB password from a podman
   secret. Internal only.
2. **chatplatform-spicedb** — `authzed/spicedb`. Postgres datastore; migration +
   schema write run as `[email protected]` oneshots (or an
    exec-once init) so first boot is self-contained. Preshared key from secret.
   Internal only.
3. **chatplatform-keycloak** — `keycloak:latest`, **Postgres-backed**
   (`KC_DB=postgres`) for durability instead of ephemeral H2. Realm imported from
   `keycloak/import`. Served **under a path prefix** via
   `KC_HTTP_RELATIVE_PATH=/auth` (Keycloak's supported reverse-proxy pattern) with
   `KC_PROXY_HEADERS=xforwarded` and `KC_HOSTNAME=http://comptoir.berstuk.lan/auth`
   so OIDC issuer/redirect URLs are correct behind traefik. **Not host-published**
   — reached only through traefik.
4. **chatplatform-vault** — `hashicorp/vault` (**needs pull**). **Durable file
   storage backend** at `/srv/containers/chatplatform/vault/data`, config at
   `…/vault/config/vault.hcl`. Sealed on each restart → a documented
   `vault-unseal` helper (unseal keys stored out-of-band, e.g. in the host
   keyring/`pass`, never in the repo). Internal only. KV v2 mounted at `secret/`.
5. **chatplatform-sidecar** — **new ROCm image** built on `rocm/pytorch:6.4.4`
   (local). `CHATPLATFORM_RAG_LOCAL_BACKEND=torch` on ROCm (reliable AMD path);
   GPU passthrough per the comfyui incantation; HF cache bind. Mandatory
   `CHATPLATFORM_SIDECAR_AUTH_TOKEN` from a secret (the image refuses to start
   without token or mTLS). Internal only — port not host-published.
6. **Inference: existing host Ollama.** No new container. Registered at runtime as
   an OpenAI-compatible provider with base URL
   `http://host.containers.internal:11434/v1`. Model IDs from `ollama list`.
   Provider go-live requires pricing set + gateway ReBAC tuples seeded
   (seed-on-create already exists) — a runbook checklist item.
7. **chatplatform-api** — Go server, **built from source on berstuk**. All env →
   internal hostnames; `GATEWAY_KEY_HMAC_SECRET`, DB password, spicedb token,
   sidecar token, vault token via podman secrets. `CHATPLATFORM_EXTERNAL_URL=http://comptoir.berstuk.lan`
   and the OIDC issuer (`…/auth/realms/chatplatform`) aligned with the proxied
   Keycloak URL. Trusts proxy-forwarded headers so redirect URLs/cookies are built
   from the external host. **Not host-published** — reached only through traefik at
   `chatplatform-api:8080` on the shared network.

8. **traefik** — the host's existing reverse proxy (static config staged at
   `/srv/containers/traefik/traefik.yml`, **not yet running**). This deployment
   installs its quadlet if absent, joins it to `chatplatform.network`, and drops a
   file-provider dynamic config routing `comptoir.berstuk.lan` to the api
   (catch-all) and `/auth` to Keycloak. traefik's `:80`/`:443` are the only
   host-published ports. HTTP (`web` entrypoint) for now; TLS/ACME is a documented
   later option.

### Networking & exposure (via traefik)

- Dedicated `chatplatform.network` (`.network` quadlet); every service joins it,
  **including traefik**, so the proxy resolves backends by container name.
- **Only traefik is host-published** (`:80`, and `:443` later). Postgres, SpiceDB,
  Vault, the sidecar, Keycloak, and the API are all internal.
- **Single-host path-prefix routing** on `comptoir.berstuk.lan` (file-provider
  dynamic config in `/srv/containers/traefik/dynamic/chatplatform.yml`):
  - `Host(comptoir.berstuk.lan) && PathPrefix(/auth)` → `chatplatform-keycloak:8080`
    (higher priority)
  - `Host(comptoir.berstuk.lan)` → `chatplatform-api:8080` (catch-all)
- **Proxy correctness (the point of routing through traefik):** the API and
  Keycloak trust `X-Forwarded-Proto/Host/For`; Keycloak runs under
  `/auth` (`KC_HTTP_RELATIVE_PATH`) with `KC_PROXY_HEADERS=xforwarded`; the API's
  `CHATPLATFORM_EXTERNAL_URL` and OIDC issuer are built from
  `http://comptoir.berstuk.lan`. All redirect URLs, issuer, and cookies derive from
  the single external hostname.
- Ollama reached via `host.containers.internal:11434` (podman host gateway) — the
  API talks to the host service without exposing the sidecar or DB.
- DNS/hosts: `comptoir.berstuk.lan` must resolve to berstuk (LAN DNS or the
  laptop's `/etc/hosts`) — a documented prerequisite.
- traefik is currently **staged but not running**; bringing it up (its own quadlet)
  is a prerequisite step this deployment performs if it is absent.

### Secrets (rootless podman secrets)

`podman secret create` for: `chatplatform-db-password`,
`chatplatform-gateway-hmac`, `chatplatform-spicedb-token`,
`chatplatform-sidecar-token`, `chatplatform-vault-token`. Referenced in units via
`Secret=<name>,type=env,target=ENV_VAR`. Source files under
`…/chatplatform/secrets/` are `0600` and deleted after import. Nothing sensitive
in unit files or the repo.

## SELinux Congruence (why this layout is low-friction)

The value of the `/srv/containers/<svc>` convention is that it works **under
SELinux enforcing with zero custom policy**. The deployment guide documents this
explicitly:

- **`:Z` on every bind mount** → podman relabels the host path to a private
  `container_file_t:s0:c<N>,c<M>` category set unique to that container. No
  `semanage fcontext` rules, no `restorecon` runs, no `container_use_*` booleans.
  Each container can access only its own data even if another container is
  compromised.
- **Group `podman` + setgid on `/srv/containers`** → new files inherit the group,
  so the same directory is manageable both by rootless podman and by the admin
  user without recursive `chown`, and without weakening SELinux (DAC and MAC are
  independent; the group convention is purely a UID/GID ergonomics choice).
- **`SecurityLabelDisable=true` is quarantined to GPU containers only.** ROCm
  needs `/dev/kfd` + `/dev/dri` access that conflicts with per-container labeling;
  disabling the label is scoped to the sidecar (and, if ever added, vLLM) and
  documented as the one deliberate exception. Every non-GPU service keeps full
  SELinux confinement.
- **Rootless + user-systemd + linger** → the whole stack is ordinary
  `systemctl --user` units owned by an unprivileged user, with SELinux confining
  each container. Management is `systemctl --user status/restart <svc>` — no root,
  no policy edits.

Net: adding or moving a service is "make the `/srv/containers/<svc>` dir with the
group/setgid, write a quadlet with `:Z` mounts, `daemon-reload`, start" — SELinux
stays enforcing and silent throughout.

## Deliverables

1. **Quadlets** (repo `deploy/quadlet/` variants or a `deploy/berstuk/` set):
   network + postgres, spicedb, keycloak, vault, sidecar, api — with `/srv` bind
   mounts, podman secrets, health checks, and GPU passthrough on the sidecar. Plus
   a **traefik** quadlet (if not already installed) joined to `chatplatform.network`.
2. **ROCm sidecar image**: new `ai-sidecar/Dockerfile.rocm` (base
   `rocm/pytorch:6.4.4`), torch-ROCm embeddings, same gRPC contract/auth.
3. **Bootstrap script** (`deploy/berstuk/bootstrap.sh` or extended dev scripts):
   idempotent — create `/srv` dirs with group/setgid, import podman secrets,
   rsync config, build api + sidecar images, install quadlets, `daemon-reload`,
   start units in order, wait for health.
4. **Vault init/unseal helper** + documented key handling.
5. **Provider registration runbook**: register host Ollama, set pricing, confirm
   gateway tuples seeded, smoke-test a completion.
6. **traefik dynamic config** (`/srv/containers/traefik/dynamic/chatplatform.yml`):
   file-provider routers + services for the single-host path-prefix routing, plus
   traefik bring-up if the proxy is not yet running.
7. **Deployment guide** (`docs/guides/comptoir-single-host-deployment.md`):
   the `/srv` convention, the SELinux-congruence rationale above, the traefik proxy
   wiring, step-by-step bring-up, and day-2 ops (`systemctl --user`, unseal,
   backups of `/srv`).

## Risks & Mitigations

| Risk | Impact | Mitigation |
|---|---|---|
| ROCm sidecar image doesn't embed cleanly on gfx1201 | Embeddings CPU-only or broken | Base on the already-working `rocm/pytorch:6.4.4`; verify with a torch `is_available()` probe before wiring; CPU fallback keeps RAG functional |
| Vault sealed after restart blocks gateway-key ops | Gateway-key mint/validate fails post-reboot | Documented unseal helper; consider a boot-time systemd unit that unseals from the host keyring |
| OIDC/redirect breakage behind the proxy | Login fails from laptop | `KC_HTTP_RELATIVE_PATH=/auth` + `KC_PROXY_HEADERS=xforwarded`; API trusts `X-Forwarded-*`; single source of truth = `http://comptoir.berstuk.lan`; verify issuer/redirect via `/.well-known/openid-configuration` through traefik |
| Host port collisions (5432/8080/11434 busy) | Container won't publish | Everything internal on `chatplatform.network`; only traefik publishes `:80`/`:443`; nothing rebinds a busy host port |
| traefik not running / no DNS for `comptoir.berstuk.lan` | Nothing reachable | Bring-up installs/starts the traefik quadlet if absent; deployment guide documents the DNS/`/etc/hosts` prerequisite and a `curl -H "Host: comptoir.berstuk.lan"` smoke test |
| Path-prefix routing to Keycloak misconfigured | Auth 404s under `/auth` | Use Keycloak's native `KC_HTTP_RELATIVE_PATH`; router `/auth` prefix at higher priority than the api catch-all |
| GPU VRAM contention (comfyui + ollama + sidecar on one 32 GB card) | OOM under concurrent load | Embeddings are light (MiniLM); document `HIP_VISIBLE_DEVICES` and not running heavy comfyui jobs concurrently with large Ollama models |
| Building api/sidecar images on berstuk is slow/first-run heavy | Long bring-up | Bases already local; `TimeoutStartSec` raised on first boot; images cached thereafter |

## Open Questions (resolved)

- Inference backend → **existing host Ollama** (probed serving 8 models on gfx1201).
- Vault durability → **file storage backend** with documented unseal.
- vLLM → **deferred / non-goal** (RDNA4 support unproven; Ollama suffices).
- External exposure → **through the host traefik**, single host
  `comptoir.berstuk.lan` with path-prefix routing (`/auth` → Keycloak), HTTP now,
  TLS later.

## Testing / Verification

- Config/quadlet/Dockerfile/script work falls under the TDD config exception.
- Any real code (e.g. a sidecar GPU/embeddings health probe, a bootstrap
  idempotency helper) is written test-first.
- End-to-end acceptance: `systemctl --user` all-green; `/healthz` 200 on `:8081`;
  Keycloak login from laptop; a chat completion routed through the Ollama provider;
  a document ingest producing GPU-computed embeddings in pgvector; a gateway-key
  mint round-trip through durable Vault.
