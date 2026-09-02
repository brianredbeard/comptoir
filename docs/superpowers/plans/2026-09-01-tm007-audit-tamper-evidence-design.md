# TM-007 — Audit tamper-evidence + least-privilege DB role (design)

**Status:** design (read-only research; no code changed). **Revised (rev 2)** to address an architecture review that identified two blocking flaws (checkpoints in the same deletion domain as the data; unstable `up_to_id` boundary under concurrency) and two gaps (lossy delivery vs completeness; missing concrete privilege matrix).

**Verdict / readiness:** the **per-row HMAC** authenticity primitive (§1) was assessed sound and is unchanged. The tamper-evidence design is **ready for implementation once the rev-2 changes land**: (1) checkpoint *digests* are now **exported to a separate credential/domain** (external anchor, §1.6) so deletion of the in-DB suffix is provable; (2) the coverage boundary is now a **settled, immutable time-epoch** (§1.4–1.5) that cannot change after signing; (3) **security-critical event classes get durable/synchronous write semantics** with an externally-monitored drop signal (§2); (4) the least-privilege model now has an **explicit privilege matrix and required tests**, including a dedicated `audit` schema so broad default privileges can never auto-grant `UPDATE`/`DELETE` on *future* audit partitions (§3). Remaining items are deployment-profile decisions (§9), not correctness blockers.

**Finding (TM-007, with TM-034 grant sub-item):** the audit log has no tamper-evidence, and the dev application DB role holds blanket `GRANT ALL` (`deploy/dev/postgres/init.sql:11,21-23`). A compromised app DB role can silently `UPDATE`/`DELETE` audit history. The new `step_up_states` table (`internal/platform/db/migrations/000055_step_up_states.up.sql`) inherits the same over-privilege.

**Three independent problems, three independent mitigations:**
1. **Detect** tampering after the fact even if the attacker has write access → cryptographic tamper-evidence on rows + externally-anchored checkpoints (§1).
2. **Prevent** the app role from mutating/deleting audit rows in the first place → least-privilege, append-only DB grants (§3).
3. **Guarantee completeness** for security-critical events so authenticity is meaningful → durable write semantics for admin/auth classes (§2).

They are complementary: (2) raises the bar (attacker needs more than the runtime role), (1) makes any successful tamper *provable* even against the owner/migrator role or the DB superuser, and (3) closes the "the row was never written, so there is nothing to sign" hole. Ship all three.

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
Monthly partitions auto-created 0..3 months ahead (`:16-33`). `id` is a `BIGSERIAL` on the **parent** table, so all partitions share one sequence.

**⚠ Sequence/commit-order hazard (drives §1.4).** A `BIGSERIAL` value is assigned by `nextval()` at INSERT time, but the transaction **commits later** — and possibly *after* a transaction that was assigned a **larger** id. Concretely: txn A gets `id=100` and stays open; txn B gets `id=101` and commits. `SELECT max(id)` returns `101` while `id=100` is not yet visible. A checkpoint "covering `max(id)=101`" signed now will *change meaning* when A commits, because `id=100 <= 101` retroactively joins the covered set. Rolled-back txns also leave permanent gaps. **Consequence: `id` (or `max(id)`) is NOT a stable coverage boundary; a consistent snapshot alone does not fix this** because the snapshot only hides A's row *temporarily*. The boundary must be defined so a late commit can never fall below an already-signed watermark (§1.4).

**Write path (intentionally lossy — drives §2)** — `internal/audit/audit.go`:
- `Logger.Log` (`:44-60`) is **fire-and-forget, non-blocking**; **drops on full buffer** (`chatplatform_audit_events_dropped_total`, `:14-17,57`).
- `processEvents` (`:72-102`) is a **single background goroutine per process**: buffers, flushes at 100 events or every 1s.
- `flush` (`:104-115`) calls `Store.BatchInsert`, **retries once, then drops** ("events lost", `:112`).
- `Store.Insert` / `BatchInsert` (`internal/audit/store.go:30-72`) are plain multi-row INSERTs of the 9 columns.
- Wiring: `cmd/server/main.go:351-355` — one `audit.NewStore` + one `audit.NewLogger(store, 1000)` per process.
- **Implication:** a full buffer or a failed+retried flush makes events **disappear before they are ever signed**. HMAC proves authenticity of rows that *exist*; it says nothing about ones that were dropped. Security-critical events must not use the drop-tolerant path (§2).

**Security-critical event call sites (must be durable, §2):**
- `auth.login` — `internal/auth/handler.go:182`.
- `admin.provider.create` — `internal/admin/handler.go:151,398`; `admin.user.suspend` — `:227`; `admin.user.delete` — `:245`; `admin.model.update` — `:565`.
- `admin.user.update_cost_center` — `internal/admin/profile_handler.go:90`.
- `platform.admin.grant` / `platform.admin.revoke` — `internal/authz/adminctl/adminctl.go:47,80` (TM-004 ReBAC, via injected `AuditFunc`).
- Step-up / re-auth flows around `internal/auth/stepup_store_postgres.go`.

**Read path (must not break)** — `internal/audit/store.go:74-144` `Query`, exposed at `internal/admin/handler.go:264-286` `HandleQueryAudit`; the admin `AuditStoreInterface.Query` returns `[]*audit.Event` (`:61-63`). Reads `SELECT` the 9-column set ordered by `timestamp DESC`.

**Migrations run as the runtime role.** `cmd/server/main.go:206-220` runs `db.RunMigrations` on startup using `cfg.DB.User` (default `chatplatform`); `cmd/migrate/main.go:23-33` uses `CHATPLATFORM_DB_USER` (default `chatplatform`). `db.RunMigrations` (`internal/platform/db/db.go:66-82`) is golang-migrate `m.Up()`. **Consequence:** today the runtime role *owns* every table it created → the owner has implicit full privileges that `REVOKE` cannot remove. This is the crux of §3.

**Existing crypto/key infra we can reuse:**
- HMAC-SHA256 pattern already in-tree — `internal/auth/pat.go:70-79`: `h := hmac.New(sha256.New, key); h.Write(...); h.Sum(nil)`.
- Secret resolution — `internal/platform/vault/secrets.go:16-28` `ResolveSecret(reader, path, field, envVar)` (Vault-preferred, env fallback). `gateway_hmac_secret` resolved at `cmd/server/main.go:149`; `encryption_key` installed via `vault.SetEncryptionKey` (`:159-161`, `internal/platform/vault/crypto.go:23-27`).
- `cmd/secrets-init/main.go:63-69` writes `encryption_key` + `gateway_hmac_secret` into Vault — the natural place to add an `audit_hmac_secret`.
- Structured logging/OTLP export pipeline (`cmd/server/main.go:222-224`, `appOtel.Setup`) — the transport the external anchor reuses (§1.6).

---

## 1. Tamper-evidence scheme

### Alternatives

**(a) Hash chain (`prev_hash = H(canonical(prev_row))`).**
Each row binds to its predecessor; deletion/modification breaks the chain.
- *Cost:* every insert must read the current tail hash, then write — a read-before-write that must be **serialized** or the chain forks. Production is multi-replica → concurrent writers → naive chaining races. Serializing throttles all audit writes through one lock; conflicts with the batched, drop-on-backpressure design.
- *Keyless* → an attacker who can write rows can *recompute* a consistent chain over their edited history unless anchored by something unforgeable. Plain H() chains prove only internal consistency, not authenticity; you still need an external anchor.

