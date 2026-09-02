# TM-007 — Audit tamper-evidence + least-privilege DB role (design)

**Status:** design (read-only research; no code changed). Awaiting decisions on the open questions in §7 before implementation.

**Finding (TM-007, with TM-034 grant sub-item):** the audit log has no tamper-evidence, and the dev application DB role holds blanket `GRANT ALL` (`deploy/dev/postgres/init.sql:11,21-23`). A compromised app DB role can silently `UPDATE`/`DELETE` audit history. The new `step_up_states` table (`internal/platform/db/migrations/000055_step_up_states.up.sql`) inherits the same over-privilege.

**Two independent problems, two independent mitigations:**
1. **Detect** tampering after the fact even if the attacker has write access → cryptographic tamper-evidence on rows (§1).
2. **Prevent** the app role from mutating/deleting audit rows in the first place → least-privilege, append-only DB grants (§2).

They are complementary: (2) raises the bar (attacker needs more than the runtime role), (1) makes any successful tamper *provable* (detects the case where the attacker escalated past the role, e.g. compromised the owner/migration role or the DB superuser). Ship both.

---

## 0. Current state (cited)

**Event schema** — `internal/audit/types.go:10-20`:
`Timestamp, ActorID, ActorType, Action, ResourceType, ResourceID, Detail json.RawMessage, IPAddress net.IP, TraceID`.

**Table** — `internal/platform/db/migrations/000008_create_audit_log.up.sql:2-14`:
```
audit_log (
  id BIGSERIAL, timestamp TIMESTAMPTZ, actor_id, actor_type, action,
  resource_type, resource_id, detail JSONB, ip_address INET, trace_id,
  PRIMARY KEY (id, timestamp)
) PARTITION BY RANGE (timestamp);
```
Monthly partitions auto-created 0..3 months ahead. `id` is a `BIGSERIAL` on the **parent** table, so all partitions share one sequence → a single global monotonic order. (Note: sequence values are assigned at INSERT time but a txn can commit *after* a later-id txn, and rolled-back txns leave gaps — relevant to chaining, §1.)

**Write path** — `internal/audit/audit.go`:
- `Logger.Log` (`:44-60`) is **fire-and-forget, non-blocking**; drops on full buffer (`chatplatform_audit_events_dropped_total`).
- `processEvents` (`:72-102`) is a **single background goroutine per process**: buffers, flushes at 100 events or every 1s.
- `flush` (`:104-115`) calls `Store.BatchInsert`, retries once, then drops.
- `Store.Insert` / `BatchInsert` (`internal/audit/store.go:30-72`) are plain multi-row INSERTs of the 9 columns.
- Wiring: `cmd/server/main.go:351-355` — one `audit.NewStore` + one `audit.NewLogger(store, 1000)` per process.

**Read path (must not break)** — `internal/audit/store.go:74-144` `Query`, exposed at `internal/admin/handler.go:264-286` `HandleQueryAudit`; the admin `AuditStoreInterface.Query` returns `[]*audit.Event` (`:61-63`). Reads `SELECT` that 9-column set ordered by `timestamp DESC`.

**Migrations run as the runtime role.** `cmd/server/main.go:206-220` runs `db.RunMigrations` on startup using `cfg.DB.User` (default `chatplatform`); `cmd/migrate/main.go:23-33` uses `CHATPLATFORM_DB_USER` (default `chatplatform`). `db.RunMigrations` (`internal/platform/db/db.go:66-82`) is golang-migrate `m.Up()`. **Consequence:** today the runtime role *owns* every table it created → in Postgres the owner has implicit full privileges that `REVOKE` cannot remove. This is the crux of §2.

