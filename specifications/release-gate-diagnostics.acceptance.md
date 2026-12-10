# Qualification Provisioning Diagnostics — Acceptance Cases

Derived from `specifications/release-gate-diagnostics.md` (#923).

---

### TC-RGD-01: diagnostics are captured BEFORE cleanup, and the exit code is preserved (normal + failure)

**Rule:** RGD-R001, RGD-R002, INV-RGD-01, INV-RGD-02

**Given:** a stage that sources the capture helper and installs the `on_exit`
EXIT trap, whose body then fails with a non-zero code.

**When:** the stage exits.

**Then:** the capture runs and writes its bundle **before** cleanup runs, and the
process exits with the original non-zero code (capture/cleanup do not mask it).

**Verified by:** `scripts/release-gates/ci-infra/gate-diagnostics-test.sh` (CI job
`gate-diagnostics-selftest`), exercising the real helper.

**Expected Result:** Pass when ordering is capture→cleanup and the exit code is
preserved.

---

### TC-RGD-02: captured output redacts credentials, tokens, DSNs and signing material (failure/security)

**Rule:** RGD-R003

**Given:** captured text containing `password=…`, a `Bearer …` token, a DSN
`postgres://user:secretpw@host/db`, and a PEM private key block.

**When:** it passes through the helper's redaction.

**Then:** each secret value is replaced with `<REDACTED>`; no credential,
token, DSN password, or private-key body survives.

**Verified by:** `scripts/release-gates/ci-infra/gate-diagnostics-test.sh` (CI job
`gate-diagnostics-selftest`).

**Expected Result:** Pass when all secret-shaped values are redacted.

---

### TC-RGD-03: every provisioning stage wires capture-before-cleanup (boundary)

**Rule:** RGD-R001, INV-RGD-01

**Given:** the three provisioning scripts (`provision-k8s.sh`,
`provision-jkl.sh`, `provision-storage.sh`).

**When:** their EXIT-trap wiring is inspected.

**Then:** each sources `capture-gate-diagnostics.sh` and its `on_exit` trap
invokes `capture_gate_diagnostics` before `cleanup` and re-exits with the saved
`rc`.

  test: TestProvisioningScripts_WireDiagnosticsBeforeCleanup

**Expected Result:** Pass when all three stages are wired correctly.

---

### TC-RGD-04: diagnostics uploaded even when qualification fails (integration)

**Rule:** RGD-R004

**Given:** the staged release workflow whose `qualify` job provisions G4/G5.

**When:** a provisioning stage fails.

**Then:** the `gate-diagnostics-<version>` artifact is uploaded regardless
(`if: always()`), from `GATE_DIAG_DIR`.

**Verified by:** `.github/workflows/release-staged.yml` (`Upload provisioning
diagnostics (always)` step, `if: always()`).

**Expected Result:** Pass when the bundle is preserved on failure.