**(b) HMAC-signed rows (server-keyed MAC per row).**
Each row stores `row_hmac = HMAC-K(canonical(row))` where `K` lives in the app/Vault, **not in the DB**. Detects modification *and forgery of new rows*: a DB-role attacker cannot compute a valid MAC, so any edited/injected row fails verification.
- *Cost:* zero ordering constraint, no read-before-write, works with batching and multiple replicas. Cheap (one SHA256 per row at insert).
- *Gap:* does **not** detect *deletion* — remove a row and its MAC and nothing dangles. Needs a companion mechanism (checkpoints, §1.5) whose digest is **anchored outside the DB** (§1.6).

**(c) Append-only + periodic signed checkpoints.**
Periodically write a signed checkpoint summarizing the log (boundary, count, rolling MAC over covered rows). Detects deletion/truncation *before* the last checkpoint — **but only if the checkpoint itself cannot be deleted alongside the data.** In the same DB, it can (see BLOCKING-1 fix, §1.6).

### Recommendation: **(b) + (c)** — per-row HMAC as the core; **externally-anchored** signed epoch checkpoints for deletion detection

Rationale unchanged from rev 1: (b) fits this codebase's async, batched, multi-replica, drop-tolerant path with no serialization penalty and gives strong per-row authenticity even against a DB-role attacker. Its only weakness (deletion) is closed by (c) — **provided** the checkpoint boundary is stable (§1.4) and the checkpoint *digest* is exported to a domain the DB attacker cannot reach (§1.6). We reject (a) as the primary scheme because chaining serializes a deliberately-unserialized hot path. (A keyed MAC-chain remains a future upgrade, §9.)

#### 1.1 New columns / table

Migration adds to `audit_log` (parent; inherited by partitions):
```sql
ALTER TABLE audit_log ADD COLUMN row_hmac BYTEA;    -- HMAC-SHA256 = 32 bytes; nullable for backfill (§4)
ALTER TABLE audit_log ADD COLUMN epoch    BIGINT;   -- immutable coverage label, assigned at INSERT (§1.4)
-- optional: ADD COLUMN hmac_key_id SMALLINT;        -- key-rotation tag (§1.7)
CREATE INDEX idx_audit_log_epoch ON audit_log (epoch);  -- checkpoint fold scans one epoch
```
New checkpoint table (own migration, in the `audit` schema — §3):
```sql
CREATE TABLE audit.audit_checkpoints (
  epoch            BIGINT PRIMARY KEY,     -- monotonic epoch number; the STABLE coverage boundary (§1.4)
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  row_count        BIGINT NOT NULL,        -- COUNT(*) of rows WHERE epoch = this.epoch (may be 0 for idle epochs)
  rolling_hmac     BYTEA NOT NULL,         -- HMAC-K over prev_rolling || ordered (id || row_hmac) of THIS epoch's rows
  prev_epoch       BIGINT,                 -- epoch of the immediately-preceding checkpoint (NULL only at genesis)
  prev_rolling     BYTEA,                  -- rolling_hmac carried in from prev checkpoint (chaining)
  hmac_key_id      SMALLINT,
  checkpoint_hmac  BYTEA NOT NULL,         -- HMAC-K over (epoch||prev_epoch||row_count||prev_rolling||rolling_hmac) — the exported digest
  anchored_at      TIMESTAMPTZ,            -- set once the digest is confirmed written to the external anchor (§1.6)
  anchor_ref       TEXT                    -- external anchor locator (SIEM cursor / WORM object key / ledger seq)
);
```
Epochs are **contiguous and gapless**: every epoch from genesis to the latest closed epoch has exactly one checkpoint row, even if `row_count = 0`. This contiguity is what makes "idle period" distinguishable from "deleted suffix" (§1.6).

#### 1.2 Canonical row bytes (stable ordering — the load-bearing detail)

The MAC input MUST be byte-stable across write and verify. Two traps:
1. **Field order/format** — define one canonical serialization; do not use Go struct/JSON marshalling of the whole row (map/JSON key order is not guaranteed).
2. **`detail` is `JSONB`** — Postgres re-orders keys and strips whitespace, so bytes read back ≠ bytes written. MAC over a **canonicalized** form of `detail` (sorted keys, no insignificant whitespace — RFC 8785 JCS or equivalent) at **both** write and verify. Do not MAC the raw client-supplied `detail` bytes.

Proposed canonical encoding (length-prefixed fields, fixed order):
```
canonical(row) =
  u64(epoch) ||                            -- bind the epoch label so a row cannot be moved between epochs
  bytes(timestamp as RFC3339Nano, UTC, fixed precision) ||
  lp(actor_id) || lp(actor_type) || lp(action) ||
  lp(resource_type) || lp(resource_id) ||
  lp(canonicalJSON(detail))  ||            -- empty detail -> empty string, canonically
  lp(ip_address as canonical text or "") ||
  lp(trace_id)
```
where `lp(x) = u32(len(x)) || x`. `row_hmac = HMAC-SHA256(K, canonical(row))`. Implement as one exported helper `audit.CanonicalBytes(*Event)` + `audit.RowHMAC(key, *Event)`. **`id` is deliberately excluded** from `row_hmac` (it is DB-assigned; see §1.3); ordering/id integrity is bound by the checkpoint rolling MAC (`id || row_hmac`, §1.5). **`epoch` IS included** so an attacker cannot relabel a row into another epoch without invalidating its per-row MAC.

#### 1.3 Where the MAC is computed (concurrency / ordering)

The MAC is a **pure function of the row's own bytes** — no dependency on other rows, so concurrent inserts and multiple replicas are fine. Compute it in the writer:
- **`id` is MAC-independent** (excluded from `canonical(row)`), so `row_hmac` is computed in Go *before* the INSERT — no `RETURNING id` round-trip, batch path preserved. `epoch` is likewise computed in Go at enqueue (§1.4) and is part of the MAC input. `Store.Insert`/`BatchInsert` (`internal/audit/store.go:30-72`) add `row_hmac` and `epoch` to the INSERT column list.
- Inject `K` via a chainable setter mirroring `PATStore.WithHMACSecret` (`internal/auth/pat.go:65`): `func (s *Store) WithHMACSecret(key []byte) *Store`. Wire in `cmd/server/main.go:353` from `ResolveSecret(..., "audit_hmac_secret", "AUDIT_HMAC_SECRET")`. If unset (dev without the secret), skip MAC (write NULL) and log once — mirrors PAT legacy-mode behavior so dev keeps working.

#### 1.4 The coverage boundary: settled time-epochs (BLOCKING-2 fix)

**Problem restated.** `id`/`max(id)` is unstable: a late commit can retroactively add a row *below* an already-signed watermark (§0 hazard). A consistent snapshot only hides the in-flight row temporarily; it does not stop it from joining the covered id-range after commit.

**Chosen boundary: fixed-length wall-clock epochs, assigned at enqueue, checkpointed only after a settle delay.** This is the review's option "time-based epochs with a settle/watermark delay past the longest in-flight txn."

