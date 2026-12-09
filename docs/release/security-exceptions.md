# Security scanner exceptions (accepted risk, documented)

Per Release Protocol Gate C, every unfixed HIGH/CRITICAL finding that is
accepted rather than fixed is recorded here with its justification, so the
acceptance is auditable and not a silent dismissal. Each entry maps to a
dismissed code-scanning / scanner alert.

## SEC-EX-001 — ClickHouse `sslmode=require` disables certificate verification

- **Scanner / rule:** CodeQL `go/disabled-certificate-check` (CWE-295), HIGH.
- **Location:** `internal/clickhouse/conn.go` — `resolveTLS()`, the `require`
  branch (`InsecureSkipVerify: true`).
- **Status:** accepted risk, by design. Alert dismissed `won't fix`.
- **Specification:** `specifications/clickhouse-connection-hardening.md`
  CCH-R002 / CCH-R003 — the ClickHouse backend mirrors PostgreSQL `sslmode`
  semantics, where `require` means **encryption is required but the server
  certificate is intentionally NOT verified**. This is deliberate parity with
  PostgreSQL's documented `require` mode, not a defect.
- **Why it is not a fix-it finding:**
  - `require` is **opt-in per target** and **rejected in production for every
    engine.** The production TLS floor (`config.ValidateProdTLS`,
    `internal/config/config.go`) iterates every enabled target *regardless of
    engine* and permits only `verify-ca` / `verify-full` in `prod`; `require`
    (and `disable`/`allow`/`prefer`) is a hard startup error, and
    `SIGNALS_ALLOW_INSECURE_PG_TLS` is **not permitted in prod**. `require` is
    therefore reachable only in `dev`/`lab`, and even there only behind the
    explicit `SIGNALS_ALLOW_INSECURE_PG_TLS=true` override — never silently.
  - `require` is never a default or a fallback: the ClickHouse `resolveTLS`
    returns it only for an explicit `require`/`required` sslmode. An unset
    sslmode is plaintext (`disable`) at the driver and is treated as weak
    (`prefer`) by `ValidateProdTLS`, so it too is rejected in prod — a verify
    mode whose CA is unusable fails closed (error), it does **not** fall back to
    `require`.
  - Removing `require` would **narrow a requirement** (CCH PostgreSQL-parity
    sslmode set) to satisfy a scanner heuristic — which the recovery mandate
    explicitly forbids ("do not weaken requirements to match implementation
    deficiencies").
  - The invariant INV-CCH-01 still holds: a TLS-*required* mode never silently
    downgrades to plaintext, and an unknown sslmode fails closed.
- **Residual risk:** a `require`-configured ClickHouse target in a **non-prod**
  (`dev`/`lab`) deployment with the insecure override set is encrypted but
  susceptible to an active MITM that can present any certificate — identical to
  PostgreSQL `sslmode=require`. It cannot occur in `prod`. Mitigation available
  to the customer in every environment: `verify-ca` or `verify-full` with a
  configured CA bundle.
- **Verification evidence (verified against source before dismissal):**
  - Behavior matches CCH-R002/R003 and INV-CCH-01: `internal/clickhouse/conn_tls_test.go`
    (TC-CCH-01..06) — plaintext only on `disable`/empty, `require` always
    non-nil (never plaintext), verify modes correct, bad CA fails closed,
    unknown sslmode hard error.
  - verify-ca / verify-full actually verify chain + hostname (and reject
    untrusted CA / hostname mismatch) over a live handshake:
    `internal/dbtls/*_test.go` (the shared verify crypto ClickHouse uses).
  - `require` is rejected in prod for every engine (bounds the residual risk):
    `tests/signals_post_031_test.go` — `TestValidateProdTLSRejectsRequireAcrossEngines`.
  - No auth bypass: `internal/collector/clickhouse_session.go` resolves
    credentials through the shared `resolveCredential` path (same resolver as
    every engine); `require` is transport-only and does not skip credential
    resolution — cloud/IAM/secret-store/mTLS restrictions are unaffected.
- **Scope of dismissal:** this single alert instance only (per-alert dismissal
  via the code-scanning API). The CodeQL rule `go/disabled-certificate-check`
  remains enabled repo-wide; no blanket suppression, no repository-protection
  change.
- **Review:** surfaced to and accepted by the owner during the beta.4 recovery
  (CodeQL alert #68 on PR #902); independent reviewer to verify this exception
  and its test evidence.
