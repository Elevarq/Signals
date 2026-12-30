# Candidate Qualification Architecture — Behavioral Specification

## Status

ACTIVE

Spec version: 1.0
Issue: [Elevarq/Signals#935](https://github.com/Elevarq/Signals/issues/935)
Umbrella: [Elevarq/Signals#931](https://github.com/Elevarq/Signals/issues/931)

## Purpose

The staged release workflow (`release-staged.yml`) qualifies a candidate in a
single serial `qualify` job that runs G1→G6 with `set -euo pipefail`, so the
FIRST failing gate aborts the job and the remaining gates never execute. A
single G4 harness defect therefore blocked G3/G5/G6 on every release attempt,
and the only way to retry was to rebuild a new candidate — so months of attempts
produced "one G4 problem per attempt" and never a full set of G3/G5/G6 results.

`qualify-candidate.yml` qualifies an EXISTING immutable candidate — identified by
its build-stage artifact inventory — WITHOUT rebuilding, by running the gates as
INDEPENDENT PARALLEL jobs whose failures do not block one another, and
aggregating a FAIL-CLOSED release decision. It reuses the existing gate scripts
unchanged; it changes only the orchestration. It does not promote.

This is the minimum architecture for #931 requirements 1, 2, and 4. Per-gate
requalification (3) and promotion consumption (4, promotion half) build on the
evidence/decision schema defined here and are specified in #936.

## Interfaces

- `.github/workflows/qualify-candidate.yml` — `workflow_dispatch` with inputs
  `release_version`, `image_digest`, `chart_digest`, `build_source_sha`,
  `build_run_id`. Jobs: `verify-inventory`, `g1-g2`, `g3`, `g4`, `g5`, `g6`,
  `aggregate`.
- `scripts/release-gates/qualification/verify-inventory.py` — verifies the
  dispatched identity against the original build run's `inventory.json`; prints
  the canonical `artifact_inventory_sha256`; emits the verified candidate
  descriptor.
- `scripts/release-gates/qualification/emit-gate-evidence.py` — emits one
  per-gate evidence document (success OR failure).
- `scripts/release-gates/qualification/aggregate-decision.py` — the fail-closed
  aggregator; renders the `qualification-decision` document.
- `scripts/release-gates/qualification/evidence-schema.json` — JSON Schema
  (version 1) for both document kinds; the stable #935<->#936 interface.
- The gate jobs invoke the SAME scripts `release-staged.yml` invokes:
  G1/G2 (`check-lineage.sh`, `check-traceability.sh`, `check-spec-status.sh`,
  `check-acceptance-tests.sh`, `fingerprint.sh --check`); G3
  (`ci-infra/g3-produce-evidence.sh` + `g3-matrix.sh`); G4
  (`ci-infra/provision-k8s.sh` + `ci-infra/provision-jkl.sh` + `g4-install.sh`);
  G5 (`ci-infra/provision-storage.sh` + `g5-storage.sh`); G6 (`g6-upgrade.sh`).
  No gate script is reimplemented.

## Isolated storage verification (#1186)

With storage_only selected, verify the same inventory and run only G5.
Emit its digest-bound evidence. Never emit a qualification decision in this
mode. Full qualification remains the default and requires all nine gates
at contract 3. Prior gate evidence cannot authorize promotion.

## Rules

- **QC-R001** — Inventory verification, no trust of inputs. `verify-inventory`
  downloads the ORIGINAL build-stage artifact bundle by `build_run_id` and
  asserts the dispatched `image_digest`, `chart_digest`, and `build_source_sha`
  all equal what that build run recorded in `inventory.json`. A mismatch fails
  closed — an independently-supplied digest/SHA combination is never qualified
  unless it is the one the build produced. The verified inventory's byte SHA-256
  (`artifact_inventory_sha256`) is the identity every gate binds its evidence to.
- **QC-R002** — Independent parallel gates. G3, G4, G5, G6 run as independent
  jobs; a failure in any gate MUST NOT prevent the others from executing
  (fail-fast disabled — distinct jobs do not cancel siblings; a matrix, if used,
  sets `fail-fast: false`). G1/G2 (provenance/correctness) are mandatory but run
  as their own job so they do not block runtime-evidence gates. Each gate job
  uses isolated infrastructure and captures its diagnostic bundle, uploaded as an
  artifact for BOTH successful and failed gates (never dropped).
- **QC-R003** — Both-SHA provenance. Every evidence document records the
  artifact's `build_source_sha` AND the `qualification.harness_sha` (the commit
  the qualification harness ran at). The two are allowed to differ: the candidate
  is an immutable past build; the harness is the currently-accepted qualification
  code. Each document also records the `gate_contract_version`, the execution
  `run_id`, and the `artifact_inventory_sha256`. The aggregate decision carries
  this provenance forward: its `gates` map records, per gate, the
  `qualification_harness_sha`, `gate_contract_version`, and `run_id` that produced
  that gate's result — so the decision is a self-contained provenance record for
  promotion and audit without needing the individual evidence files.
- **QC-R004** — Fail-closed aggregation. The aggregate decision is `qualified`
  ONLY when valid, matching, successful evidence exists for EVERY mandatory gate
  (default G1–G6). Any missing, failed, skipped, ambiguous (duplicate),
  mismatched-identity, obsolete (wrong `artifact_inventory_sha256`), or
  unsupported-schema evidence yields `rejected`, with explicit reasons. The
  aggregator never infers success from absence.
- **QC-R005** — No rebuild. Qualification operates on the EXACT immutable
  artifacts by digest (image + OCI chart). The workflow never builds the image or
  chart; it pulls the digest-addressed artifacts and validates the digest
  (`validate-digest.sh`) before use.
- **QC-R006** — Stable, versioned evidence/decision schema. Both document kinds
  conform to `evidence-schema.json` (version 1). The schema is the contract #936
  consumes; an incompatible change MUST bump `schema_version`, and the aggregator
  rejects evidence whose `schema_version` it does not support.
- **QC-R007** — No promotion. `qualify-candidate.yml` ends at the
  `qualification-decision` document; it performs no publication or tag. Promotion
  of the original immutable artifacts (consuming this decision, under the
  `production` environment + `authorize-publication.sh` + independent acceptance +
  explicit owner authorization) is specified and wired in #936. The production
  path is never entered automatically.

- **QC-R008** — Each G3 fixture has an isolated workspace and unique Docker
  resources. Failed workspace allocation stops the leg before provisioning.
  Success, failure, shell exit and catchable cancellation (HUP, INT, TERM)
  clean up only that leg. Removal requires a nonempty, validated path.
  Check the leg's resource labels before provisioning and after teardown.
  Never remove a foreign resource by name. Reject collisions, removal failures,
  or unverifiable cleanup. SIGKILL cannot execute cleanup. Preserve external
  evidence and diagnostics.
  The ClickHouse fixture password stays out of client and Docker arguments,
  including log warm-up. The runner must read the original group-readable ZIP
  as a non-root consumer with a UID distinct from the writer, using its
  share group without changing the artifact. G5 enforces exact mode 0640 for
  new builds. G3 may compare historical 0644 artifacts without qualifying
  those permissions for release.
  The engine matrix, required evidence and verifier remain unchanged.

## Invariants

- **INV-QC-01** — No gate script is reimplemented; the parallel jobs invoke the
  same scripts the serial `release-staged.yml` qualify job invokes.
- **INV-QC-02** — A gate's evidence counts toward the decision only if its
  candidate identity AND `artifact_inventory_sha256` match the verified inventory
  — evidence for a different artifact, or bound to a different inventory, is never
  silently reused.
- **INV-QC-03** — The decision is reproducible from the persisted evidence
  documents alone (the aggregator is a pure function of the evidence set + the
  verified candidate + the mandatory-gate list).

## Failure conditions

| Trigger | Response |
|---|---|
| Dispatched identity != build run's recorded inventory | `verify-inventory` fails closed; no gate runs |
| A gate script fails | that gate's evidence records `result: failure`; sibling gates still run; aggregate is `rejected` |
| A mandatory gate produced no evidence | aggregate `rejected` (missing) |
| Two evidence documents for one gate | aggregate `rejected` (ambiguous) |
| Evidence `artifact_inventory_sha256` != verified inventory | aggregate `rejected` (obsolete/unverified) |
| Evidence `schema_version` unsupported | aggregate `rejected` |

## Non-functional requirements

- **Minimal architecture** — reuses the existing gate scripts and the build-stage
  inventory; adds only orchestration + the shared evidence/aggregation scripts.
- **No acceptance weakening** — every gate's own pass/fail contract is unchanged;
  the aggregate is strictly fail-closed.

## Traceability

See `features/signals/traceability.md` (QC-R001..R008).
