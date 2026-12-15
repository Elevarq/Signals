# G4 Deployment Resolution — Acceptance Cases

Derived from `specifications/g4-deployment-resolution.md` (#925). All cases are
exercised by `scripts/release-gates/ci-infra/deploy-resolver-test.sh` (CI job
`deploy-resolver-selftest`), which drives the REAL resolver with a stubbed
`kubectl`. The live two-leg G4 (`provision-k8s.sh`) additionally exercises
G4DR-R001 + G4DR-R005 end-to-end against a real kind cluster.

---

### TC-G4DR-01: resolves the actual chart-generated Deployment name (normal)

**Rule:** G4DR-R001, INV-G4DR-01

**Given:** one Deployment `signals-signals`, labels
`app.kubernetes.io/name=signals,app.kubernetes.io/instance=signals`, Helm-owned.

**When:** `resolve_candidate_deployment signals-g4 signals signals-candidate:g4`.

**Then:** it prints `signals-signals` and exits 0.

**Verified by:** `scripts/release-gates/ci-infra/deploy-resolver-test.sh`.

**Expected Result:** Pass.

---

### TC-G4DR-02: resolves a custom release name + fullname override (boundary)

**Rule:** G4DR-R001

**Given:** a Deployment named `acme-fullname-override` with instance label
`acme`, Helm-owned by release `acme` in ns `acme-ns`.

**When:** `resolve_candidate_deployment acme-ns acme signals-candidate:g4`.

**Then:** it prints `acme-fullname-override` (keyed on the instance label, not a
hardcoded name) and exits 0.

**Verified by:** `scripts/release-gates/ci-infra/deploy-resolver-test.sh`.

**Expected Result:** Pass.

---

### TC-G4DR-03: zero matching Deployments fails with actionable diagnostics (failure)

**Rule:** G4DR-R002

**Given:** no Deployment matches the selector.

**When:** the resolver runs.

**Then:** it exits non-zero and reports ZERO matches with the selector, namespace
and an inspect hint.

**Verified by:** `scripts/release-gates/ci-infra/deploy-resolver-test.sh`.

**Expected Result:** Pass (gate fails closed).

---

### TC-G4DR-04: multiple matching Deployments fails and lists candidates (failure)

**Rule:** G4DR-R002

**Given:** two Deployments match the selector.

**When:** the resolver runs.

**Then:** it exits non-zero, states "expected exactly 1", and lists the matched
names; it never selects `.items[0]` blindly.

**Verified by:** `scripts/release-gates/ci-infra/deploy-resolver-test.sh`.

**Expected Result:** Pass (gate fails closed).

---

### TC-G4DR-05: a non-Helm-owned match is rejected (invalid)

**Rule:** G4DR-R003

**Given:** a single label-matching Deployment that is NOT managed by the Helm
release (`managed-by != Helm`).

**When:** the resolver runs.

**Then:** it exits non-zero with an ownership-mismatch diagnostic.

**Verified by:** `scripts/release-gates/ci-infra/deploy-resolver-test.sh`.

**Expected Result:** Pass (gate fails closed).

---

### TC-G4DR-06: wrong candidate image is rejected (invalid)

**Rule:** G4DR-R004

**Given:** a single owned Deployment whose `signals` container runs a non-candidate
image.

**When:** the resolver runs with the candidate image expectation.

**Then:** it exits non-zero with an actual-vs-expected image diagnostic.

**Verified by:** `scripts/release-gates/ci-infra/deploy-resolver-test.sh`.

**Expected Result:** Pass (gate fails closed).

---

### TC-G4DR-07: successful rollout + readiness assertion passes (normal)

**Rule:** G4DR-R005

**Given:** a resolvable owned candidate Deployment whose rollout + readiness
succeed.

**When:** `assert_deployment_ready` runs.

**Then:** it exits 0 after resolving and asserting rollout status + availability.

**Verified by:** `scripts/release-gates/ci-infra/deploy-resolver-test.sh`.

**Expected Result:** Pass.

---

### TC-G4DR-08: a readiness failure fails the assertion (failure)

**Rule:** G4DR-R005

**Given:** a resolvable Deployment whose readiness (`kubectl wait`) does not
succeed.

**When:** `assert_deployment_ready` runs.

**Then:** it exits non-zero — the gate stays red; readiness is never assumed.

**Verified by:** `scripts/release-gates/ci-infra/deploy-resolver-test.sh`.

**Expected Result:** Pass (gate fails closed).

---

### TC-G4DR-09: leg-2 uses a production-safe daemon-valid unreachable target (boundary)

**Rule:** G4DR-R006

**Given:** `provision-k8s.sh` leg 2 (the unreachable-target upgrade).

**When:** its helm `--set` flags are inspected.

**Then:** leg 2 configures `sslmode=verify-full` (or `verify-ca`) with a
`sslRootCertFile`, and does NOT set `SIGNALS_ALLOW_INSECURE_PG_TLS` or a weak
sslmode — a production-safe config the daemon accepts at validation (so it
starts and the readiness decoupling is exercised), with no security override.

**Verified by:** `scripts/release-gates/ci-infra/deploy-resolver-test.sh`
(static assertion over `provision-k8s.sh`).

**Expected Result:** Pass.

---

### TC-G4DR-10: G4-JKL export matching — behavioural, over the real resolver (normal + regression)

**Rule:** G4DR-R007

**Given:** representative export ZIPs named `<instance>-t<targetID>-<timestamp>.zip`
for three targets (2 PostgreSQL + 1 MySQL), with target-ID order differing from
configuration order, each carrying `metadata.json` (`target_name`/`engine`/
`target_identity`).

**When:** the ACTUAL production resolver `jkl_resolve_export.py` runs (the same
function `provision-jkl.sh` invokes).

**Then:** a target-name filename glob matches nothing (the old bug), while the
resolver resolves every target by metadata `target_name` with the correct engine;
a missing target export is rejected (exit 2).

**Verified by:** `scripts/release-gates/ci-infra/jkl-export-match-test.sh` (CI job
`jkl-export-match-selftest`), exercising the real resolver; plus a static wiring
assertion in `deploy-resolver-test.sh` that `provision-jkl.sh` calls the shared
resolver (no reimplementation).

**Expected Result:** Pass.

---

### TC-G4DR-11: duplicate, ambiguous, malformed, stale and engine-mismatch rejection (failure/boundary)

**Rule:** G4DR-R008

**Given:** export sets exhibiting: same target_name + same identity at two
timestamps; same target_name + different identity; missing `metadata.json`;
malformed `metadata.json`; wrong engine; and a stale + a fresh export of the
same target.

**When:** the real resolver runs per case.

**Then:** legitimate historical duplicates (same identity) resolve to the newest
(exit 0); ambiguous identity (different identity) is rejected (exit 3);
missing/malformed metadata is not matched (exit 2); engine mismatch is rejected
(exit 4); and a stale export never wins over a fresh one. (Collection-freshness
and partial-failure isolation are TC-G4DR-12.)

**Verified by:** `scripts/release-gates/ci-infra/jkl-export-match-test.sh`
(CI job `jkl-export-match-selftest`), exercising the real resolver.

**Expected Result:** Pass — each negative is an actual non-zero rejection.

---

### TC-G4DR-12: collection freshness proven by snapshot_id change, not timestamps (normal + failure)

**Rule:** G4DR-R009

**Given:** export sets exhibiting a new snapshot_id (fresh), the same snapshot_id
with a newer export timestamp, the same snapshot_id re-exported after restart, a
partial-failure set (healthy advance / down stays stale), a recovery (restored
target advances), and missing/malformed/ambiguous snapshot identity.

**When:** the shared resolver runs `--print-snapshot-id` / `--assert-new-since`
(the same function the gate `provision-jkl.sh` invokes).

**Then:** a changed snapshot_id is fresh (exit 0) — even when the new id is
lexically smaller than the baseline (inequality, not ordering); an unchanged
snapshot_id is NOT fresh (exit 6) regardless of a newer timestamp or a restart
re-export; partial failure advances healthy targets while the down target stays
stale (exit 6); recovery advances the restored target (exit 0); and missing/
malformed/ambiguous snapshot identity fails closed (exit 7).

**Verified by:** `scripts/release-gates/ci-infra/jkl-export-match-test.sh`
(CI job `jkl-export-match-selftest`), exercising the real resolver; and at runtime
by `provision-jkl.sh` (baseline-then-advance per phase).

**Expected Result:** Pass — freshness never relies on a timestamp.

---

### TC-G4DR-13: JKL export-dir cleanup — fenced, shared, behaviourally verified (boundary/failure)

**Rule:** G4DR-R010

**Given:** the shared `clear_qualification_exports` function and a representative
export directory owned by the signals uid (via `sudo chown`), with export ZIPs.

**When:** the ACTUAL function runs (the same one `provision-jkl.sh` invokes), under
a different, unprivileged qualification-runner uid.

**Then:** fence-validation refuses an empty / non-absolute / `..` / system-or-`$HOME`
/ wrong-basename / non-directory path (exit 2, deleting nothing); refuses a
symlinked export directory AND a symlinked PARENT component (exit 2) with files
outside the fixture left untouched; and on hosted Linux a bare `rm` by the
non-owner runner FAILS (the #932 defect) while the fenced
`clear_qualification_exports` SUCCEEDS (the signals-uid-owned `*.zip` are removed).
`provision-jkl.sh` clears via this function only — never an inline `rm`.

**Verified by:** `scripts/release-gates/ci-infra/jkl-clear-exports-test.sh` (CI job
`jkl-clear-exports-selftest`), exercising the real function — fence refusals run
anywhere; the permission defect/fix runs on hosted Linux + passwordless sudo (an
explicit SKIP elsewhere). Plus a static wiring assertion in `deploy-resolver-test.sh`.

**Expected Result:** Pass — fence refusals deterministic; on Linux the bare rm
fails and the fenced cleanup succeeds.

---

### TC-G4DR-14: DB-fixture readiness, fail-loud provisioning, pre-start auth verification (normal/boundary/failure)

**Rule:** G4DR-R011

**Given:** the shared `jkl-db-readiness.sh` functions and a stub `docker` modelling
the candidate-#6 shape — the temporary init server answers the local socket (and a
bare `mysqladmin ping`) immediately while the real server is not yet listening on
TCP 3306, and `signals_ro` does not exist until provisioned (an authenticated-TCP
probe as `signals_ro` fails until then); plus, on hosted Linux, a real `mysql:8.4`.

**When:** the ACTUAL functions run (the same ones `provision-jkl.sh` invokes).

**Then:** both original defects are REPRODUCED and then rejected by the fix:
- *Defect 1 (false readiness during temp init):* a bare socket `mysqladmin ping`
  (the old signal) reports READY while the real TCP 3306 server is not yet serving;
  `mysql_server_ready` FAILS closed when the real server never appears and becomes
  ready only after the real TCP 3306 handshake succeeds;
- *Defect 2 (suppressed provisioning):* the raw provisioning command fails but
  `|| true` suppresses it to success, whereas `mysql_provision_ro` FAILS loud;
- `mysql_provision_ro` FAILS loud on a provisioning error (never swallowed — the
  `|| true` defect is gone);
- `mysql_verify_ro` FAILS before provisioning (the Error 1045 condition) and PASSES
  only after `signals_ro` is provisioned (authenticated TCP to db `orders`);
- the PostgreSQL functions behave identically (the fixtures are audited the same
  way); and `provision-jkl.sh` sources the shared file, no longer uses a bare socket
  `mysqladmin ping`, calls all six functions, swallows nothing with `|| true`, and
  runs the pre-start verification BEFORE the Signals container is started.
  On hosted Linux the real `mysql:8.4` path confirms `signals_ro` cannot
  authenticate before provisioning and authenticates over TCP to `orders` after.

**Verified by:** `scripts/release-gates/ci-infra/jkl-db-readiness-test.sh` (CI job
`jkl-db-readiness-selftest`), exercising the real functions — Part A (stub docker)
runs anywhere; Part B (real `mysql:8.4`) runs on hosted Linux + Docker (an explicit
SKIP elsewhere).

**Expected Result:** Pass — each negative is an actual non-zero rejection; the fix
is demonstrated end to end.

### TC-G4DR-15 — Read before first resolution, through restart and outage

**Rule** G4DR-R012, G4DR-R009 and G4DR-R010

On Linux, demonstrate that a 0640 archive in the old producer-only group
is inaccessible to the runner. Require resolver exit 8 for denied access
and exit 2 for absence. Use the gate's real provisioning function
on a new directory. Publish as UID 10001 under umask 077, verify the
unprivileged reader can read the contents and cannot modify them, clear
through the fenced helper and repeat. Reject missing and malformed request
receipts including exit-zero CLI help. Reject mismatched completion IDs,
zero successes and an unexpected success on the offline target.

Run the actual JKL fixture with the immutable candidate. Require three
readable first-cycle exports, three new snapshots after restart and two
new snapshots with one stale history after a target is removed. Verify
the request IDs, engines and snapshot IDs without permission repairs.

Covered by `jkl-clear-exports-test.sh`, `jkl-export-match-test.sh` and
the hosted G4 job running `provision-jkl.sh`.