**Existing crypto/key infra we can reuse:**
- HMAC-SHA256 pattern already in-tree — `internal/auth/pat.go:70-79`: `h := hmac.New(sha256.New, key); h.Write(...); h.Sum(nil)`.
- Secret resolution — `internal/platform/vault/secrets.go:16-28` `ResolveSecret(reader, path, field, envVar)` (Vault-preferred, env fallback). `gateway_hmac_secret` already resolved at `cmd/server/main.go:149`; `encryption_key` installed via `vault.SetEncryptionKey` (`:159-161`, `internal/platform/vault/crypto.go:23-27`).
- `cmd/secrets-init/main.go:63-69` writes `encryption_key` + `gateway_hmac_secret` into Vault — the natural place to add an `audit_hmac_secret`.

---

## 1. Tamper-evidence scheme

### Alternatives

**(a) Hash chain (`prev_hash = H(canonical(prev_row))`).**
Each row stores a hash binding it to its predecessor; deletion/modification is found by re-walking the chain and recomputing. Detects modification *and* deletion (chain breaks / links dangle).
- *Cost:* every insert must read the current tail hash, then write — a read-before-write that must be **serialized** or the chain forks. Our writer is single-goroutine *per process* (`audit.go:72`) but production is multi-replica → concurrent writers to one table → naive chaining races. Serializing (advisory lock around read-tail+insert) throttles all audit writes through one lock; conflicts with the batched, high-volume, drop-on-backpressure design.
- *Keyless* → an attacker who can write rows can *recompute* a consistent chain over their edited history (unless the chain is anchored by something they can't forge). Plain H() chains only prove *internal consistency*, not authenticity; you need an external anchor (a signed checkpoint) anyway.

**(b) HMAC-signed rows (server-keyed MAC per row).**
Each row stores `row_hmac = HMAC-K(canonical(row))` where `K` lives in the app/Vault, **not in the DB**. Detects modification *and forgery of new rows*: an attacker with only the DB role cannot compute a valid MAC (no key), so any edited or injected row fails verification.
- *Cost:* zero ordering constraint, no read-before-write, works with batching and multiple replicas. Cheap (one SHA256 per row at insert).
- *Gap:* does **not** detect *deletion* — remove a row and its MAC and nothing dangles. Needs a companion mechanism for deletion.

**(c) Append-only + periodic signed checkpoints.**
Periodically write a signed checkpoint summarizing the log so far (max id, row count, and a rolling MAC over row identities/MACs up to that id). Detects deletion/truncation of anything *before* the last checkpoint (count/rolling-MAC mismatch). Alone it gives coarse, delayed detection and no per-row authenticity.

### Recommendation: **(b) + (c)** — per-row HMAC as the core, periodic signed checkpoints for deletion detection

Rationale: (b) fits this codebase's async, batched, multi-replica, drop-tolerant write path with no serialization penalty and gives strong per-row authenticity even against a DB-role attacker; its only weakness (deletion) is closed by (c). We reject (a) as the *primary* scheme because chaining forces serialization of a deliberately-unserialized hot path. (A keyed MAC-chain — folding `prev_hmac` into each row's MAC — is noted as a future upgrade in §7 if per-row+checkpoint deletion latency proves unacceptable.)

#### 1.1 New columns / table

Migration adds to `audit_log` (parent; inherited by partitions):
```sql
ALTER TABLE audit_log ADD COLUMN row_hmac BYTEA;   -- HMAC-SHA256 = 32 bytes; nullable for backfill (§3)
-- optional: ADD COLUMN hmac_key_id SMALLINT;       -- key-rotation tag (see §1.5)
```
New checkpoint table (own migration):
```sql
CREATE TABLE audit_checkpoints (
  id           BIGSERIAL PRIMARY KEY,
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  up_to_id     BIGINT NOT NULL,     -- max audit_log.id covered
  row_count    BIGINT NOT NULL,     -- COUNT(*) where id <= up_to_id
  rolling_hmac BYTEA NOT NULL,      -- HMAC-K over the ordered (id || row_hmac) of covered rows
  hmac_key_id  SMALLINT,
  checkpoint_hmac BYTEA NOT NULL    -- HMAC-K over (up_to_id||row_count||rolling_hmac) — self-authenticating
);
```

#### 1.2 Canonical row bytes (stable ordering — the load-bearing detail)