- **Epoch label is immutable and self-contained.** At enqueue, `Logger.Log` already stamps `event.Timestamp = time.Now()` if zero (`internal/audit/audit.go:45-47`). The writer computes `epoch = floor(event.Timestamp.UTC().Unix() / EPOCH_SECONDS)` and stores it in the `epoch` column. The label depends **only on the row's own enqueue time**, fixed at INSERT — it never changes on commit, and no later transaction can produce a row stamped with an already-closed epoch (because `time.Now()` only moves forward). `EPOCH_SECONDS` default = 3600 (hourly); it is the latency-vs-overhead knob (§9).
- **Settle delay `D` before signing.** The checkpoint for epoch `E` is created only at wall time `≥ epoch_end(E) + D`, where `D` must exceed the **maximum enqueue→commit latency plus max inter-replica clock skew**. Bound from the current writer: flush fires within ≤1s or at 100 events, `BatchInsert` runs under a 10s context timeout with **one retry** (`audit.go:104-114`) → worst-case ≈21s enqueue→commit. Default `D = 300s` gives a wide margin. By `epoch_end(E) + D`, every row whose enqueue-timestamp falls in `E` has either committed (and is visible) or been permanently dropped; none can still be in flight.
- **Why this is immune to late commits.** A "late commit" is a transaction that commits after we sign `E`. Its rows were stamped with the epoch of *their own* enqueue time. If that enqueue time was in `E`, the commit happened within `D` of `epoch_end(E)` (that is the definition of `D`), so it is already visible when we sign — no lateness. If the enqueue time was after `E` closed, the row's `epoch > E` and it belongs to a later checkpoint, never to `E`. Either way, **the set `{rows WHERE epoch = E}` is final at signing time and can never grow afterward.** The rolling fold orders that fixed set by `id` ASC (order is deterministic because the set is fixed), so `id` gaps from aborted/other-epoch transactions are irrelevant.
- **Defensive watermark guard (belt-and-suspenders).** Before signing `E`, the checkpoint job asserts no transaction that started before `epoch_end(E)` is still running that could write audit rows: `SELECT max(now() - xact_start) FROM pg_stat_activity WHERE state <> 'idle'` must be `< D`. If a pathologically long transaction predates the boundary, defer the checkpoint (do not sign yet). This turns a mis-tuned `D` into a *delay*, never a *silently wrong* checkpoint.
- **Fail-safe on the impossible case.** If a row ever appears stamped with an already-signed epoch (should be impossible given the above), the verifier recomputes `E`'s `rolling_hmac` from the live rows and it will **not** match the anchored digest → flagged as tamper, not silently accepted (§1.8). The boundary is thus safe even if `D` is under-tuned.

Rejected alternatives and why the chosen one wins: a *commit-ordered column* (e.g. a serialized commit sequence) would require a serialization barrier on the hot write path — the same objection as hash chaining. *Per-writer monotonic sequences with per-writer external chains* work but multiply the anchor bookkeeping by replica count and complicate horizontal scale-out/replica churn. Time-epochs need **no** coordination between writers (each independently derives the same epoch from wall-clock) and add zero write-path latency.

#### 1.5 Checkpointing over epochs

A single-writer checkpoint job (a dedicated `cmd/audit-checkpoint` operator binary, run on a timer — recommended so it holds distinct DB creds; see §3 role split). For each closed, settled epoch `E` not yet checkpointed, in ascending order:
1. Load the previous checkpoint (`prev = MAX(epoch) row`); genesis `prev_rolling = HMAC-K("audit-genesis")`, `prev_epoch = NULL`.
2. `SELECT id, row_hmac FROM audit_log WHERE epoch = E ORDER BY id ASC`.
3. Fold: `rolling = HMAC-K(prev.rolling_hmac || fold_over(id || row_hmac))`; `row_count = n`.
4. Compute `checkpoint_hmac` over `(E || prev_epoch || row_count || prev_rolling || rolling)`.
5. INSERT the checkpoint row (with `prev_epoch`, `prev_rolling`).
6. **Export the digest to the external anchor (§1.6); on success set `anchored_at`/`anchor_ref`.** The checkpoint is not considered committed-to-anchor until step 6 succeeds; the job retries export before advancing.

Idle epochs (no rows) still get a checkpoint (`row_count = 0`, `rolling = HMAC-K(prev.rolling || "")`), preserving the gapless chain. **Deletion window** = at most `EPOCH_SECONDS + D` (rows deleted after their epoch closed but before its checkpoint is signed+anchored are not yet covered) — the tunable latency knob (§9).

#### 1.6 External anchor — exporting checkpoint digests out of the DB deletion domain (BLOCKING-1 fix)

**Problem restated.** Checkpoints stored in the same database as the audit rows share one deletion domain. An attacker with delete access removes the latest checkpoint together with the covered suffix; with nothing external to compare against, the verifier cannot distinguish "the suffix was deleted" from "the system was idle and no new checkpoint was due." The fix is to publish the checkpoint *digest* to a domain the DB attacker cannot reach.

> **OWNER DECISION (2026-09-02): WORM object-lock is the PRIMARY external checkpoint sink** (stronger independent deletion boundary than an ordinary SIEM). **Keep the pluggable `CheckpointExporter` interface** so deployments can additionally forward to SIEM. Sink-independent work (row HMACs, settled epochs, verifier, durable/synchronous audit writes, schema/role separation) may be built now; **TM-006-style "resolved" closure for TM-007 requires a configured external WORM anchor + an integration test exercising the anchor reconciliation path.**

**Export mechanism (pluggable `CheckpointExporter` interface; pick per deployment profile):**
- **Default / STANDARD — external logging → SIEM.** Emit each `checkpoint_hmac` as a structured, immutable log record (`epoch, prev_epoch, row_count, rolling_hmac, checkpoint_hmac, prev_rolling`) through the existing log/OTLP pipeline (`cmd/server/main.go:222-224`) to a sink **outside the DB's deletion domain** (SIEM index / centralized log store with its own retention and access control). The SIEM's write-once ingestion + separate credentials are the separation boundary.
- **SCALED / high-assurance — WORM object storage.** Append the digest as an object to an S3-compatible bucket with **Object Lock / write-once-read-many** (or an append-only log service). The checkpoint job's export credential has *put-object* only; nobody has delete/overwrite within the retention window.
- **Optional strongest — ops-controlled signed ledger.** Post the digest to an ops-run append-only ledger (e.g., a transparency-log-style service) that counter-signs. Overkill for baseline; documented as an upgrade.

Whichever sink is chosen, the export credential is **distinct from both DB roles** — compromising Postgres (even as owner/superuser) does not grant write/delete on the anchor.

**Cadence:** exactly one export per epoch (default hourly), *including empty epochs*, immediately after the checkpoint row is written (§1.5 step 6). The anchor therefore holds a **gapless, monotonically-numbered sequence of epoch digests**.

**What the verifier compares against (§1.8 uses this):** the external anchor is the *externally-maintained expected checkpoint*. The verifier fetches the anchored sequence `{(epoch, checkpoint_hmac)}` and treats it as ground truth for **which epochs must exist and what their digests must be.**

