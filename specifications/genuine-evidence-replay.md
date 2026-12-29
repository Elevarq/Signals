# Genuine-evidence replay — evidence-era pinning

## Status

ACTIVE

## Purpose

The genuine-evidence replay regression (#996/#912,
`scripts/release-gates/reviewer/g3-replay-regression-test.sh`) replays
preserved candidate #9 evidence VERBATIM through the real verifier and
asserts exact verdicts, so qualification infrastructure can never land
green without proving behaviour against real evidence.

Replaying preserved evidence against the LIVE `g3-expected.json` made the
two grow apart structurally (#1165): evidence frozen in the past can never
contain a collector registered afterwards, so ANY addition to a replayed
leg's `mandatory_collectors` flipped the preserved PASS verdicts to
REJECT and blocked unrelated work (first hit by #825, which had to exempt
`postgresql:16`). Signals adds engines/versions/collectors first — ahead
of any consumer — so the expectation set is versioned WITH the evidence it
qualified, never absolute.

## Interfaces

- Pinned snapshot:
  `scripts/release-gates/reviewer/testdata/g3-replay/g3-expected.pinned.json`
  — the expectations contemporaneous with the preserved evidence, vendored
  next to it, covered by a digest line in `VENDORED.md`.
- Live contract: `scripts/release-gates/reviewer/g3-expected.json` —
  governs FRESH qualification only (`g3-matrix.sh`, `g3-verify.py` callers
  in qualify-candidate.yml, the negative suite's synthetic bundles).

## Behaviors

- **Given** the preserved candidate #9 evidence and the pinned snapshot,
  **when** the replay regression runs, **then** it verifies the evidence
  against the PINNED snapshot and the exact historical verdicts hold
  (postgresql:16 PASS, mysql:8.0 PASS, clickhouse:24.8 REJECT on
  fixture_id) — regardless of how the live contract has grown since.
- **Given** a new collector added to any leg of the live contract,
  **when** the replay regression runs, **then** its verdicts are
  unchanged — registering collectors never requires touching the replay
  fixture or exempting legs in the live contract.

## Rules

- **GER-R001 (evidence-era pinning):** the replay regression verifies
  preserved evidence ONLY against the pinned contemporaneous snapshot —
  never against the live `g3-expected.json`. The pinned snapshot is
  immutable vendored fixture material: byte-covered by a `VENDORED.md`
  digest, changed only when the preserved evidence itself is re-preserved
  from a newer qualified candidate (then both move together, as one
  documented correction).
- **GER-R002 (live contract fully enforced):** because the replay no
  longer reads the live contract, the live contract carries NO
  replay-driven exemptions: every registered collector for an engine is
  mandatory on every applicable leg, including the legs that also exist
  in the pinned snapshot. (Reverts the #825 `postgresql:16` exemption.)

## Invariants

- **INV-GER-01:** the preserved evidence and its pinned snapshot verify
  as a pair; neither is ever modified in place (no re-signing, no
  expectation edits) — only replaced together.
- **INV-GER-02:** fresh-qualification paths never read the pinned
  snapshot.

## Failure conditions

- Pinned snapshot missing, unparseable, or digest-drifted from
  `VENDORED.md` → the guard test fails; the replay must not silently fall
  back to the live contract.
- Replay script referencing the live `g3-expected.json` → guard test
  failure (the #1165 defect class).

## Constraints

- The pinned snapshot's content is the last expectations state under
  which the preserved evidence verifiably passed (origin/main
  `g3-expected.json` prior to #825, sha256
  `cb00eee244f2e5861307dc6921566ef8f9baa08a63f86b42580ab151b9fe500d`).
- Structural guards run in the unit `test` job (no cryptography
  dependency); the behavioural verdicts run in CI as the existing
  `g3-replay-regression-selftest` ci-gate dependency.

## Acceptance

- Normal: replay script reads the pinned snapshot; preserved verdicts
  hold with a live contract that has grown (io_timing_flags_v1 mandatory
  on postgresql:16 live, absent from the pinned snapshot).
- Boundary: pinned snapshot differs from live exactly by
  post-preservation growth; both parse; digests recorded.
- Failure: replay script referencing the live contract, pinned snapshot
  missing/undigested, or a live-contract leg exempting a registered
  collector → guard test red.

test: tests/release_replay_era_pinning_test.go (structural, unit job);
scripts/release-gates/reviewer/g3-replay-regression-test.sh (behavioural
verdicts, CI).

## Traceability

GER-R001..R002, INV-GER-01..02 → tests above; matrix:
`features/signals/traceability.md`.
