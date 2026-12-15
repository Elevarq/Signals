# Requalification + Promotion Consumption — Acceptance Cases

Derived from `specifications/requalify-and-promote.md` (#936). Exercised by
`scripts/release-gates/qualification/orchestration-selftest.sh` (CI job
`qualification-orchestration-selftest`), which drives the REAL
`aggregate-decision.py` / `consume-decision.py` — the same code the live
workflow invokes.

---

### TC-RQ-01: per-gate requalification without rebuild (normal + failure)

**Rule:** RQ-R001

**Given:** an original evidence set where G4 failed (G1/G2/G3/G5/G6 success), all
bound to one immutable candidate.

**When:** only G4 is requalified — a new G4 success evidence at a
subsequently-accepted `harness_sha`, same candidate + `artifact_inventory_sha256`
— and the merged set is re-aggregated.

**Then:** the original set is `rejected` (G4 failure); after requalifying only
G4 the merged set is `qualified`, with the other gates' prior evidence retained
and the candidate identity unchanged (no rebuild).

**Verified by:** `orchestration-selftest.sh`.

**Expected Result:** Pass.

---

### TC-RQ-02: no silent reuse of obsolete evidence (failure + normal)

**Rule:** RQ-R002

**Given:** an all-success set recorded at `gate_contract_version` 1, and a
requirement that G3 be at contract version 2.

**When:** aggregation runs with `--require-contract G3=2`, then G3 is requalified
at contract version 2.

**Then:** the v1 G3 evidence is rejected as obsolete (forcing requalification);
after requalifying G3 at v2 the set is `qualified`.

**Verified by:** `orchestration-selftest.sh`.

**Expected Result:** Pass — obsolete evidence is never silently reused.

---

### TC-RQ-03a — Mandatory evidence at promotion (#931)

**Rule** RQ-R003 and RQ-R006

Run the production consumer on a complete nine-gate decision. Verify it
accepts the decision and allows a separately requalified gate. Keep the
positive summary unchanged and independently drop each gate, change a
result to skipped, neutral or failure, drop a declaration or duplicate one.
Remove the evidence reference, provenance or inventory proof. Reject
conflicting inventory hashes, missing build runs, wrong JSON types,
malformed and duplicate contract overrides. Allow a matching nested hash. Attempt
to replace the current contract version with an older one. Each invalid
case must exit 2 with a reason specific to that check, including with no
optional contract supplied. The trusted minimum must match the live
qualification workflow. Exercise these cases in `promote-authz-negatives.sh`.

### TC-RQ-03: promotion consumes a qualified decision (normal)

**Rule:** RQ-R003, RQ-R004, RQ-R005

**Given:** a `qualified` decision whose candidate digests match the digests to
promote, and an explicit owner-authorization assertion.

**When:** `consume-decision.py` runs.

**Then:** promotion is AUTHORIZED (exit 0) — it binds the exact qualified
digests, no rebuild.

**Verified by:** `orchestration-selftest.sh`.

**Expected Result:** Pass.

---

### TC-RQ-04: promotion refuses rejected / mismatched / unauthorized (failure)

**Rule:** RQ-R003, RQ-R004, RQ-R005

**Given:** (a) a `rejected` decision; (b) a `qualified` decision but a DIFFERENT
image digest to promote; (c) a `qualified` decision with matching digests but NO
owner authorization.

**When:** `consume-decision.py` runs for each.

**Then:** each is REFUSED (exit 2) — fail closed on a non-qualified decision, on
an artifact-identity mismatch (never promote a different artifact; no rebuild),
and when explicit owner authorization is absent (promotion is never automatic).

**Verified by:** `orchestration-selftest.sh`.

**Expected Result:** Pass — each refusal is an actual non-zero exit.

---

### TC-RQ-05: promotion-side contract verification (normal + failure)

**Rule:** RQ-R006

**Given:** a `qualified` decision whose per-gate provenance records
`gate_contract_version` (e.g. G3=2).

**When:** `consume-decision.py --require-contract` runs.

**Then:** promotion is authorized when the required contract versions match
(G3=2) and REFUSED when a required version is not met (G3=3) — promotion is
bound to evidence produced under the current gate contracts, not merely to a
`qualified` verdict.

**Verified by:** `orchestration-selftest.sh` (R4).

**Expected Result:** Pass.

---

### TC-RQ-06: the actual promotion workflow enforces the single decision contract (structure)

**Rule:** RQ-R007 (+ findings 1, 2, 5)

**Given:** `.github/workflows/promote-candidate.yml`.

**When:** its wiring is inspected.

**Then:** it downloads the `qualification-decision` artifact; runs
`consume-decision.py` as a step ordered BEFORE any `imagetools` retag/publish;
runs under `environment: production`; carries NO legacy `OWNER_APPROVED` /
evidence-only authorization; and performs no rebuild (retag/push only).

**Verified by:** `orchestration-selftest.sh` (R5).

**Expected Result:** Pass.

---

### TC-RQ-07: promotion distributes the COMPLETE inventory, no rebuild (structure)

**Rule:** RQ-R008

**Given:** `promote-candidate.yml`.

**When:** its steps are inspected.

**Then:** it promotes the container image (retag), the Helm chart (`.tgz`, no
repackage, digest-verified), the binaries + SBOM + checksums (GitHub release
assets from the built-once artifacts), and the image signature (cosign); it
reuses the original build run's `release-artifacts` and performs no rebuild.

**Verified by:** `orchestration-selftest.sh` (R5 inventory assertions).

**Expected Result:** Pass.

---

### TC-RQ-08: no alternative production publication path (structure)

**Rule:** RQ-R009

**Given:** all repository workflows.

**When:** their production-publish capability is inspected.

**Then:** `release.yml` production publish is retired (fail-closed), the
`release-staged.yml` `promote` job is retired (fail-closed), and no other
workflow publishes production artifacts outside the decision contract — only
`promote-candidate.yml` publishes, decision-gated.

**Operator verification (#1046).** Run the documented GHCR image and chart
checks with distinct fixture digests and an offline Cosign stand-in. Require
the exact GitHub issuer, staging identity for image and SPDX, and promotion
identity for the public chart. Reject missing or malformed digests and
propagate each verification failure. No operator entry point should suggest
the retired workflow for staged releases.

**Verified by:** `orchestration-selftest.sh` (R6), `TestOperatorReleaseVerification`.

**Expected Result:** Pass.

---

### TC-RQ-09 — Render release notes from completed channel verification

**Rule** RQ-R008 (#1046, #1032).

Run the actual notes step with isolated registry metadata. With the mirror
disabled, verify GHCR and the mandatory direct-download channel are queried
and listed. With it enabled, verify all three tags independently and list
each exact tag and digest. Reject an unknown mode,
unexpected skips, failed steps, unreadable manifests and an index with a wrong
digest even if it contains a matching child. In these cases no successful notes
may be produced. Check that qualification asks for the build artifact version
without the leading v.

test: TestPromoteReleaseNotes, TestQualifyVersionDescription

### TC-RQ-10 — Verify each destination signature

Use a local fake signer and verifier with the real signing wrapper. Fresh
signing and a confirmed duplicate both require a valid signature at the exact
destination digest. Reject a denied registry operation with 409 inside a
digest, an unrelated HTTP conflict, a bare duplicate code and a missing or
untrusted signature. No live signing or registry operations are involved.

test: TestCosignIdempotent_DestinationVerification

### TC-RQ-11 — Bind release tag and notes to the qualified build

Exercise the promotion source check with synthetic decision, inventory and
Git responses. A newer workflow checkout cannot replace the candidate notes.
Allow absent or matching tags. Reject a conflicting plain or annotated tag,
lookup failure, unreadable candidate changelog, a changed inventory, wrong
source or mismatched version before publication. The GitHub release uses
the qualified build SHA even if the default branch has advanced.

test: TestPromoteReleaseSource

### TC-RQ-12 — Verify downloaded bytes and approved notes before publication

Run the staging inventory generator on small local binary and chart fixtures.
Apply the promotion check to that inventory and the matching SBOM. Reject
altered binaries, chart, SBOM or SHA256SUMS, missing or additional files and
an incomplete build even when its inventory hash matches. Reject an absent,
empty or duplicate release heading in the candidate changelog. Verify that
ORAS receives its token through standard input and never in its arguments.

test: TestPromoteReleaseSource, TestPromoteRegistryLogin


### TC-RQ-13 — Verify the direct-download mirror (#1004)

Exercise the actual promotion steps with isolated registry and CodeBuild
fixtures. Seed a publisher profile and require anonymous access in an
isolated empty profile for the direct tag, complete download, signature
and final release-notes lookup. Reject a registry login or a dependency
on a customer secret. Reject a wrong decision digest, unsafe version, failed build,
missing platform, failed customer download or invalid destination signature.
Verify the exact main-branch staging workflow identity. Missing or malformed
protected project and storage settings must stop before any copy.
Check the copy uses the entire index and both OCI referrers and legacy
Cosign signature tags when present. An occupied tag cannot be replaced.
Skip the direct channel, change its digest or fail its verification and
confirm the workflow refuses to produce release notes.

test: TestPromoteDirectRegistry, TestPromoteReleaseNotes
