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
- **RAG-R007 (spec-anchored canonical inventory — no two-sided deletion):** the
  canonical mandatory sets are declared ONCE, machine-readably, in the
  `gate-inventory` block below. The enforcement audit
  (`tests/release_enforcement_contract_test.go`) derives both sets from that
  block — never from a hardcoded test slice — and fails closed if the block is
  missing, malformed, or empty. Consequence: a gate or merge acceptance can only
  be added or removed by editing this specification — a reviewable, auditable
  change — and any one-sided edit (spec vs `MANDATORY_GATES` /
  `ci-gate.needs`, either direction) reds the test. This closes the
  two-sided-deletion hole where removing a gate from both the workflow and a
  hardcoded slice passed silently (#982).

  ```gate-inventory
  release-gates: G1, G2, G3, G4, G5, G6, G6_PVC, G_HELM_HET, G_CLEANROOM
  merge-acceptances: docker-cleanroom, helm-cleanroom, native-cleanroom, helm-heterogeneous-runtime
  ```

  G6_PVC (#961), G_HELM_HET (#976/#978) and G_CLEANROOM (#947/#980) are the
  recovery additions beyond the base G1-G6. The merge acceptances are the heavy
  behavioural installs/runtime proofs that must block a merge: the three
  standalone clean-room installation methods (#947) and the heterogeneous Helm
  runtime (#976).
- **RAG-R006 (single authoritative publication path — no bypass entry point):**
  customer-facing publication (image retag to a customer tag, Docker Hub mirror,
  moving `latest`, or pushing the chart to the customer repo) MUST be reachable
  through EXACTLY ONE path — `promote-candidate.yml`, gated by
  `consume-decision.py` over the `qualify-candidate.yml` nine-gate decision
  (`qualified` + `all_mandatory_satisfied` + digest match, behind the
  `production` owner approval). No other workflow may publish. `release-staged.yml`
  is BUILD-ONLY (build-once + immutable inventory; its former integrated
  `qualify`(G1-G6)+`promote` jobs were retired in #984 — they could publish after
  only G1-G6). `release.yml` is retired fail-closed (every publish job depends on
  a `retired-path` guard). This realises RSR-R013 ("no entry point bypasses the
  gate"): publication after only G1-G6 is impossible
  (`tests/release_publication_path_test.go`; behavioural refusal of an incomplete
  decision in `promote-authz-negatives.sh`).

## Invariants

- **INV-RAG-01:** no gate script exits 0 without executing its assertions
  against the exact candidate artifact; echo-only / placeholder paths are
  prohibited.
- **INV-RAG-02:** a mandatory acceptance that passes but is wired into no
  authorization gate (merge or release) is a defect, not a pass — "the test is
  green" never substitutes for "its failure blocks the operation" (RAG-R005).
- **INV-RAG-03:** no release workflow may publish a customer-facing artifact
  except through the single nine-gated authorization path; an alternative or
  legacy path that can publish on fewer gates is a release-control defect, not a
  convenience (RAG-R006).

## Failure conditions

- Candidate off the baseline lineage → RAG-R001 rejection.
- Empty/tag/malformed digest → RAG-R002 rejection.
- Reviewer runner or candidate digest absent → RAG-R003 fail-closed.

### Independent source authorization (#987)

RAG-R008. Before building any release artifacts, require a successful main
push CI run and ci-gate for the actual checkout and main tip, in addition to
lineage. The owner independently signs the exact repository, branch, SHA,
version, workflow, run, attempt, operation, original build ID and expiry
using an out-of-band trusted SSH signing key. Verify the detached signature
in the existing protected environment approval. No workflow input, agent
assertion or environment approval alone authorizes a source. Require distinct
authorization for qualification and publication, and independently verify
the original staging authorization at both subsequent entry points. For this
contract keep the approved harness and product on the same main revision.
Retain previous evidence from split-harness runs unchanged. Never reinterpret
a private stage or qualify signature as production authorization.

RAG-R009. For full candidate qualification exercise the signed distribution's
actual Compose kit and candidate image through the customer guide on Linux.
Require the effective running image to match the approved digest. No local
rebuild, repair, credential or permissions shortcut may satisfy this gate.
Run historical regression under the existing qualified reader scope. A
historical invocation failure alone is insufficient. Verify the specific
defect signature and the positive result against the candidate.

RAG-R010. Distribution receipts bind the canonical kit, license, complete
notices, release checksums and original build inventory. Cover all shipped
Go targets, reproduce upstream attribution files and verify the linked
module versions against the generated image SBOM. Block incomplete coverage.
