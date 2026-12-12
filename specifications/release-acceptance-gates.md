# Release Acceptance Gates

## Status

ACTIVE

## Purpose

STDD applied to the release infrastructure itself (#899). The mandatory release
gates (`scripts/release-gates/**`, `.github/workflows/beta4-acceptance.yml`,
`release.yml`) are governed by this specification so the gates are themselves
tested — positively and negatively — and cannot silently become hollow. The
authoritative gate catalogue and rejection conditions live in
`docs/release/acceptance-contract.md` (G1–G6); this spec covers the invariants
every gate implementation must satisfy.

## Rules

- **RAG-R001 (lineage):** a release candidate MUST descend from the recovery
  baseline `db45491`. `check-lineage.sh` rejects any candidate that does not.
- **RAG-R002 (digest binding):** qualification evidence MUST bind to a pinned,
  well-formed `<ref>@sha256:<64-hex>` artifact digest. An empty, tag-only, or
  malformed digest is rejected immediately (`validate-digest.sh`).
- **RAG-R003 (fail closed):** every mandatory gate fails closed independently —
  a missing runner, absent/empty required env var, skipped step, or unexecuted
  assertion yields a non-zero exit, never a pass (#898).
- **RAG-R004 (no hollow acceptance):** the acceptance summary MUST NOT report
  success merely because job conclusions are green; it independently re-checks
  digest binding (RAG-R002) before accepting.
- **RAG-R005 (bidirectional enforcement — no hollow gate):** every mandatory
  acceptance MUST be enforced at BOTH authorization points, and this MUST be
  verified in BOTH directions. The canonical mandatory **release** gate set is
  `{G1, G2, G3, G4, G5, G6, G6_PVC, G_HELM_HET, G_CLEANROOM}`; it MUST equal
  `qualify-candidate.yml` `MANDATORY_GATES` exactly (no missing, no extra), each
  gate MUST be emitted by a job and fanned into the fail-closed aggregator, and
  each heavy pre-merge acceptance (`docker-cleanroom`, `helm-cleanroom`,
  `native-cleanroom`, `helm-heterogeneous-runtime`) MUST be a `ci-gate`
  dependency. Verifying only that existing dependencies are aggregated (the
  forward direction) is INSUFFICIENT — it cannot detect a required acceptance
  that is absent as a dependency entirely (the #978/#980 hollow-gate class). The
  audit MUST therefore start from the required set and prove enforcement exists
  (`tests/release_enforcement_contract_test.go`,
  `tests/ci_postgresql_gate_test.go` `TestCIGateHasNoHollowDependencies`,
  `qualification-selftest.sh`).

## Invariants

- **INV-RAG-01:** no gate script exits 0 without executing its assertions
  against the exact candidate artifact; echo-only / placeholder paths are
  prohibited.
- **INV-RAG-02:** a mandatory acceptance that passes but is wired into no
  authorization gate (merge or release) is a defect, not a pass — "the test is
  green" never substitutes for "its failure blocks the operation" (RAG-R005).

## Failure conditions

- Candidate off the baseline lineage → RAG-R001 rejection.
- Empty/tag/malformed digest → RAG-R002 rejection.
- Reviewer runner or candidate digest absent → RAG-R003 fail-closed.
