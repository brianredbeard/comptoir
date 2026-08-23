# Self-hosted Gitea Actions runner (OpenShift)

Runs this repo's workflows (`.github/workflows/ci.yml`, `integration.yml`) on your
own cluster via [`act_runner`](https://gitea.com/gitea/act_runner). No GitHub.

## What it is

`act_runner` polls Gitea for jobs and executes each in a container. The
integration workflow uses `docker compose` to stand up Postgres/SpiceDB/Keycloak,
so the runner needs a container runtime — provided by the **Docker-in-Docker
(DinD) sidecar** in `runner.yaml`.

## Prerequisites / decisions you must make

1. **Enable Gitea Actions** for the repo (Gitea: repo → Settings → Actions).
2. **Registration token** — Gitea → repo (or org) → Settings → Actions → Runners →
   *Create new runner* → copy the token into the `act-runner-token` Secret in
   `runner.yaml` (and set `instance` to your Gitea web URL).
3. **Privileged SCC for DinD.** OpenShift blocks privileged pods by default. Grant
   the runner's ServiceAccount the `privileged` SCC (or a custom SCC allowing
   `privileged: true`):

   ```
   oc create namespace chatplatform-ci
   oc adm policy add-scc-to-user privileged -z act-runner -n chatplatform-ci
   ```

   If policy forbids privileged DinD, alternatives: a rootless-Docker/Sysbox
   runner image, or a dedicated (non-OpenShift) runner VM with Docker. DinD is the
   simplest that supports `docker compose`.
4. **Actions egress.** `actions/checkout` / `actions/setup-go` are fetched from
   `github.com` by default (`DEFAULT_ACTIONS_URL`). If egress to github.com isn't
   allowed, mirror those actions internally and repoint `DEFAULT_ACTIONS_URL`.

## Deploy

```
oc apply -f deploy/ci/gitea-act-runner/runner.yaml
oc logs -f deploy/act-runner -n chatplatform-ci   # expect "runner registered successfully"
```

The runner then appears under Gitea → Settings → Actions → Runners, and the
`integration.yml` workflow (currently `workflow_dispatch`) can be triggered.

## Validation checklist

- Runner shows **Idle/Online** in Gitea.
- Trigger **Integration** (workflow_dispatch). First run is the real validation
  of the compose orchestration on a hosted runner — watch for Keycloak readiness
  timing; bump the wait loop in `integration.yml` if needed.
- On green, flip `integration.yml`'s trigger from `workflow_dispatch` to
  `push`/`pull_request`.

## Notes

- The step sequence the workflow runs (fresh Postgres + init.sql → SpiceDB
  migrate/serve → Keycloak import → `make migrate` → `zed schema write` →
  `make test-coverage-all`) has been validated locally against a fresh podman
  stack (merged coverage 63.8%). What a hosted run additionally proves is the
  `docker compose` packaging + runner environment.
- `capacity: 1` runs one job at a time; raise it if the node has resources.