The MAC input MUST be byte-stable across write and verify. Two traps:
1. **Field order/format** — define one canonical serialization; do not use Go struct/JSON marshalling of the whole row (map/JSON key order is not guaranteed).
2. **`detail` is `JSONB`** — Postgres re-orders keys and strips whitespace, so the bytes read back are *not* the bytes written. The MAC must be computed over a **canonicalized** form of `detail` (sorted keys, no insignificant whitespace — RFC 8785 JCS or an equivalent deterministic encoder) at **both** write time and verify time. Do not MAC the raw client-supplied `detail` bytes.

Proposed canonical encoding (length-prefixed fields to avoid delimiter-injection ambiguity, all in a fixed order):
```
canonical(row) =
  u64(id) ||
  bytes(timestamp as RFC3339Nano, UTC, fixed precision) ||
  lp(actor_id) || lp(actor_type) || lp(action) ||
  lp(resource_type) || lp(resource_id) ||
  lp(canonicalJSON(detail))  ||          -- empty detail -> empty string, canonically
  lp(ip_address as canonical text or "") ||
  lp(trace_id)
```
where `lp(x) = u32(len(x)) || x`. Implement as a single exported helper (e.g. `audit.CanonicalBytes(*Event)` — note `Event` must carry `id`; add an `ID int64` field to the struct, or pass id explicitly). `row_hmac = HMAC-SHA256(K, canonical(row))`.

#### 1.3 Where the MAC is computed (concurrency / ordering)

The MAC is a **pure function of the row's own bytes** — no dependency on other rows, so concurrent inserts and multiple replicas are fine. Compute it in the writer:
- `Store.Insert` / `BatchInsert` (`internal/audit/store.go`) compute `row_hmac` per event and add it to the INSERT column list. But those methods need `id` and the key. Two options:
  - **Preferred:** compute `row_hmac` *inside* the INSERT using `INSERT ... RETURNING id`, i.e. the app assigns id? No — `id` is DB-assigned. So: use a CTE `INSERT ... RETURNING id` is not enough because we need id *inside* the MAC before commit. Instead **assign the sequence in the app is wrong**; keep DB-assigned id but compute the MAC in a DB-side generated column is impossible (no key in DB).
  - **Chosen approach:** make `id` MAC-independent — i.e. MAC over the row *excluding* `id`, and include `id` in the checkpoint's rolling hash for ordering. This lets `row_hmac` be computed in Go *before* the INSERT (no round-trip), preserving the batch path. `canonical(row)` in §1.2 then omits `u64(id)`; the checkpoint (§1.4) binds id→row_hmac. (Trade-off: per-row MAC no longer binds the id, so an attacker could swap two rows' ids; the checkpoint's ordered `(id||row_hmac)` rolling MAC detects reordering/renumbering. Acceptable.)
- Inject `K` into the `Store` via a chainable setter mirroring `PATStore.WithHMACSecret` (`internal/auth/pat.go:65`): `func (s *Store) WithHMACSecret(key []byte) *Store`. Wire in `cmd/server/main.go:353` from `ResolveSecret(..., "audit_hmac_secret", "AUDIT_HMAC_SECRET")`. If unset (dev without the secret), skip MAC (write NULL) and log once — mirrors PAT legacy-mode behavior so dev keeps working.

#### 1.4 Checkpointing