**Idle period vs deleted suffix — now distinguishable:**
- **Idle period:** the anchor contains checkpoints for epochs `…, N-1, N`, some with `row_count = 0`. The DB contains matching checkpoint rows and matching (possibly empty) row sets. All digests reconcile → *idle, not tampered.*
- **Deleted suffix:** the attacker deleted DB checkpoint `N` and its covered rows. But the anchor still holds epoch `N` with its `checkpoint_hmac`. The verifier finds epoch `N` **missing from the DB** (or present but with a `rolling_hmac` that no longer recomputes because rows were removed) → **provable deletion.** The attacker cannot erase the anchored digest (different credential/domain) and cannot forge a replacement (no HMAC key). Truncating the *entire* checkpoint table is likewise caught: the anchor's highest epoch `N` has no DB counterpart.
- **Forgery attempt:** to hide a deletion the attacker would need *both* the HMAC key (app/Vault only, not in DB) *and* write access to the anchor domain (separate creds). Requiring both is the whole point of the separation.

#### 1.7 Key management

Reuse the existing pattern; do **not** invent new infra:
- Add `audit_hmac_secret` to Vault via `cmd/secrets-init/main.go` (alongside `gateway_hmac_secret`, `:63-69`), resolved with `vault.ResolveSecret(vaultClient, secretsPath, "audit_hmac_secret", "AUDIT_HMAC_SECRET")` at `cmd/server/main.go`.
- **Separate key from `gateway_hmac_secret`** (different blast radius / rotation cadence).
- `hmac.New(sha256.New, K)` exactly as `internal/auth/pat.go:76-78`.
- **Rotation:** the optional `hmac_key_id` column lets verify pick the right key from a small keyring; new rows/checkpoints sign with the current key, verify accepts historical key-ids. If deferred, omit the column and document "rotating the key invalidates verification of pre-rotation rows."
- The key must **not** be readable by any DB role — app memory / Vault only. This is what makes (b) meaningful against a compromised DB role, and (with §1.6) against a compromised DB *owner*.

#### 1.8 Verification (does not touch the read path)

Recommended surface: **`cmd/audit-verify`** (operator binary, same shape as `cmd/platform-admin`/`cmd/migrate`), reading the HMAC key the same way the server does and the anchor via the exporter's read side, so verification runs out-of-band with privileged creds and never sits behind the app's own auth. Steps:
1. **Per-row authenticity.** Stream rows in `id` order, recompute `row_hmac` from `canonical(row)` (incl. `epoch`), constant-time compare (`crypto/subtle`, cf. `pat.go:198`). Any mismatch → tamper at that id. Also assert `epoch == floor(timestamp/EPOCH_SECONDS)` (catches epoch-column tampering that per-row MAC already binds).
2. **Anchor reconciliation (the deletion check).** Fetch the anchored epoch sequence (§1.6). For every anchored epoch `E`:
   - the DB must contain checkpoint `E` with `checkpoint_hmac` **equal to the anchored digest**;
   - recompute `rolling_hmac` for `E` from live rows and the previous checkpoint's `prev_rolling`; it must match;
   - the chain must be contiguous (`prev_epoch` links, no gap vs the anchored sequence).
   Missing epoch, digest mismatch, or unreconcilable `row_count`/rolling → **deletion/truncation**, reported with the specific epoch. An idle-but-anchored empty epoch reconciles cleanly and is reported as *idle*.
3. **Unsigned (legacy) rows** (`row_hmac IS NULL`) are reported as *unsigned*, not *tampered* (mirrors PAT legacy-mode, `pat.go:207-248`).

The existing `Store.Query` / `HandleQueryAudit` read path (`store.go:74-144`, `handler.go:264-286`) is **unchanged** — `row_hmac`/`epoch` are new columns not in its SELECT list, so admin reads keep working untouched.

---

## 2. Durable delivery for security-critical events (completeness — GAP fix)

**Problem restated.** The writer is intentionally async/batched/drop-tolerant (`audit.go:44-60,104-115`). A full buffer or a failed retry makes events **disappear before signing**. HMAC proves authenticity of rows that exist, not completeness. Security-critical admin/auth events must not be droppable.

**Two event classes.**

| Class | Examples | Semantics |
|-------|----------|-----------|
| **Durable** (must never silently drop) | `auth.login`; every `admin.*` (`handler.go:151,227,245,398,565`, `profile_handler.go:90`); `platform.admin.grant`/`revoke` (`adminctl.go:47,80`); step-up/re-auth | **Synchronous, fail-closed.** Bypass the drop-tolerant channel. |
| **Best-effort** (may drop under pressure) | `message.vote`, `conversation.create`, `document.upload`, `agent_*`, etc. | Async channel path unchanged, **but** the drop counter is externally alarmed. |

**Durable path.** Add `Logger.LogSync(ctx, event) error` (and route `LogEvent`/`LogEventWithDetail` for durable actions through it, keyed by an action-prefix allowlist `{auth., admin., platform.admin.}` plus an explicit list). `LogSync`:
- signs the event (§1.3) and calls `Store.Insert` **directly and synchronously** with bounded retry/backoff;
- **returns an error** so the caller can fail the security-sensitive operation closed (e.g. refuse the admin mutation / reject the login) rather than proceed with no audit trail. Handlers already have a request context and error path; wiring `LogSync` there is a small, localized change per call site.
- *Optional stronger (documented, per-handler):* where the handler already runs its mutation in a DB transaction, insert the audit row **in the same transaction** (pass the `pgx.Tx`), making the audit record atomic with the action. Recommended for `admin.user.delete`/`suspend` and `platform.admin.*`; flagged as an enhancement rather than required for all durable classes.

**Externally-monitored drop signal (defense in depth for both classes).**
- Keep `chatplatform_audit_events_dropped_total` (`audit.go:14-17`) for best-effort drops; add `chatplatform_audit_flush_failures_total` for exhausted-retry flushes (`audit.go:112`) and `chatplatform_audit_durable_failures_total` for `LogSync` failures (should always be 0).
- **Emit a dropped/failed-event alarm record to the same external anchor/SIEM (§1.6)**, so a completeness gap is visible *even if the DB is later compromised or wiped*. Alerting requires `durable_failures_total == 0` and alarms on any nonzero `dropped`/`flush_failures`.

This narrows — deliberately — the rev-1 non-goal "preserve fire-and-forget semantics" (§7): fire-and-forget is preserved for best-effort classes only.

---

## 3. Least-privilege DB role (append-only)

### Two Postgres constraints that drive the whole design

**(1) Ownership beats REVOKE.** A table's **owner** has implicit privileges that `REVOKE` cannot strip — owner can always `UPDATE`/`DELETE`/`DROP`/`TRUNCATE` and re-`GRANT`. Today the **runtime role owns the tables** (it runs migrations, §0). Revoking `UPDATE/DELETE` from the runtime role has **no effect** until it is **not the owner**. A `BEFORE UPDATE/DELETE` trigger doesn't help — the owner drops it. **Real append-only requires a role split** (owner = `chatplatform_migrator`; runtime = non-owner `chatplatform_app`).

