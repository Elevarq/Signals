# Qualification Provisioning Diagnostics — Behavioral Specification

## Status

ACTIVE

Spec version: 1.0
Issue: [Elevarq/Signals#923](https://github.com/Elevarq/Signals/issues/923)

## Purpose

When a qualification provisioning stage fails (e.g. a Helm install whose pod
never becomes Ready), the operator must be able to see *why* without reproducing
it. Before #923 all three provisioning stages (`provision-k8s.sh`,
`provision-jkl.sh`, `provision-storage.sh`) ran `trap cleanup EXIT` and tore the
cluster/containers/mounts down **without capturing any diagnostics**, so a CI
failure was opaque (`context deadline exceeded`, nothing else) and the G4
install-timeout (#922) had to be reproduced locally to diagnose.

This spec makes every provisioning stage capture a full diagnostic bundle
**before** teardown, preserve it as a workflow artifact even on failure, redact
secrets, and never alter the stage's exit status.

## Interfaces

- `scripts/release-gates/ci-infra/capture-gate-diagnostics.sh` — defines
  `capture_gate_diagnostics <label> [namespace] [release]`, writing a bundle to
  `${GATE_DIAG_DIR:-<cwd>/gate-diagnostics}/<label>/`. Captures (best-effort,
  never fatal): `docker ps -a` + per-container logs/state, `df`, `mount`; when a
  kubectl context exists — nodes (+describe), pods (+describe), events, PVC/PV/
  StorageClass, per-pod current+previous logs, and `exec … id` + `/data` perms;
  when a helm release is named — `helm status`/`get manifest`/`get values`. All
  output passes through a secret-redaction filter.
- Each provisioning stage sources the helper and installs an EXIT trap of the
  form `on_exit() { local rc=$?; capture_gate_diagnostics <label> …; cleanup;
  exit "${rc}"; }`.
- `release-staged.yml` sets `GATE_DIAG_DIR` and uploads it as the
  `gate-diagnostics-<version>` artifact with `if: always()`.

## Rules

- **RGD-R001** — Every qualification provisioning stage captures its diagnostic
  bundle **before** running teardown/cleanup, on any exit (success or failure),
  via an EXIT trap that invokes the capture then the cleanup — never the reverse.
- **RGD-R002** — The capture never changes the stage's exit status: the trap
  records `rc=$?` first and re-exits with it after capture + cleanup; the capture
  itself is best-effort and swallows its own errors.
- **RGD-R003** — Captured output is redacted of credential-shaped values before
  being written: key/value credentials (`password`/`token`/`secret`/`api_key`/
  `seed`), `Bearer` tokens, DSN passwords (`scheme://user:pass@host`), and PEM
  private-key / signing material. The capture never dumps `kubectl get secret
  -o yaml`.
- **RGD-R004** — The diagnostic bundle is uploaded as a workflow artifact **even
  when qualification fails** (`if: always()`), so the failure is diagnosable from
  the run without a local reproduction.

## Invariants

- **INV-RGD-01** — No provisioning stage tears down its infrastructure before its
  diagnostics are captured.
- **INV-RGD-02** — Diagnostics capture is strictly observability: it never
  changes a gate's pass/fail outcome or the process exit code.

## Failure conditions

| Trigger | Response |
|---|---|
| A provisioning stage exits non-zero | diagnostics captured before cleanup; original non-zero code preserved; bundle uploaded |
| Capture itself hits an error (no cluster, missing tool) | swallowed (`|| true`); the stage's exit code is unaffected |
| Secret-shaped value in captured text | redacted to `<REDACTED>` before write |

## Non-functional requirements

- **Portability** — the helper runs on macOS bash 3.2 (preflight) and CI bash;
  no `mapfile`/`declare -A`.
- **No gate weakening** — purely additive observability (INV-RGD-02).

## Traceability

See `features/signals/traceability.md` (RGD-R001..R004).