A periodic job (in-process ticker in the `Logger`, or a separate `cmd/audit-checkpoint`) every N minutes:
1. `SELECT max(id), count(*) FROM audit_log` (optionally `WHERE id > last_checkpoint.up_to_id` for incremental rolling).
2. Compute `rolling_hmac` incrementally: `rolling = HMAC-K(prev_rolling || id || row_hmac)` folded over new rows in `id` order (store `prev_rolling` = last checkpoint's `rolling_hmac`; genesis = `HMAC-K("audit-genesis")`).
3. Insert a checkpoint row with `checkpoint_hmac`.
Deletion window = checkpoint interval (rows deleted after the last checkpoint but before the next aren't yet covered). Interval is the latency-vs-overhead knob (§7).

#### 1.5 Key management

Reuse the existing pattern, do **not** invent new infra:
- Add `audit_hmac_secret` to Vault via `cmd/secrets-init/main.go` (alongside `gateway_hmac_secret`, `:63-69`), resolved with `vault.ResolveSecret(vaultClient, secretsPath, "audit_hmac_secret", "AUDIT_HMAC_SECRET")` at `cmd/server/main.go`.
- **Separate key from `gateway_hmac_secret`** (different blast radius / rotation cadence). A distinct secret is cheap and correct.
- `hmac.New(sha256.New, K)` exactly as `internal/auth/pat.go:76-78`.
- **Rotation:** the optional `hmac_key_id` column lets verify pick the right key from a small keyring; new rows sign with the current key, verify accepts historical key-ids. If rotation is deferred, omit the column and document "rotating the key invalidates verification of pre-rotation rows."
- The key must **not** be readable by the DB role — it lives in app memory / Vault only. This is what makes (b) meaningful against a compromised DB role.

#### 1.6 Verification (does not touch the read path)

A verifier (CLI vs. admin endpoint — open question §7) that:
1. Streams rows in `id` order, recomputes `row_hmac` from `canonical(row)`, compares to stored (constant-time compare via `crypto/subtle`, cf. `pat.go:198`). Any mismatch → tamper at that id.
2. Walks `audit_checkpoints` in order, recomputes `rolling_hmac` and `checkpoint_hmac`; a mismatch or a `count`/`max(id)` that can't be reconciled with the live table → deletion/truncation. Recommendation: implement as **`cmd/audit-verify`** (operator binary, same shape as `cmd/platform-admin` and `cmd/migrate`), reading the key the same way the server does, so verification runs out-of-band with privileged creds and never sits behind the app's own auth. Optionally add a thin read-only admin endpoint later.
The existing `Store.Query` / `HandleQueryAudit` read path (`store.go:74-144`, `handler.go:264-286`) is **unchanged** — `row_hmac` is a new column not in its SELECT list, so admin reads keep working untouched.

---

## 2. Least-privilege DB role (append-only)

### The Postgres constraint that drives the whole design
A table's **owner** has implicit privileges that `REVOKE` cannot strip — the owner can always `UPDATE`/`DELETE`/`DROP`/`TRUNCATE` and re-`GRANT`. Today the **runtime role owns the tables** (it runs migrations, §0). Therefore, revoking `UPDATE/DELETE` from the runtime role has **no effect** until the runtime role is **not the owner**. A `BEFORE UPDATE/DELETE` trigger doesn't help either — the owner can drop it. **Real append-only requires a two-role split.**

### Recommended model: two roles

| Role | Purpose | Privileges |
|------|---------|-----------|
| `chatplatform_migrator` (owner) | runs DDL migrations, owns all objects | full (owner) — used only by `cmd/migrate` / startup migration |
| `chatplatform_app` (runtime) | serves the app | table-scoped grants below; **not** owner |

Runtime grants:
- **`audit_log`** (+ partitions): `GRANT SELECT, INSERT` — **no `UPDATE`, `DELETE`, `TRUNCATE`**. INSERT needed for writes (`store.go:30-72`); SELECT for the admin query (`handler.go:279`). Grant on the parent propagates to existing partitions; add `ALTER DEFAULT PRIVILEGES ... GRANT SELECT, INSERT ON TABLES TO chatplatform_app` **owned by the migrator** so future monthly partitions (created by migrations/the partition job) inherit it. USAGE on the `audit_log_id_seq` sequence is required for INSERT.
- **`audit_checkpoints`**: `GRANT SELECT, INSERT` if checkpoints are written by the app; if written by a separate `cmd/audit-checkpoint` operator role, grant only `SELECT` to the app (preferred — keeps the runtime role unable to forge checkpoints).
- **`step_up_states`** (closes TM-034 grant sub-item): the store needs `SELECT, INSERT, DELETE` and **no `UPDATE`**. Evidence: `Begin` does `DELETE ... WHERE expires_at < now()`, `DELETE ... WHERE session_id`, `INSERT` (`internal/auth/stepup_store_postgres.go:38-58`); `Complete` does `DELETE ... RETURNING` (`:75-77`) and `SELECT ... FOR UPDATE` (`:90-92`). The `UPDATE` in `Complete` (`:122-124`) is on `sessions`, **not** `step_up_states`. So `GRANT SELECT, INSERT, DELETE ON step_up_states` — no UPDATE.
- **All other tables**: keep current broad grants for now (out of scope) — but the migrator/app split means the app is no longer owner of *any* table, so a follow-up can tighten the rest. Note this as a deliberate scope boundary.

### Where the grants live

Grants must be executed **by the owner** (migrator), so put REVOKE/GRANT in a **migration** (migrations already run as the owner/migrator, §0) rather than only in `init.sql`. Use a fixed runtime role name (`chatplatform_app`) guarded with `DO $$ ... IF EXISTS (SELECT FROM pg_roles WHERE rolname='chatplatform_app') $$` so the migration is a no-op where the role isn't provisioned (keeps single-role dev/test environments migrating cleanly).

### Dev (`init.sql`) vs. production

- **Dev — keep it working.** `deploy/dev/postgres/init.sql` currently creates one `chatplatform` user with `GRANT ALL` (`:8-23`). Update dev to create **both** roles: `chatplatform` stays as the **owner/migrator**, add `chatplatform_app` (LOGIN, password) as runtime; grant `chatplatform_app` the least-privilege set above and broad grants elsewhere. The dev server then connects as `chatplatform_app` (`CHATPLATFORM_DB_USER=chatplatform_app`) while `cmd/migrate` / startup migration connects as `chatplatform` (owner). Alternatively, for zero-friction dev, keep dev single-role and gate the split behind non-dev — but then dev doesn't exercise the append-only property. **Recommendation:** do the split in dev too (via distinct `CHATPLATFORM_DB_USER` for server vs. migrate) so the protection is tested; document the two connection identities.
- **Server startup migration is the sharp edge.** `cmd/server/main.go:206-220` runs migrations as the runtime user. If the runtime user becomes `chatplatform_app` (non-owner, no DDL), startup migration **fails**. Resolve by one of: (i) **stop auto-migrating on startup in non-dev** and require `cmd/migrate` (run as migrator) in the deploy pipeline — cleanest, matches `cmd/migrate`'s stated purpose; or (ii) add a separate `CHATPLATFORM_MIGRATE_DB_USER`/DSN the startup path uses only for migrations. **Recommendation:** (i) — gate the startup `RunMigrations` call to dev, document migrate-as-a-deploy-step for STANDARD/SCALED (ties into the TM-001 hardened-deploy work).

### Production role provisioning
Document (in `deploy/`) that operators must create `chatplatform_migrator` (owns schema) and `chatplatform_app` (runtime, no ownership), with the app connecting as the latter. This is config/ops, not app code — surface it in the deployment profile.

---

## 3. Migration + backfill

**Migrations (new, sequential after 000056):**
1. `0000NN_audit_row_hmac.up.sql` — `ALTER TABLE audit_log ADD COLUMN row_hmac BYTEA` (+ optional `hmac_key_id`). Nullable so existing rows and dev-without-key remain valid. `down` = `DROP COLUMN` (reversible).
2. `0000NN_audit_checkpoints.up.sql` — create `audit_checkpoints`. `down` = `DROP TABLE`.
3. `0000NN_audit_least_privilege.up.sql` — REVOKE/GRANT wrapped in the `pg_roles` existence guard (§2). `down` = restore prior grants (`GRANT ... ` back) — reversibility is best-effort; document that down restores broad grants.

**Backfill (existing rows have `row_hmac = NULL`):**
- Backfill needs the key → it runs in Go, not pure SQL. Add a `cmd/audit-verify`/`cmd/audit-backfill` mode (or a one-shot on startup guarded by a flag) that streams rows with `row_hmac IS NULL` in `id` order, computes and writes their MAC. But: the runtime `chatplatform_app` role has **no UPDATE** on `audit_log`, so backfill must run as the **migrator/owner** role (a legitimate one-time privileged operation). This is consistent with treating backfill as a migration-time step.
- **Genesis / first checkpoint:** after backfill, write the first `audit_checkpoints` row covering all backfilled ids (`rolling_hmac` folded from genesis constant `HMAC-K("audit-genesis")`). This anchors deletion detection for pre-existing history.
- **Legacy caveat:** rows written before the key existed (dev) stay NULL and are reported by verify as "unsigned" (not "tampered") — mirror PAT legacy-mode semantics (`pat.go:207-248`). Document that pre-key history is not tamper-evident.

---

## 4. Verification (proving it works)

**Tamper-evidence tests (`internal/audit`):**
1. Insert events with a known key; recompute `row_hmac` independently; assert stored == expected (byte-stable canonicalization, incl. a `detail` with keys in scrambled input order → same MAC after JSONB round-trip and re-canonicalization). This is the load-bearing test for §1.2.
2. Mutate a row directly (`UPDATE audit_log SET action=...` via a privileged test conn), run the verifier, assert detection fires at that id.
3. Delete a row covered by a checkpoint, run the verifier, assert the checkpoint mismatch fires.
4. Insert a forged row without a valid MAC (attacker with DB access, no key), assert verify flags it.
5. Concurrency: N goroutines / simulated replicas inserting in parallel produce all-valid per-row MACs (no ordering dependency) — guards the "no serialization" claim.

**Least-privilege tests (integration, real Postgres — cf. `internal/platform/db/db_integration_test.go`):**
6. As `chatplatform_app`: `INSERT` into `audit_log` succeeds; `UPDATE`/`DELETE`/`TRUNCATE` on `audit_log` **fail** with insufficient-privilege.
7. As `chatplatform_app`: `SELECT` on `audit_log` succeeds (admin query path intact).
8. As `chatplatform_app` on `step_up_states`: `SELECT`/`INSERT`/`DELETE` succeed, `UPDATE` fails — and run the existing `stepup_store_postgres_test.go` scenarios under the restricted role to prove the store still works end-to-end.
9. A newly-created future partition inherits `SELECT, INSERT` (and not UPDATE/DELETE) for `chatplatform_app` via `ALTER DEFAULT PRIVILEGES`.

**Regression:** existing `internal/audit/store_test.go`, `middleware_test.go`, and `internal/admin/handler_test.go` (audit query mock) must stay green — the SELECT column set is unchanged.

---

## 5. Task breakdown (each independently testable)

1. **Canonicalization + MAC helper** — add `Event.ID int64`; implement `audit.CanonicalBytes` and `audit.RowHMAC(key, *Event)`; deterministic `detail` canonicalization. Unit tests (incl. scrambled-key `detail`). *No DB, no schema.*
2. **Store signing** — `Store.WithHMACSecret`; `Insert`/`BatchInsert` write `row_hmac` (NULL when no key). Store tests with pgxmock.
3. **Migration: `row_hmac` column** (+ optional `hmac_key_id`), up/down. Migration test.
4. **Key wiring** — `audit_hmac_secret` in `cmd/secrets-init`; resolve + inject in `cmd/server/main.go`. Startup log of source (vault/env/none).
5. **Checkpoint table + writer** — migration; incremental rolling-MAC checkpoint job (ticker or `cmd/audit-checkpoint`). Tests for genesis + incremental fold.
6. **Verifier** — `cmd/audit-verify` (per-row + checkpoint walk, constant-time compare). Tests 2–5 from §4.
7. **Backfill** — owner-role one-shot to sign pre-existing rows + write genesis checkpoint. Test on a seeded table.
8. **Least-privilege migration** — REVOKE/GRANT for `audit_log`, `audit_checkpoints`, `step_up_states` behind `pg_roles` guard; `ALTER DEFAULT PRIVILEGES` for future partitions. Up/down.
9. **Two-role dev provisioning** — update `deploy/dev/postgres/init.sql` to create `chatplatform` (owner) + `chatplatform_app` (runtime); wire distinct `CHATPLATFORM_DB_USER` for server vs. migrate in dev compose/quadlets. Integration tests 6–9 from §4.
10. **Startup-migration gating** — restrict startup `RunMigrations` (`main.go:206-220`) to dev; document migrate-as-deploy-step for non-dev (coordinate with TM-001).
11. **Docs** — deployment profile: two-role provisioning, key management, running `cmd/audit-verify`, checkpoint cadence.

Suggested order: 1→2→3→4 (signing works, dev-safe) then 5→6→7 (deletion detection + backfill) then 8→9→10 (least-privilege) then 11. Tasks 1–7 and 8–10 are largely independent tracks and can proceed in parallel after 1.

---

## 6. Non-goals / scope boundaries

- Tightening grants on tables **other than** `audit_log`, `audit_checkpoints`, `step_up_states` (the two-role split enables it; the sweep is a follow-up).
- WORM/off-host log shipping, external transparency log, or DB-level `pgaudit` — out of scope; the HMAC+checkpoint scheme is the in-DB baseline.
- Changing the fire-and-forget / drop-on-backpressure semantics of the writer (`audit.go`) — preserved.

---

## 7. Open questions for the human

1. **Chain vs. HMAC+checkpoint.** Recommendation is (b)+(c). Do you accept the deletion-detection *latency* = checkpoint interval, or require immediate deletion detection (→ pay for a serialized MAC-chain, option (a))? If somewhere in between: what checkpoint interval (minutes)?
2. **Verifier surface.** `cmd/audit-verify` operator CLI (recommended) vs. a read-only admin HTTP endpoint vs. both?
3. **Key.** Dedicated `audit_hmac_secret` (recommended) vs. reuse `gateway_hmac_secret`? Do we need key **rotation** now (include `hmac_key_id` + keyring) or defer (document that rotation invalidates old-row verification)?
4. **Role split blast radius.** OK to change dev to two roles (server=`chatplatform_app`, migrate=`chatplatform`) and to **stop auto-migrating on startup in non-dev**? Or keep startup-migrate via a separate migrate DSN?
5. **Checkpoint writer identity.** App-written checkpoints (app needs INSERT on `audit_checkpoints`) vs. a separate operator job (app gets SELECT-only, can't forge checkpoints — stronger)?
6. **Performance.** Per-row HMAC is ~one SHA256/event; acceptable at current volume? Any known peak audit rate to size the checkpoint fold against?
7. **`Event.ID` addition.** Adding `ID int64` to `audit.Event` (`types.go:10`) touches the struct used across handlers via `LogEvent*` — confirm no serialization contract depends on the current field set (`middleware.go:37-77`).
```
```

---

## Appendix — key citations

- Event schema: `internal/audit/types.go:10-20`
- Async single-writer batch path: `internal/audit/audit.go:44-115`
- Insert/BatchInsert/Query: `internal/audit/store.go:30-144`
- Admin read path (must not break): `internal/admin/handler.go:61-63,264-286`
- Audit table (partitioned, BIGSERIAL id): `internal/platform/db/migrations/000008_create_audit_log.up.sql:2-39`
- `step_up_states` schema + store ops: `internal/platform/db/migrations/000055_step_up_states.up.sql`; `internal/auth/stepup_store_postgres.go:36-135`
- Dev blanket GRANT ALL: `deploy/dev/postgres/init.sql:8-23`
- Migrations run as runtime role: `cmd/server/main.go:206-220`; `cmd/migrate/main.go:23-33`; `internal/platform/db/db.go:66-82`
- HMAC pattern to mirror: `internal/auth/pat.go:64-79,159-205`
- Secret resolution / key install: `internal/platform/vault/secrets.go:16-28`; `internal/platform/vault/crypto.go:23-50`; `cmd/server/main.go:145-161`; `cmd/secrets-init/main.go:63-69`
- Audit store/logger wiring: `cmd/server/main.go:351-355`
