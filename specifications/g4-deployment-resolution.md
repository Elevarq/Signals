# G4 Deployment Resolution — Behavioral Specification

## Status

ACTIVE

Spec version: 1.0
Issue: [Elevarq/Signals#925](https://github.com/Elevarq/Signals/issues/925)

## Purpose

The G4 qualification gate (`scripts/release-gates/ci-infra/provision-k8s.sh`)
must assert that the candidate chart's Deployment rolls out and becomes Ready.
Before #925 it asserted on a hardcoded `deploy/signals`, but the chart names the
Deployment `<release>-signals` (`templates/deployment.yaml`:
`{{ .Release.Name }}-signals`), so for the default release `signals` the real
object is `signals-signals`. The gate therefore failed with
`deployments.apps "signals" not found` on an otherwise healthy install (pod
`1/1 Running`, `/readyz 200`) — a false negative that blocked a good candidate.

This spec makes G4 resolve the Deployment dynamically from the chart's Helm
instance labels, with explicit single-match, Helm-ownership, and candidate-image
assertions, so the gate can never again fail (or pass) on an incorrect harness
assumption about resource names.

## Interfaces

- `scripts/release-gates/ci-infra/resolve-candidate-deployment.sh` — defines:
  - `resolve_candidate_deployment <ns> <release> <expected_image>` — selects
    Deployments by `app.kubernetes.io/name=signals,app.kubernetes.io/instance=<release>`,
    asserts exactly one match owned by the Helm release whose `signals` container
    runs `<expected_image>`, and prints the resolved name. `kubectl` is invoked
    via `${KUBECTL:-kubectl}` for testability.
  - `assert_deployment_ready <ns> <release> <expected_image>` — resolves, then
    asserts `kubectl rollout status` + `kubectl wait --for=condition=available`
    on the RESOLVED name.
- `provision-k8s.sh` sources the helper and calls `assert_deployment_ready` in
  BOTH G4 legs (zero-target install; unreachable-target upgrade).
- `scripts/release-gates/ci-infra/jkl-db-readiness.sh` — the shared G4-JKL
  DB-fixture readiness / collection-account provisioning / pre-start verification
  functions: `mysql_server_ready`, `mysql_provision_ro`, `mysql_verify_ro`, and the
  PostgreSQL equivalents `pg_server_ready`, `pg_provision_ro`, `pg_verify_ro`.
  `provision-jkl.sh` sources this and calls them for every fixture before starting
  Signals; the behavioural regression (`jkl-db-readiness-test.sh`) sources the SAME
  file — one code path, no reimplementation. `${DOCKER:-docker}` indirection keeps
  the functions driveable by the regression with a stubbed docker.

## Rules

- **G4DR-R001** — G4 resolves the candidate Deployment by the chart's Helm
  instance labels (`app.kubernetes.io/name=signals` +
  `app.kubernetes.io/instance=<release>`), never a hardcoded name. Resolution
  works for the actual chart-generated name (`<release>-signals`) and for custom
  release names and chart fullname overrides.
- **G4DR-R002** — Exactly one Deployment must match the selector. Zero matches
  or more than one match fail the gate with actionable diagnostics (the selector,
  namespace, and the matched names); `.items[0]` is never selected blindly.
- **G4DR-R003** — The resolved Deployment must be owned by the installed Helm
  release in the target namespace (`app.kubernetes.io/managed-by=Helm` and
  annotations `meta.helm.sh/release-name=<release>`,
  `meta.helm.sh/release-namespace=<ns>`); otherwise the gate fails.
- **G4DR-R004** — The resolved Deployment's `signals` container must run the
  intended candidate image; a mismatch fails the gate (the gate qualifies the
  EXACT candidate image, never a stray image that happened to match labels).
- **G4DR-R005** — Both G4 legs assert rollout completion AND readiness on the
  resolved Deployment. A rollout or readiness failure fails the gate — the
  assertion is never weakened or skipped.
- **G4DR-R006** — The leg-2 unreachable-target configuration MUST be
  daemon-valid so the process starts and the readiness decoupling (#922) is
  actually exercised, using a PRODUCTION-SAFE TLS configuration — NOT a
  security-policy override (#927). Leg 2 MUST use `sslmode=verify-full` (or
  `verify-ca`) with `sslRootCertFile` pointing at a CA present in the image
  (the bundled `ca-certificates`), and MUST NOT set
  `SIGNALS_ALLOW_INSECURE_PG_TLS` or a weak sslmode. `verify-full` validates
  offline (the CA is read only when a connection is built, which never succeeds
  against the unreachable host), so the daemon starts and readiness is proven
  independent of reachability without weakening the TLS policy. A leg-2 config
  the daemon rejects at validation, or one that relies on the insecure-TLS
  override, is a harness defect, not product evidence.
- **G4DR-R007** — A provisioning gate MUST locate a target's scheduled export by
  the authoritative identity INSIDE the artifact (`metadata.json` `target_name`),
  never by assuming the target name appears in the export FILENAME. The product
  names scheduled exports `<instance>-t<targetID>-<timestamp>.zip` (by numeric
  target ID — `internal/export/scheduled.go`), so a filename pattern of the
  target name never matches and yields a false "no export" (#929). Resolution is
  performed by ONE shared production function (`jkl_resolve_export.py`) that both
  the gate (`provision-jkl.sh`) and its behavioural regression invoke — never a
  reimplemented equivalent. Verification is BEHAVIOURAL: the regression builds
  representative export ZIPs and exercises the real resolver, and every negative
  scenario demonstrates an actual non-zero rejection (#930).
- **G4DR-R008** — Export resolution distinguishes legitimate historical
  duplicates from ambiguous evidence. Multiple exports with the SAME `target_name`
  AND the SAME `target_identity` (host/port/dbname/user), differing only by
  snapshot timestamp, are legitimate history: the resolver returns the NEWEST, so
  a stale export never masquerades as the fresh one. Multiple exports with the
  same `target_name` but DIFFERENT `target_identity` are AMBIGUOUS and MUST be
  rejected (the name maps to more than one source cluster). A zip with a missing
  or malformed `metadata.json`, or an engine that does not match the expected
  engine, MUST NOT satisfy a target assertion.
- **G4DR-R009** — Collection FRESHNESS is proven ONLY by a change in the
  snapshot's `id` (`snapshots.ndjson`), never by `collected_at`, `generated_at`,
  filename timestamps, or filesystem mtime. A phase that must demonstrate a new
  collection records each target's baseline snapshot_id BEFORE triggering the
  cycle; a healthy target MUST advance to a snapshot_id that differs from its
  baseline; an unavailable target's re-exported historical snapshot retains its
  previous snapshot_id and MUST be classified STALE and NEVER counted as a new
  collection. No ordering is assumed over snapshot_ids — freshness is inequality
  vs the recorded baseline. A missing, malformed, or ambiguous (>1 distinct)
  snapshot identity fails closed. Freshness is computed by the SAME shared
  resolver (`jkl_resolve_export.py --assert-new-since`) the gate and its
  behavioural regression invoke.

- **G4DR-R010** — The G4-JKL harness chowns the shared export directory to the
  signals uid so the collector container can write exports; the runner therefore
  cannot delete that directory's contents. Clearing the export directory between
  phases is NECESSARY (not optional): with `export_on_collect` the daemon writes
  one export per target per cycle and does not prune to exactly-one-per-target, so
  exports accumulate across phases; combined with the `min_snapshot_interval`
  throttle, the resolver's newest-wins can then resolve a HEALTHY target to a
  throttle-reused snapshot_id equal to the baseline and mis-classify it STALE
  (verified empirically against candidate #5: with no cleanup all three targets
  reported stale in partial failure). The clear MUST go through the single shared,
  fenced function `clear_qualification_exports` (jkl-clear-exports.sh) — the same
  function the behavioural regression exercises — never a bare or inline `rm`. The
  function is privileged (`sudo`, because the dir is signals-uid-owned) but fenced
  so deletion cannot escape the provisioned fixture: it refuses an empty, non-
  absolute, `..`-containing, system/`$HOME`, or non-`exports`-basename path;
  rejects a symlinked export directory OR any symlinked PARENT component
  (canonicalizes the path and requires the realpath to equal the non-symlink
  absolute path, then acts only on that canonical path); and removes only `*.zip`
  within the exact directory (no recursion, no symlink indirection). A symlinked
  path is rejected and files outside the fixture are never touched. Harness-execution
  only; no product or chart behaviour changes; no customer instruction requires
  privileged snapshot deletion (#932/#933).

- **G4DR-R011** — Before Signals is started, the G4-JKL harness MUST, for EVERY
  DB fixture (MySQL AND both PostgreSQL), prove the REAL networked server is
  serving, provision the least-privilege collection account FAIL-LOUD, and prove
  that EXACT account authenticates over TCP to its EXACT target database. This
  closes the candidate-#6 failure proven from the preserved diagnostics
  (`container-g4-mysql.log`: the official mysql image's temporary init server is
  ready on the socket at `port: 0` before the real server is ready on TCP 3306;
  `container-g4-signals.log`: `connection refused` then `Error 1045 Access denied
  for user 'signals_ro'`, `collectors_total=0`, `circuit_opened`, no MySQL export):
  - **Readiness** — a bare socket `mysqladmin ping` is PROHIBITED as the MySQL
    readiness signal because it answers the temporary init server. Readiness is
    `mysql_server_ready`: an authenticated root SELECT over the socket AND a TCP
    `127.0.0.1:3306` handshake — the forced-TCP probe is the real-vs-temp
    discriminator (the temp server listens on port 0 only, never on TCP). For
    PostgreSQL, `pg_server_ready` requires an authenticated TCP SELECT (not
    `pg_isready` alone, which does not prove the role can log in).
  - **Provisioning** — `mysql_provision_ro` / `pg_provision_ro` create the
    collection account + grants idempotently and FAIL LOUD; a `|| true`-swallowed
    provisioning step (the exact #934 defect that left `signals_ro` missing) is
    PROHIBITED.
  - **Pre-start verification** — `mysql_verify_ro` / `pg_verify_ro` run
    authenticated SQL as the collection account over TCP against the configured
    target database; Signals MUST NOT start unless this passes for every target.
  - All phases run through the single shared `jkl-db-readiness.sh` functions the
    behavioural regression (`jkl-db-readiness-test.sh`) exercises — no
    reimplementation. No arbitrary sleeps (each wait is a bounded poll gated on the
    probe outcome and fails closed) and no weakened authentication; credentials are
    passed via `MYSQL_PWD`/`PGPASSWORD` and never appear on the argv or in logs.
    Harness-execution only — no product or chart behaviour changes.

## Invariants

- **INV-G4DR-01** — The gate never asserts on a hardcoded Deployment name; the
  asserted object is always the one resolved from live cluster state by label.
- **INV-G4DR-02** — Resolution is read-only and changes no cluster state; it is
  purely an assertion input.

## Failure conditions

| Trigger | Response |
|---|---|
| Zero Deployments match the selector | fail with the selector + ns + inspect hint |
| More than one match | fail, list the matched names, refuse the ambiguous match |
| Match not owned by the Helm release/ns | fail (managed-by / release-name / release-namespace mismatch) |
| `signals` container runs a non-candidate image | fail with actual vs expected image |
| Rollout or readiness does not complete in time | fail (gate stays red) |
| A DB fixture's real server never becomes ready (temp init server only / no TCP) | fail closed before Signals starts (`mysql_server_ready`/`pg_server_ready`) |
| Collection-account provisioning errors | fail LOUD, never swallowed (`mysql_provision_ro`/`pg_provision_ro`) |
| The collection account cannot authenticate over TCP to its target db | fail closed before Signals starts (`mysql_verify_ro`/`pg_verify_ro`) — the candidate-#6 Error 1045 is caught pre-start |

## Non-functional requirements

- **Portability** — runs on the CI runner and macOS bash; `kubectl` indirection
  (`${KUBECTL}`) keeps the resolver unit-testable with no live cluster.
- **No gate weakening** — purely corrects the asserted object; timeouts, probes,
  storage, and the two-leg #922 readiness assertions are unchanged.

## Traceability

See `features/signals/traceability.md` (G4DR-R001..R011).

## G4DR-R012 — Verify the real reader and collection request (#931)

Provision the JKL exchange before startup. The unprivileged qualification
runner must differ from the producer and read all three 0640 archives through
the directory's inherited group. Reject root, owner-only reads, inaccessible
files and post-publication permission repairs. Report access denial separately
from an absent export. Preserve the fenced cleanup.

Verify the automatic first cycle. After restart and during the outage, issue
an authenticated `signalsctl collect now --force` request on the private
fixture. Require a request ID and match each successful completion and
published snapshot to that request, in addition to R009. Require a failed
completion for the offline database and its unchanged historical ID. Help
output, empty baselines, a queued request alone and stale healthy exports
cannot qualify the candidate.
