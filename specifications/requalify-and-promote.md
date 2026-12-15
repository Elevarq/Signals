# Requalification + Promotion Consumption — Behavioral Specification

## Status

ACTIVE

Spec version: 1.0
Issue: [Elevarq/Signals#936](https://github.com/Elevarq/Signals/issues/936)
Umbrella: [Elevarq/Signals#931](https://github.com/Elevarq/Signals/issues/931)

## Purpose

Builds on the #935 evidence/decision schema (`qualify-candidate.yml`,
`evidence-schema.json`) to add #931 requirements 3 and 4-promotion: an
individual failed gate may be REQUALIFIED against the SAME immutable candidate
with a subsequently-accepted harness WITHOUT rebuilding; obsolete evidence is
never silently reused; and promotion of the original immutable artifacts
CONSUMES the fail-closed decision rather than re-deciding, under explicit owner
authorization. It reuses the #935 shared scripts and schema; it never relaxes a
gate's own contract or the aggregate.

## Interfaces

- `scripts/release-gates/qualification/aggregate-decision.py` — extended with
  `--require-contract GATE=version,...`: evidence whose `gate_contract_version`
  differs from the required version is rejected as obsolete.
- `scripts/release-gates/qualification/consume-decision.py` — the promotion-side
  fail-closed consumer: `evaluate(decision, promote_image, promote_chart,
  authorization)` authorizes promotion only when the decision is `qualified`,
  all mandatory gates were satisfied, the decision's candidate identity equals
  the digests being promoted, and explicit owner authorization is present.
- `scripts/release-gates/qualification/orchestration-selftest.sh` — the
  behavioural regression for requalification + promotion consumption.

## Rules

- **RQ-R001** — Per-gate requalification without rebuild. A failed gate may be
  rerun against the SAME immutable candidate (unchanged image/chart digest,
  build source SHA, and `artifact_inventory_sha256`) with a subsequently-accepted
  harness. The new evidence records the new `qualification.harness_sha`, the
  `gate_contract_version`, the execution `run_id`, and the same
  `artifact_inventory_sha256`; re-aggregation over the merged evidence set
  (retained prior-gate evidence + the requalified gate) yields `qualified`
  without rebuilding. The candidate's identity is never changed by
  requalification.
- **RQ-R002** — No silent reuse of obsolete evidence. Prior successful evidence
  is retained only while the artifact identity, the applicable acceptance
  requirements, and the harness implementation remain valid. A gate whose
  acceptance contract changed (a bumped `gate_contract_version`) has its old
  evidence rejected by `--require-contract`, forcing that gate to be requalified
  rather than silently trusting an older run. Inventory-sha mismatch (obsolete
  binding) is likewise rejected (#935 QC-R004).
- **RQ-R003** — Promotion consumes the decision; it does not re-decide.
  `consume-decision.py` refuses promotion unless the `qualification-decision` is
  `qualified` with `all_mandatory_satisfied` true. A missing, rejected, or
  schema-unsupported decision fails closed. Under #931, the decision must
  declare every mandatory gate exactly once and supply a matching record
  for each gate. Promotion requires success, the evidence filename, harness
  commit, run ID and current contract version for each record. It also
  requires verified inventory, its SHA-256 and an empty rejection list.
  The build run and source commit identify the original build. Any nested
  candidate inventory hash must match the hash of the verified inventory.
  Neither the summary nor an optional contract input can lower the current
  gate requirements. A requalified gate can have its own harness and run.
- **RQ-R004** — Promotion binds to the SAME immutable artifacts. The image and
  chart digests being promoted MUST equal the decision's candidate digests; a
  mismatch is refused. Promotion distributes the exact qualified digests and
  never rebuilds.
- **RQ-R005** — Promotion is never automatic. `consume-decision.py` refuses
  unless explicit owner authorization is present. This is the decision-binding
  assertion INSIDE the promotion job, which additionally runs under the
  `production` protected environment and `authorize-publication.sh`; together
  they require independent artifact acceptance plus an explicit owner go before
  any publish step. No path promotes automatically.
- **RQ-R006** — Promotion-side contract verification. The consumer additionally
  verifies, via `--require-contract GATE=version`, that each required gate's
  `gate_contract_version` recorded in the decision's per-gate provenance matches
  the currently-required contract; a mismatch refuses promotion. Promotion is thus
  bound to evidence produced under the current gate contracts, not merely to a
  `qualified` verdict.
- **RQ-R007** — Single mandatory authorization path; no legacy bypass. Promotion
  of the parallel-architecture candidate goes through exactly one authorization
  encoding: `consume-decision.py` over the `qualification-decision` (RQ-R003..R006)
  as a fail-closed prerequisite, under the `production` environment. The legacy
  evidence-only / `OWNER_APPROVED=true`-literal path MUST NOT be an independent
  route to publication — it is subordinated to (or replaced by) the decision
  consumer so no path can publish without the mandatory evidence contract.
- **RQ-R008** — Complete immutable inventory promoted, no rebuild. Promotion
  distributes the COMPLETE original inventory from the already-built artifacts:
  the container image (GHCR, the mandatory registry.elevarq.com mirror
  and Docker Hub under #499, all at the exact digest), the OCI Helm chart (the identical packaged `.tgz`, same bytes → same
  digest, verified == the qualified chart digest), the binary distributions, the
  SBOM and SHA-256 checksums (published as GitHub release assets), and the image
  signature (cosign). It never rebuilds, recompiles, regenerates the SBOM, or
  repackages the chart; every published artifact is verified to resolve to the
  exact qualified digest, and the build run distributed is bound to the decision's
  candidate (`build_run_id`). Qualification dispatch describes the exact
  unprefixed version used by the build artifact. Generate release notes only
  after the chart and GHCR verification steps succeed. Docker Hub is required
  unless explicitly disabled (#499). Advertise its release tag only after a
  successful mirror, signing and verification. Before rendering, independently
  resolve each advertised container tag to its top-level registry digest and
  compare with the qualified digest. A child digest match cannot satisfy this
  check. Missing evidence, mismatches and registry errors stop publication of
  the release notes. Signing success or an explicit Rekor duplicate must
  also pass signature verification at the exact destination digest, with the
  GitHub Actions issuer and an approved Signals release workflow identity.
  An unrelated 409, including digits inside a digest, is never evidence of
  a duplicate. Any other signing failure stops the workflow.
  Before any customer publication, verify the downloaded inventory hash,
  source SHA and release version against the decision and baked image.
  Compare the full downloaded file set and hashes with the staged inventory,
  including the chart package, both binaries for each OS and architecture,
  the SBOM and the matching checksum list. Reject missing or unexpected files.
  Pass the registry token to ORAS on standard input only.
  Use the qualified build SHA for the changelog and GitHub release tag.
  Require exactly one nonempty changelog section for the approved version
  before any publication. Use its contents for the final notes.
  An existing tag must resolve to that commit, including annotated tags.
  The promotion workflow may run from a newer approved harness.
  For #1004, the authorized workflow alone invokes the existing copy
  project selected by the protected production environment. Copy the full GHCR index
  by qualified digest with its Cosign signatures. Do not replace a different
  published version. Verify registry.elevarq.com/elevarq/signals as a
  customer using anonymous read-only access (REG-AUTH-R02b). Use a fresh
  empty credential profile for the full download, signature verification
  and final direct tag lookup. Fail if anonymous access fails. Require the same index,
  Linux amd64 and arm64, a complete download and a valid destination
  signature issued by GitHub Actions to this repository's
  release-staged.yml on refs/heads/main. Missing or failed verification stops promotion and release
  notes, including when Docker Hub is explicitly disabled. Registries do
  not share a transaction. A partially completed copy is a failed release.
  Operations must confirm the protected production secrets
  ELEVARQ_REGISTRY_COPY_ROLE_ARN, ELEVARQ_REGISTRY_COPY_PROJECT and
  ELEVARQ_REGISTRY_COPY_REGION. Never use a portal account for these reads.
  The project supplies its existing storage role, REGISTRY_BUCKET,
  REGISTRY_PREFIX and secret-backed GHCR_PULL_USER and GHCR_PULL_TOKEN.
  Keep standalone downloads independent of these credentials.
- **RQ-R009** — No alternative production publication path. Across ALL workflows,
  the qualification decision is the single authoritative release-acceptance
  contract: `release.yml` production publish is retired (fail-closed
  `retired-path`), `release-staged.yml`'s `promote` job is retired (fail-closed
  guard), and no other workflow carries an independent production publish. Only
  `promote-candidate.yml` (decision-gated) publishes customer artifacts;
  `release-staged.yml`'s `build-stage` (the candidate builder) and `qualify`
  remain. Operator instructions must verify the approved digest of each
  artifact against its actual signing workflow and approved ref. The image
  signature and SPDX attestation come from staging. The public chart
  signature comes from promotion. Historical tag builds must never serve
  as a fallback for a failed current verification.

## Promotion workflow wiring (findings 1, 2, 5 — IMPLEMENTED)

Implemented in `.github/workflows/promote-candidate.yml` — the authoritative
production promotion path for a candidate qualified by `qualify-candidate.yml`:

- It downloads the `qualification-decision-<version>` artifact from the
  qualify-candidate run (`qualify_run_id`) and runs `consume-decision.py
  --decision … --promote-image <digest> --promote-chart <digest> --authorization
  <production-env approval> --require-contract <current>` as the SINGLE fail-closed
  authorization gate, ordered BEFORE any retag/publish step, under the `production`
  protected environment (finding 1 + the single authoritative decision contract).
- There is NO legacy/parallel authorization encoding in this workflow — no
  `OWNER_APPROVED` literal shortcut and no evidence-only path; the decision
  consumer is the one gate (finding 2 / RQ-R007).
- It promotes the EXACT qualified image digest by `imagetools` retag (prereleases
  never move latest/stable) and verifies the destination resolves to that digest
  — it never rebuilds.
- Static acceptance assertions over this workflow's wiring (decision download, the
  mandatory consumer step ordered before publish, production environment, absence
  of a legacy bypass, no rebuild) are in `orchestration-selftest.sh` (R5), so the
  actual workflow wiring — not only the helper libraries — is covered (finding 5).

## Invariants

- **INV-RQ-01** — Requalification changes only which harness produced a gate's
  evidence; it never changes the candidate's artifact identity.
- **INV-RQ-02** — The promotion consumer is a pure function of the decision + the
  digests to promote + the authorization; it authorizes, it does not publish.
- **INV-RQ-03** — No rule here weakens a gate's own pass/fail contract or the
  #935 fail-closed aggregate.

## Failure conditions

| Trigger | Response |
|---|---|
| Re-aggregate after requalifying a gate, others still valid | `qualified` (no rebuild) |
| A gate's acceptance contract was bumped; old evidence present | rejected (obsolete; requalify that gate) |
| Decision is not `qualified` | promotion refused |
| Digests to promote != decision candidate | promotion refused (identity) |
| No explicit owner authorization | promotion refused (never automatic) |

## Non-functional requirements

- **Minimal** — reuses the #935 schema + scripts; adds the obsolete-evidence
  enforcement and the promotion consumer, plus the live workflow wiring (requalify
  dispatch + promotion job) that consumes them.
- **No acceptance weakening** — strictly additive fail-closed controls.

## Traceability

See `features/signals/traceability.md` (RQ-R001..R005).