**(2) A partitioned table is not one table — privileges do NOT reliably propagate to partitions, and partitions are directly reachable.** `audit_log` is `PARTITION BY RANGE (timestamp)` with monthly partitions auto-created 0..3 months ahead (`000008…:16-33`). Each partition `audit_log_YYYY_MM` is **its own table with its own privilege set (`relacl`)**. Two consequences the naive "grant on the parent" / "`ALTER DEFAULT PRIVILEGES`" language gets wrong:
- **Grants on the parent are the routing surface, not a guarantee for partitions.** A `GRANT`/`REVOKE` on the parent `audit_log` does **not** retroactively rewrite the `relacl` of partitions that already exist, and a partition can carry privileges the parent does not. Relying on parent grants "propagating" is imprecise — each existing partition needs its **own** explicit `GRANT`/`REVOKE`.
- **Partitions are directly addressable → a bypass surface.** An attacker holding the `chatplatform_app` role can issue `UPDATE audit.audit_log_2026_09 SET …` or `DELETE FROM audit.audit_log_2026_09 …` **against the partition table directly**, never mentioning the parent. If a partition's own `relacl` still permits `UPDATE`/`DELETE` (e.g. because it inherited a broad default or was created before the lockdown), the parent-level REVOKE is silently bypassed. The design must therefore lock down **every partition individually**, not just the parent.
- **Future partitions are the moving target.** The partition-maintenance path keeps creating new partition tables at runtime. Each new partition is born with whatever `relacl` the creation context implies. Its privileges must be pinned **at creation time**; see "Future partitions" below.

### Roles

| Role | Purpose | Owns objects? |
|------|---------|---------------|
| `chatplatform_migrator` | runs DDL migrations; owns all schema objects | **yes** — used only by `cmd/migrate` / startup-in-dev |
| `chatplatform_app` | serves the app (runtime) | no |
| `chatplatform_checkpoint` | runs `cmd/audit-checkpoint`; writes checkpoints + exports digests | no |
| `chatplatform_verify` | runs `cmd/audit-verify`; read-only | no |

Separating checkpoint/verify from the app means the runtime role **cannot forge checkpoints** (no INSERT on `audit.audit_checkpoints`) and the verifier holds read-only creds.

### Dedicated `audit` schema (isolates the default-privilege blast radius)
Put `audit_log` (+ all its partitions) and `audit_checkpoints` in a dedicated **`audit`** schema, owned by `chatplatform_migrator`. This isolates the review's warning that a blanket `ALTER DEFAULT PRIVILEGES … GRANT ALL … ON TABLES` (as in `init.sql:22`) would auto-grant on **future** audit partitions:
- `public` keeps its broad default privileges for the (out-of-scope) rest of the app — those defaults **do not reach the `audit` schema** (default privileges are scoped per-schema per-creating-role).
- Implementation notes: migrate the existing table via `ALTER TABLE audit_log SET SCHEMA audit` (moves parent + all existing partitions + the owned sequence); the partition auto-create routine (`000008…:16-33` pattern) creates future partitions in `audit`; the app connects with `search_path` including `audit` (or `store.go` schema-qualifies `audit.audit_log`). Read/query SQL otherwise unchanged.

### Future partitions: default privileges alone are INSUFFICIENT — pin grants at creation
The schema move plus `ALTER DEFAULT PRIVILEGES IN SCHEMA audit FOR ROLE chatplatform_migrator` is **necessary but not sufficient**, and relying on it alone is **error-prone**:
- Default privileges only apply to objects created **by the specific role named in `FOR ROLE`**. If any future partition is ever created by a different role, a superuser, or a `SECURITY DEFINER` maintenance function running as someone else, the default-privilege GRANT silently does **not** fire and the new partition is born with only owner privileges (app INSERT breaks) **or**, worse, with a broad `relacl` if created under a context that carries one — a silent `UPDATE`/`DELETE` hole on the new partition.
- Default privileges cannot express a **REVOKE**. They can only add grants; they cannot guarantee the *absence* of `UPDATE`/`DELETE`/`TRUNCATE` on a partition that acquired them by another path.

**Therefore the partition-maintenance code path (the routine that runs `CREATE TABLE … PARTITION OF audit.audit_log …`) MUST, in the same transaction as each partition create, explicitly issue the exact per-partition grant/revoke** (belt: `ALTER DEFAULT PRIVILEGES` for the common case; suspenders: explicit statements so correctness does not depend on *who* created the partition):
```sql
-- run atomically with each new partition create, as the owner (migrator)
REVOKE ALL         ON audit.audit_log_YYYY_MM FROM PUBLIC, chatplatform_app, chatplatform_checkpoint, chatplatform_verify;
GRANT  SELECT, INSERT ON audit.audit_log_YYYY_MM TO chatplatform_app;
GRANT  SELECT         ON audit.audit_log_YYYY_MM TO chatplatform_checkpoint, chatplatform_verify;
-- no UPDATE/DELETE/TRUNCATE granted to any non-owner; sequence USAGE is on the shared parent sequence, below
```
This makes each future partition's `relacl` **exactly** `SELECT, INSERT` for the app regardless of creation context, and provably free of `UPDATE`/`DELETE`/`TRUNCATE`. §5 adds a dedicated test (5.11) that creates a future partition and asserts the resulting per-partition `relacl` (and that INSERT works while UPDATE/DELETE fail), because "default privileges will handle it" is exactly the assumption that fails silently.

### Exact grant/revoke matrix (each cell is a test in §5)

`M` = `chatplatform_migrator` (owner), `A` = `chatplatform_app` (runtime), `C` = `chatplatform_checkpoint`, `V` = `chatplatform_verify`. Owner (`M`) privileges are implicit and **cannot be revoked**; the point of the split is that only `M` owns.

| Object (individual table/sequence) | M | A (runtime) | C | V | REVOKE from A (must be absent) |
|--------|---|-------------|---|---|-------------------------------|
| `audit.audit_log` (**parent**) | owner (full, implicit) | `SELECT, INSERT` | `SELECT` | `SELECT` | `UPDATE, DELETE, TRUNCATE` |
| `audit.audit_log_YYYY_MM` — **each existing partition, individually** | owner (full, implicit) | `SELECT, INSERT` | `SELECT` | `SELECT` | `UPDATE, DELETE, TRUNCATE` (per-partition; parent REVOKE does **not** cover it) |
| `audit.audit_log_*` — **each future partition** | owner (full, implicit) | `SELECT, INSERT` (pinned at create, above) | `SELECT` | `SELECT` | `UPDATE, DELETE, TRUNCATE` (pinned at create) |
| `audit.audit_log_id_seq` (**shared BIGSERIAL sequence**) | owner | `USAGE` (required for `nextval()` on INSERT) | — | — | `UPDATE, SELECT` and all else beyond `USAGE` |
| `audit.audit_checkpoints` | owner (full, implicit) | **none** (cannot read or forge) | `SELECT, INSERT` | `SELECT` | **all** (incl. `SELECT, INSERT, UPDATE, DELETE`) |
| `step_up_states` (public) | owner (full, implicit) | `SELECT, INSERT, DELETE` | — | — | `UPDATE, TRUNCATE` |
| all other `public` tables | owner (full, implicit) | broad (unchanged; out of scope) | — | — | — |

