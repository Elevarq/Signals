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

### TC-G4DR-10: G4-JKL locates exports by metadata target_name, not filename (boundary)

**Rule:** G4DR-R007

**Given:** `provision-jkl.sh` and the product's export naming
(`<instance>-t<targetID>-<timestamp>.zip`).

**When:** its export-presence logic is inspected.

**Then:** it locates each target's export by the `target_name` inside
`metadata.json` (via `zip_for_target`), and does NOT assume the target name
appears in the export filename (no `*<target>*.zip` pattern).

**Verified by:** `scripts/release-gates/ci-infra/deploy-resolver-test.sh`
(static assertion over `provision-jkl.sh`).

**Expected Result:** Pass.
