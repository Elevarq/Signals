# Candidate Qualification Architecture — Acceptance Cases

Derived from `specifications/qualify-candidate.md` (#935). The shared scripts are
exercised behaviourally by `scripts/release-gates/qualification/qualification-selftest.sh`
(CI job `qualification-selftest`), which drives the REAL
`verify-inventory.py` / `emit-gate-evidence.py` / `aggregate-decision.py` — the
same code `qualify-candidate.yml` invokes — plus static assertions over the
workflow structure. The live parallel run is exercised end-to-end when the owner
dispatches `qualify-candidate.yml` against candidate #6.

---

### TC-QC-01: inventory verification rejects a mismatched dispatch (failure)

**Rule:** QC-R001

**Given:** a build-stage `inventory.json` and a dispatch whose image digest,
chart digest, or build source SHA differs from it.

**When:** `verify-inventory.py` runs.

**Then:** a matching dispatch verifies and emits the verified candidate
descriptor (with the canonical `artifact_inventory_sha256`); each mismatched
field fails closed (exit 2) — an independently-supplied digest/SHA is never
accepted.

**Verified by:** `qualification-selftest.sh`.

**Expected Result:** Pass.

---

### TC-QC-02: gates are independent parallel jobs; failures do not block siblings (normal/structure)

**Rule:** QC-R002

**Given:** `qualify-candidate.yml`.

**When:** its job graph is inspected.

**Then:** g3/g4/g5/g6 are each their OWN job depending only on `verify-inventory`
(no gate depends on another); evidence and diagnostics uploads are guarded
`if: always()` so they are preserved for successful AND failed gates.

**Verified by:** `qualification-selftest.sh` (static assertions) and the live
dispatch (a failing G4 while G3/G5/G6 still execute — exercised in #936 and the
owner-authorized candidate-#6 run).

**Expected Result:** Pass.

---

### TC-QC-03: both-SHA provenance recorded in every evidence document (normal)

**Rule:** QC-R003

**Given:** the gate-evidence emitter and a verified candidate.

**When:** `emit-gate-evidence.py` runs.

**Then:** each document records the artifact `build_source_sha` AND the
`qualification.harness_sha`, plus `gate_contract_version`, `run_id`, and
`artifact_inventory_sha256`, conforming to the version-1 schema.

**Verified by:** `qualification-selftest.sh`.

**Expected Result:** Pass.

---

### TC-QC-04: fail-closed aggregation (normal + failure)

**Rule:** QC-R004

**Given:** per-gate evidence sets: all-success; one failed; one missing; a
duplicate (ambiguous) gate; a gate whose candidate identity differs; a gate bound
to a different `artifact_inventory_sha256`.

**When:** `aggregate-decision.py` runs.

**Then:** all-success yields `qualified` (exit 0); every other set yields
`rejected` (exit 2) with an explicit reason — missing, failed, ambiguous,
identity mismatch, or obsolete/unverified inventory binding. Success is never
inferred from absence.

**Verified by:** `qualification-selftest.sh`.

**Expected Result:** Pass — each negative is an actual non-zero rejection.

---

### TC-QC-05: no rebuild — qualifies existing digests (structure)

**Rule:** QC-R005

**Given:** `qualify-candidate.yml`.

**When:** its steps are inspected.

**Then:** it contains no image/chart/binary build step (`build-push-action`,
`docker build`, `helm package`, `go build`); it pulls and validates the
digest-addressed artifacts only.

**Verified by:** `qualification-selftest.sh` (static assertion).

**Expected Result:** Pass.

---

### TC-QC-06: stable versioned evidence/decision schema (normal/boundary)

**Rule:** QC-R006

**Given:** an emitted gate-evidence document and `evidence-schema.json`.

**When:** the document is checked against the schema's required keys, and the
aggregator encounters an unsupported `schema_version`.

**Then:** emitted documents carry the required version-1 keys; the aggregator
rejects evidence whose `schema_version` it does not support.

**Verified by:** `qualification-selftest.sh`.

**Expected Result:** Pass.

---

### TC-QC-07: no promotion in the qualification workflow (structure)

**Rule:** QC-R007

**Given:** `qualify-candidate.yml`.

**When:** its steps are inspected.

**Then:** it contains no promotion/publish action (`action-gh-release`,
`cosign sign`, `docker push`, `UpdateVisibility`, a `promote:` job); it ends at
the `qualification-decision` artifact. Promotion is specified and wired in #936
under the `production` environment with explicit owner authorization.

**Verified by:** `qualification-selftest.sh` (static assertion).

**Expected Result:** Pass.

---

### TC-QC-08 — G3 fixture lifetime and credentials (#965, #972)

**Rule** QC-R008

Exercise the producer with controlled Docker calls. Reject failed temporary
directory allocation before provisioning. Interrupt both single and replicated
legs and fail them after creation. Verify scoped cleanup, nonzero status and
preservation of unrelated files. Refuse pre-existing resources, an unavailable
Docker daemon, failed removal and leftover resources even after an otherwise
successful leg. Reject root and same-writer UIDs before provisioning the
exchange. Inspect the ClickHouse authentication arguments
and test a wrong password and a valid password on the live fixture. On Linux,
a distinct writer under umask 077 must publish a 0640 file the runner can copy
directly from the prepared exchange. An unrelated user cannot read it.

Check the readiness guards on an isolated copy with more than a pipe
buffer of executable lines appended. A valid producer must pass. Inserting
a bare mysqladmin ping at the beginning must fail the socket guard.

**Verified by** g3-producer-readiness-test.sh, g3-fixture-safety-test.sh
and g3-fixture-client-test.sh.

### Storage-only diagnostic (#1186)
Verify the original inventory and G5. Require no aggregate, other gates
or promotion. Confirm the default workflow still requires all gates.
Reject version 2 evidence in the promotion consumer.