Concrete statements (run in the least-privilege migration, as owner `M`), covering the parent, **every** existing partition, the sequence, and the schema default for future partitions:
```sql
-- parent + every existing partition: revoke first, then grant exactly
REVOKE ALL ON ALL TABLES IN SCHEMA audit FROM PUBLIC, chatplatform_app, chatplatform_checkpoint, chatplatform_verify;
GRANT  SELECT, INSERT ON audit.audit_log TO chatplatform_app;                 -- parent (routing target)
GRANT  SELECT         ON audit.audit_log TO chatplatform_checkpoint, chatplatform_verify;
-- REVOKE ALL ON ALL TABLES already stripped the partitions; re-grant each partition explicitly:
--   (enumerate current partitions from pg_inherits/pg_partition_tree and GRANT SELECT,INSERT → A / SELECT → C,V)
-- shared sequence: USAGE only (needed so nextval() works inside the app's INSERT)
REVOKE ALL   ON SEQUENCE audit.audit_log_id_seq FROM PUBLIC, chatplatform_app, chatplatform_checkpoint, chatplatform_verify;
GRANT  USAGE ON SEQUENCE audit.audit_log_id_seq TO chatplatform_app;          -- NOT SELECT, NOT UPDATE
-- checkpoints
REVOKE ALL ON audit.audit_checkpoints FROM chatplatform_app;                  -- app has zero access
GRANT  SELECT, INSERT ON audit.audit_checkpoints TO chatplatform_checkpoint;
GRANT  SELECT         ON audit.audit_checkpoints TO chatplatform_verify;
-- schema default for FUTURE partitions created by M (belt; the create-path GRANT/REVOKE above is suspenders)
ALTER DEFAULT PRIVILEGES FOR ROLE chatplatform_migrator IN SCHEMA audit
  GRANT SELECT, INSERT ON TABLES TO chatplatform_app;
ALTER DEFAULT PRIVILEGES FOR ROLE chatplatform_migrator IN SCHEMA audit
  GRANT SELECT ON TABLES TO chatplatform_checkpoint, chatplatform_verify;
ALTER DEFAULT PRIVILEGES FOR ROLE chatplatform_migrator IN SCHEMA audit
  GRANT USAGE ON SEQUENCES TO chatplatform_app;
-- NOTE: no ALTER DEFAULT PRIVILEGES … GRANT … UPDATE/DELETE anywhere in schema audit;
--       and public-schema defaults are unchanged and do NOT reach schema audit.
```

Notes / evidence:
- **`USAGE` (not `SELECT`) is the exact sequence privilege for INSERT.** `nextval()`/`BIGSERIAL` default assignment needs `USAGE`; `SELECT` on the sequence would additionally expose `currval`/`last_value` and is not required — grant `USAGE` only.
- **Ownership is the crux.** `A` must own **no** `audit.*` object; every `audit.*` object is owned by `M`. Otherwise `A` (as owner) could re-`GRANT` itself `UPDATE`/`DELETE` and the whole matrix is void. This is why the role split is load-bearing, not cosmetic (5.13 asserts `relowner` for every `audit.*` object incl. every partition and the sequence).
- **Direct-partition bypass is closed by per-partition grants**, not by the parent grant. The parent `REVOKE UPDATE, DELETE` does not touch a partition's `relacl`; only the per-partition `REVOKE`/`GRANT` (existing partitions in the migration, future partitions at create) does. 5.10 and 5.11 assert this directly against a partition table.
- `audit.audit_log` A grants: `INSERT` for writes (`store.go:30-72`), `SELECT` for the admin query (`handler.go:279`). **No `UPDATE`/`DELETE`/`TRUNCATE`.**
- A has **no** privilege on `audit.audit_checkpoints` at all — checkpoints are written by `C` and read by `V`; the app never touches them, so it cannot forge or tamper.
- `step_up_states`: store needs `SELECT, INSERT, DELETE` and **no `UPDATE`**. Evidence: `Begin` does `DELETE … WHERE expires_at < now()`, `DELETE … WHERE session_id`, `INSERT` (`internal/auth/stepup_store_postgres.go:38-58`); `Complete` does `DELETE … RETURNING` (`:75-77`) and `SELECT … FOR UPDATE` (`:90-92`). The `UPDATE` in `Complete` (`:122-124`) is on **`sessions`**, not `step_up_states`.

### Where the grants live
Grants must run **as the owner** (migrator), so put REVOKE/GRANT + `ALTER DEFAULT PRIVILEGES` in a **migration** (migrations run as owner, §0), not only in `init.sql`. The migration must **enumerate and grant each existing partition** (via `pg_inherits` / `pg_partition_tree(‘audit.audit_log’)`), not assume the parent grant suffices. Guard role references with `DO $$ … IF EXISTS (SELECT FROM pg_roles WHERE rolname='chatplatform_app') $$` so the migration is a no-op where a role isn't provisioned (keeps single-role dev/test migrating cleanly). The per-partition GRANT/REVOKE for **future** partitions lives in the partition-maintenance code path (above), which also runs as `M`.

### Dev (`init.sql`) vs. production
- **Dev — do the split so the property is tested.** `deploy/dev/postgres/init.sql` (`:8-23`) currently creates one `chatplatform` with `GRANT ALL`. Update it to create `chatplatform` (owner/migrator) plus `chatplatform_app` (runtime), and `chatplatform_checkpoint`/`chatplatform_verify` for the operator binaries. The dev server connects as `chatplatform_app`; `cmd/migrate`/startup-migration connects as `chatplatform`. Document the distinct connection identities.
- **Server startup migration is the sharp edge.** `cmd/server/main.go:206-220` runs migrations as the runtime user. If runtime becomes non-owner `chatplatform_app`, startup DDL **fails**. Resolve by **gating the startup `RunMigrations` call to dev** and requiring `cmd/migrate` (as migrator) in the deploy pipeline for STANDARD/SCALED (matches `cmd/migrate`'s purpose; ties into TM-001 hardened-deploy). Alternative: a separate `CHATPLATFORM_MIGRATE_DB_USER`/DSN used only for the startup migration path.

### Production role provisioning
Document in `deploy/` that operators create the four roles above (only `chatplatform_migrator` owns schema), plus the **external-anchor credential** (§1.6) which belongs to *none* of them. This is config/ops, surfaced in the deployment profile.

---

## 4. Migration + backfill

**Migrations (new, sequential after 000056):**
1. `0000NN_audit_row_hmac.up.sql` — `ADD COLUMN row_hmac BYTEA`, `ADD COLUMN epoch BIGINT`, index on `epoch` (+ optional `hmac_key_id`). Nullable so existing rows / dev-without-key remain valid. `down` = `DROP COLUMN` (reversible).
2. `0000NN_audit_schema_move.up.sql` — `CREATE SCHEMA audit`; `ALTER TABLE audit_log SET SCHEMA audit`; move the partition-create routine to target `audit`. `down` = move back to `public`.
3. `0000NN_audit_checkpoints.up.sql` — create `audit.audit_checkpoints`. `down` = `DROP TABLE`.
4. `0000NN_audit_least_privilege.up.sql` — REVOKE/GRANT + `ALTER DEFAULT PRIVILEGES IN SCHEMA audit` per the §3 matrix, all behind `pg_roles` guards. `down` = restore prior grants (best-effort; documented).

**Backfill (existing rows have `row_hmac = NULL`, `epoch = NULL`):**
- Runs in Go (needs the key). Add a `cmd/audit-verify` backfill mode (or one-shot flag) that streams `row_hmac IS NULL` rows in `id` order, computes `epoch` from each row's `timestamp` and the MAC, and writes both. Runs as **`chatplatform_migrator`** (the app role has no UPDATE) — a legitimate one-time privileged step, consistent with treating backfill as migration-time.
- **Genesis / first checkpoints:** after backfill, generate checkpoints for every historical epoch from the earliest backfilled `epoch` to the last closed+settled epoch (contiguous, empty epochs included), fold from genesis constant `HMAC-K("audit-genesis")`, and **export each digest to the external anchor** so pre-existing history is anchored.
- **Legacy caveat:** rows written before the key existed (dev) stay NULL and are reported as *unsigned* (not *tampered*) — mirror PAT legacy-mode (`pat.go:207-248`). Document that pre-key history is not tamper-evident.

---

## 5. Verification (proving it works)

**Tamper-evidence tests (`internal/audit`):**
1. Insert events with a known key; recompute `row_hmac` independently; assert stored == expected — including a `detail` with keys in **scrambled** input order → same MAC after JSONB round-trip + re-canonicalization. *Load-bearing test for §1.2.*
2. Mutate a row (`UPDATE … via a privileged test conn`), run verifier, assert detection at that id.
3. **Epoch boundary stability (BLOCKING-2 regression guard):** open a transaction that INSERTs a row with an artificially older `epoch`/timestamp and **hold it open**; sign that epoch's checkpoint; then commit the held txn; run verifier and assert the late row is *detected* (rolling mismatch vs anchored digest), i.e. the signed epoch set never silently changed. Also assert the settle-delay/`pg_stat_activity` guard defers signing while the long txn is open.
4. **Deletion vs idle (BLOCKING-1):** (a) delete a row covered by an anchored checkpoint; run verifier against the stored anchor; assert *deletion* is reported for that epoch. (b) delete the latest DB checkpoint row *and* its covered suffix; assert the verifier still reports deletion because the **anchored** digest for that epoch has no DB counterpart. (c) an idle epoch (empty, anchored) reconciles and is reported *idle*, not tampered.
5. Insert a forged row with no valid MAC (attacker with DB access, no key); assert verify flags it.
6. Concurrency: N goroutines / simulated replicas inserting in parallel produce all-valid per-row MACs and land in the correct epochs (no ordering dependency) — guards the "no serialization" claim.

**Completeness tests (§2):**
7. `LogSync` for a durable action returns an error when the store insert fails, and the caller fails closed (no silent success); the durable-failure counter increments; a drop/fail alarm record is emitted to the anchor exporter (assert via a fake exporter).
8. Best-effort drop still increments `chatplatform_audit_events_dropped_total` and is surfaced to the exporter.

**Least-privilege tests (integration, real Postgres — cf. `internal/platform/db/db_integration_test.go`):** each row/cell of the §3 matrix is a test. All run as `chatplatform_app` unless stated.
9. **Parent, no mutation:** `INSERT` into `audit.audit_log` succeeds; `UPDATE`/`DELETE`/`TRUNCATE` on the parent `audit.audit_log` **fail** (insufficient privilege).
10. **Existing partition, direct-bypass closed:** `INSERT` **directly** into an existing partition `audit.audit_log_YYYY_MM` succeeds, but `UPDATE`/`DELETE`/`TRUNCATE` **directly** on that partition **fail** — proving the parent grant is not bypassable by targeting the partition, and that the per-partition REVOKE landed on the partition's own `relacl`.
11. **Future partition, at creation:** as `chatplatform_migrator`, create a **new future partition** in `audit` via the partition-maintenance code path; then as `chatplatform_app` assert `INSERT` into the new partition **succeeds** while `UPDATE`/`DELETE`/`TRUNCATE` on it **fail**; assert its `relacl` is exactly `SELECT, INSERT` for A (and `SELECT` for C/V), that `public`'s broad default privileges did **not** reach it, and that this holds even though `ALTER DEFAULT PRIVILEGES` alone is not the sole mechanism (the create-path GRANT/REVOKE is what guarantees it). *Load-bearing test for the partitioned-table gap.*
12. **Sequence — USAGE only:** `chatplatform_app` has `USAGE` on the shared `audit.audit_log_id_seq` (so `INSERT`/`nextval()` works) and **nothing more** — assert no `SELECT`/`UPDATE` on the sequence (e.g. `SELECT last_value FROM audit.audit_log_id_seq` is denied).
13. **Ownership:** assert `pg_class.relowner` = `chatplatform_migrator` for **every** `audit.*` object — the parent, **every** partition (existing and the newly-created one from 11), the sequence, and `audit_checkpoints` — and that `chatplatform_app` owns **no** `audit.*` object (owner bypass of REVOKE is thus impossible).
14. **Checkpoints isolation:** `SELECT` on `audit.audit_log` succeeds (admin query intact); **any** access (`SELECT`/`INSERT`/`UPDATE`/`DELETE`) to `audit.audit_checkpoints` **fails** for A.
15. `step_up_states`: as `chatplatform_app`, `SELECT`/`INSERT`/`DELETE` succeed, `UPDATE` fails — and run the existing `stepup_store_postgres_test.go` scenarios under the restricted role end-to-end.
16. **Migration/startup identity:** migrations apply cleanly as `chatplatform_migrator`; startup `RunMigrations` as `chatplatform_app` is gated off in non-dev (or fails visibly), per §3.

**Regression:** existing `internal/audit/store_test.go`, `middleware_test.go`, and `internal/admin/handler_test.go` (audit query mock) stay green — the SELECT column set is unchanged.

---

## 6. Task breakdown (each independently testable)

1. **Canonicalization + MAC helper** — add `Event.ID int64` (for verifier ordering) + epoch handling; implement `audit.CanonicalBytes` (incl. `epoch`) and `audit.RowHMAC(key, *Event)`; deterministic `detail` canonicalization. Unit tests (scrambled-key `detail`). *No DB.*
2. **Store signing** — `Store.WithHMACSecret`; `Insert`/`BatchInsert` compute `epoch` + write `row_hmac`/`epoch` (NULL when no key). Store tests with pgxmock.
3. **Migration: `row_hmac` + `epoch` columns** (+ index, + optional `hmac_key_id`), up/down. Migration test.
4. **Key wiring** — `audit_hmac_secret` in `cmd/secrets-init`; resolve + inject in `cmd/server/main.go`. Startup log of source (vault/env/none).
5. **Durable delivery (§2)** — `Logger.LogSync`; route durable action classes through it; new counters; fail-closed at call sites (`auth.login`, `admin.*`, `platform.admin.*`, step-up). Tests 7–8.
6. **Epoch checkpoint job** — `cmd/audit-checkpoint`: settled-epoch selection, `pg_stat_activity` settle guard, incremental rolling fold, gapless empty-epoch checkpoints. Tests 3, 6 (genesis + incremental).
7. **External anchor exporter (§1.6)** — `CheckpointExporter` interface + SIEM/log implementation (default) and WORM implementation; wire into the checkpoint job (export-before-advance, `anchored_at`/`anchor_ref`). Tests 4a–4c with a fake exporter.
8. **Verifier** — `cmd/audit-verify`: per-row + anchor reconciliation, constant-time compare, idle-vs-deletion reporting. Tests 2, 4, 5.
9. **Backfill** — migrator-role one-shot to sign pre-existing rows (compute `epoch`), then genesis + historical epoch checkpoints exported to the anchor. Test on a seeded table.
10. **Dedicated `audit` schema move** — migration `SET SCHEMA`; partition routine + app `search_path`/schema-qualification. Migration + query regression tests.
11. **Least-privilege migration** — REVOKE/GRANT + `ALTER DEFAULT PRIVILEGES IN SCHEMA audit` per the §3 matrix, behind `pg_roles` guards. Up/down.
12. **Role provisioning (dev)** — `deploy/dev/postgres/init.sql`: create `chatplatform` (owner) + `chatplatform_app`/`chatplatform_checkpoint`/`chatplatform_verify`; wire distinct DB users per binary in dev compose/quadlets. Integration tests 9–16.
13. **Startup-migration gating** — restrict startup `RunMigrations` (`main.go:206-220`) to dev; document migrate-as-deploy-step for non-dev (coordinate with TM-001).
14. **Docs** — deployment profile: four-role provisioning, external-anchor credential + sink choice, key management, running `cmd/audit-checkpoint`/`cmd/audit-verify`, epoch/settle/cadence tuning.

Suggested order: 1→2→3→4 (signing works, dev-safe); 5 (completeness); 6→7→8→9 (settled epochs, anchoring, verify, backfill); 10→11→12→13 (least-privilege); 14. Tasks 1–9 and 10–13 are largely independent tracks after 1–3.

---

## 7. Non-goals / scope boundaries

- Tightening grants on tables **other than** `audit_log`, `audit_checkpoints`, `step_up_states` (the role split + `audit` schema enable it; the sweep is a follow-up).
- The choice of a specific SIEM/WORM/ledger product for the external anchor — the design specifies the *interface* and *guarantees*; product selection is per-deployment ops.
- DB-level `pgaudit` — out of scope; the HMAC + anchored-checkpoint scheme is the baseline.
- **Narrowed from rev 1:** fire-and-forget / drop-on-backpressure is preserved for **best-effort** classes only; durable classes now get synchronous, fail-closed semantics (§2).

---

## 8. Resolved questions (rev 2)

- **Deletion detection without a same-domain trust anchor** → checkpoint *digests* exported to an external anchor (SIEM / WORM / signed ledger), separate credential/domain; verifier compares against the anchored sequence (§1.6). *Resolves BLOCKING-1.*
- **Stable coverage boundary under concurrency** → settled, immutable wall-clock epochs (assigned at enqueue) with a settle delay `D` past the max enqueue→commit latency; late commits provably cannot join an already-signed epoch, and the fail-safe verifier catches the impossible case (§1.4–1.5). *Resolves BLOCKING-2.*
- **Completeness vs authenticity** → durable/synchronous, fail-closed writes for `auth.*`/`admin.*`/`platform.admin.*`/step-up; externally-monitored + externally-anchored drop signals for best-effort (§2). *Resolves the delivery gap.*
- **Least-privilege concreteness** → explicit privilege matrix + dedicated `audit` schema so broad `public` default privileges never auto-grant `UPDATE`/`DELETE` on future audit partitions; every cell is a required test (§3, §5.9–16). *Resolves the privilege-matrix gap.*
- **Primary scheme** → per-row HMAC (b) + externally-anchored epoch checkpoints (c). Chaining (a) rejected as primary (serialization on hot path).
- **Checkpoint writer identity** → separate `chatplatform_checkpoint` role; the app has **no** access to `audit.audit_checkpoints`, so it cannot forge checkpoints.

## 9. Remaining open questions (deployment-profile decisions, not blockers)

1. **Epoch length + settle delay.** Default `EPOCH_SECONDS = 3600`, `D = 300s`. Acceptable deletion window (`EPOCH_SECONDS + D`), or tighter (e.g. 5-min epochs) for lower latency at higher checkpoint/anchor volume?
2. **External anchor sink per profile.** SIEM/log (STANDARD default) vs WORM object-lock (SCALED) vs signed ledger (high-assurance)? Which product, and where do its write-only credentials live?
3. **Key.** Confirm dedicated `audit_hmac_secret` (recommended). Include `hmac_key_id` + keyring for rotation now, or defer (document that rotation invalidates old-row verification)?
4. **Startup migration.** OK to stop auto-migrating on startup in non-dev (require `cmd/migrate`), or keep it via a separate migrate DSN?
5. **Transactional durable audit.** Adopt same-transaction audit inserts for the highest-value mutations (`admin.user.delete`/`suspend`, `platform.admin.*`) now, or ship synchronous-`LogSync` first and add transactional joins later?
6. **Verifier surface.** `cmd/audit-verify` CLI (recommended) only, or also a thin read-only admin endpoint?
7. **`Event.ID` addition.** Adding `ID int64` to `audit.Event` (`types.go:10`) touches the struct used across handlers via `LogEvent*` — confirm no serialization contract depends on the current field set (`middleware.go:37-77`).
8. **Future upgrade.** If deletion latency (≤ `EPOCH_SECONDS + D`) proves unacceptable, revisit a keyed MAC-chain (fold `prev_hmac` into each row's MAC) despite its serialization cost.

---

## Appendix — key citations

- Event schema: `internal/audit/types.go:10-20`
- Async single-writer batch path (drop-tolerant): `internal/audit/audit.go:14-17,44-60,72-115`
- Insert/BatchInsert/Query: `internal/audit/store.go:30-144`
- Admin read path (must not break): `internal/admin/handler.go:61-63,264-286`
- Security-critical event call sites: `internal/auth/handler.go:182`; `internal/admin/handler.go:151,227,245,398,565`; `internal/admin/profile_handler.go:90`; `internal/authz/adminctl/adminctl.go:47,80`
- Audit table (partitioned, BIGSERIAL id, auto-partitions): `internal/platform/db/migrations/000008_create_audit_log.up.sql:2-39`
- `step_up_states` schema + store ops: `internal/platform/db/migrations/000055_step_up_states.up.sql`; `internal/auth/stepup_store_postgres.go:36-135`
- Dev blanket GRANT ALL: `deploy/dev/postgres/init.sql:8-23`
- Migrations run as runtime role: `cmd/server/main.go:206-220`; `cmd/migrate/main.go:23-33`; `internal/platform/db/db.go:66-82`
- HMAC pattern to mirror: `internal/auth/pat.go:64-79,159-205`
- Secret resolution / key install / log-export pipeline: `internal/platform/vault/secrets.go:16-28`; `internal/platform/vault/crypto.go:23-50`; `cmd/server/main.go:145-161,222-224`; `cmd/secrets-init/main.go:63-69`
- Audit store/logger wiring: `cmd/server/main.go:351-355`
