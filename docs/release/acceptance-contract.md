# Elevarq Signals — Release Acceptance Contract (G1–G6)

Status: ACTIVE for v2.0.0-beta.4 and all subsequent releases.

This contract is the authoritative, mandatory set of release gates for Elevarq
Signals. A release candidate is **rejected** unless every gate below passes
against the **exact immutable candidate artifacts** (image digest + chart
digest), not source alone.

## Independent protection (anti-self-weakening)

This contract and the gate scripts it names MUST be protected independently of
the candidate codebase so a candidate cannot weaken its own gate. `CODEOWNERS`
assigns `docs/release/acceptance-contract.md`, `scripts/release-gates/**`, and
`.github/workflows/beta4-acceptance.yml` to the release-engineering owner — but
**CODEOWNERS alone is NOT enforcement**.

**APPLIED (#900).** `main` branch protection on `Elevarq/Signals` now enforces
`require_code_owner_reviews: true`, `required_approving_review_count: 1`,
`dismiss_stale_reviews: true`, and `require_last_push_approval: true`. The
last-push-approval requirement is load-bearing for the shared-identity caveat:
both Claude sessions commit/push as `frank@scantr.com` (the owner), so neither
can be the approver — the approval MUST come from the independent reviewer's
distinct GitHub identity. Two Claude sessions can NEVER constitute two
independent approvals. `enforce_admins` remains `true` (the owner is bound in
normal operation).

- **Owner access + emergency recovery (break-glass):** the owner retains admin
  (repository settings). Emergency recovery is an *explicit, auditable* admin
  action — temporarily relax `enforce_admins`/the review requirement, make the
  fix, restore protection — never a silent standing bypass. This is the only
  sanctioned bypass; Claude must not disable protection to complete recovery.
- **Still pending (tied to advancing `main`):** the required status-check
  contexts list only `integration-pg (14..18)` + `test`/`security-scan`/
  `built-image-smoke`/`CodeQL`. Once `main` carries the multi-engine line, its
  `ci.yml` must run the multi-engine integration legs (PG+MySQL+MariaDB+
  ClickHouse+SingleStore+TimescaleDB+upgrade) and those contexts must be added
  to `required_status_checks` so a source-level regression cannot merge. This is
  applied together with the main-advance (the checks must exist on `main`
  before they can be required).

The acceptance workflow also checks out the contract + gate scripts from the
repository ref, not a candidate fork's working tree, so a PR cannot both change
behaviour and relax the catching gate in one change — but that too only binds
once code-owner review is enforced.

## Mandatory rejection conditions (any ⇒ STOP)

A release is rejected — no publication — when any of these hold:

1. The candidate commit is not on the authoritative `main` lineage (G1).
2. The release loses previously required functionality (G2 functionality
   inventory diff).
3. A required database engine is missing from the compatibility matrix (G3).
4. A required database version qualification is missing (G3).
5. A mandatory integration test is skipped or fails (G3/G4/G5/G6 — a skipped
   mandatory test is a failure, never a pass).
6. Specifications, acceptance criteria, or tests are missing (G2 STDD gates).
7. Installation instructions reference incorrect artifacts (G4 artifact-pin
   check).
8. Artifact provenance cannot be established (G1 SBOM/digest/signature).
9. The release-acceptance contract itself is not satisfied.

No permanent bypass exists. Because beta.2 and beta.3 were published from an
incorrect (PostgreSQL-only) development line, the **recovery baseline** is
commit `db45491` (v2.0.0-beta.1, multi-engine) and the exceptional release
ancestry is: beta.2/beta.3 are defective and withdrawn; beta.4 consolidates the
baseline with the main-line hardening (merge `69514e8` + corrections). The
permanent ancestry rule (G1) applies from beta.4 onward.

## Requirement reconciliation (single authoritative contract)

This is the recovery-authored contract. There MUST be exactly one authoritative
G1–G6 contract: before release acceptance it is reconciled with the
independently-approved G1–G6 so **no requirement is missing or silently
reclassified**. Every requirement enumerated in the recovery assignment maps to
a gate below — nothing is dropped:

| Requirement | Gate |
|---|---|
| Full database engine/version matrix | G3 |
| TimescaleDB qualification | G3 (PG-compatible leg + extension gate) |
| Immutable candidate-artifact testing | G1 (digest/SBOM/sig) + G3/G4/G5/G6 run against that digest |
| External Signals connectivity | G4 |
| Clean Docker and Docker Compose installation | G4 |
| JKL-representative installation (2×PG + 1×MySQL + shared storage) | G4 |
| Shared-storage backend & permission matrix | G5 |
| Actual Helm installation | G4 |
| Populated container-volume upgrade tests | G6 |
| Release lineage & artifact provenance | G1 |
| Mandatory release gates | Mandatory rejection conditions + `gate-summary` |
| GPG-dependent release-tag rejection test | G1 |

If the independently-approved contract numbers or groups these differently, this
document is updated to match it (not the reverse) and any divergence is raised
with the reviewer before acceptance. Gate IDs here are provisional until that
reconciliation is recorded.

## Evidence classification (#5)

Capability/claim maturity is reported on SIX distinct levels — do not collapse
them. **Beta4 has not yet been built, so NO capability is at level 6 (nor truly
level 5-against-the-digest) yet.**

1. **Specified** — a governing requirement exists.
2. **Implemented** — code exists.
3. **Documented** — customer-facing docs describe it.
4. **Source-tested** — unit/integration tests pass on a source build (ci.yml).
5. **Artifact acceptance test implemented** — a gate exists that would run it
   against the immutable candidate digest (authored, not yet executed).
6. **Artifact acceptance test executed and passed against the exact candidate
   digest** — achieved only after the Beta4 staged build + G1–G6 run on that
   digest. **Currently NONE.**

The G1–G6 gates below define levels 5→6; they transition to level 6 only when
`release-staged.yml` has built the candidate and the gates have passed against
its exact `@sha256:` digest.

## The gates

### G1 — Source lineage & artifact provenance

- **Lineage:** the candidate commit descends from the authoritative `main`
  lineage and from the recovery baseline `db45491`. Enforced by
  `scripts/release-gates/check-lineage.sh`.
- **Provenance:** the candidate image and chart are built in CI from the clean,
  committed candidate; their immutable digests are recorded; an SBOM
  (`syft`) and signature (`cosign`) are produced and verified.
- **Release-tag hygiene:** `signals_cut_release_test.go`
  (`TestCutRelease_RejectsExistingTag`) MUST execute with GPG installed and
  pass — an environmental GPG absence is a gate failure, never a skip.

### G2 — Correctness (STDD + offline suite)

- `scripts/check-traceability.sh`, `scripts/check-spec-status.sh`, and
  `scripts/fingerprint.sh --check` pass (every acceptance criterion maps to an
  executable test; all shipped specs ACTIVE; knowledge-layer fingerprint
  matches).
- The full offline `go test ./...` passes with `-race`.
- **Functionality inventory diff:** the candidate retains every approved
  capability from both development lines (the 5 engines + the main-line
  hardening). A missing capability is a rejection (condition 2).

### G3 — Database compatibility matrix (live, against the candidate image)

Every intended engine/version runs live in CI and records: exact server
version, image digest, Signals source SHA, auth method, permissions, TLS,
expected/successful/failed/skipped collectors, snapshot validation, logs, exit
codes. Connection success or ZIP creation alone is NOT sufficient evidence.

| Engine | Versions (qualified) | Notes |
|---|---|---|
| PostgreSQL | 14, 15, 16, 17, 18, 19 | baseline catalog 18; real PG19 via capability override |
| TimescaleDB | 2.x on PG 15/16/17/18 | PostgreSQL-compatible; PG collectors + the TimescaleDB extension gate. PG14 upstream-dropped at TimescaleDB 2.20.0; PG19 does not exist upstream — see docs/compatibility/timescaledb-postgresql-support.md |
| MySQL | 8.0, 8.4, 9.7 (LTS) + 26.10 (Innovation, explicitly) | per VSP-R002 |
| MariaDB | 10.6, 10.11, 11.x, 13.x | 13.0 community-EOL marked best-effort |
| ClickHouse | live-qualified matrix | native protocol |
| SingleStore | workspace-qualified | MySQL-wire + @@memsql_version identity |

Each engine/version is classified: **Implemented / Live-tested / Artifact-verified
/ Experimental / Unsupported / Not-verified**. A required engine or version
absent from the live matrix is a rejection (conditions 3/4).

### G4 — Installation acceptance (clean-room, against the candidate artifacts)

An independent tester, in a fresh environment with Docker but **no Signals
source or dev tooling**, follows only the customer-facing docs:

- Clean **Docker** run and **Docker Compose** install (`examples/docker-compose.prod.yml`,
  pinned digest).
- **JKL-representative** deployment: two PostgreSQL databases + one MySQL
  database + shared snapshot storage.
- **Actual Helm** install (`deploy/helm/signals`, pinned image).
- **External connectivity:** Signals reachable and `signalsctl` connects from
  **outside** the container, and from another authorized machine.
- **Artifact-pin check:** every image/chart reference in docs, compose, and the
  chart points at the candidate digest — never `:latest` or a stale version
  (condition 7).
- Record elapsed times against the install performance targets.

### G5 — Shared-storage & permission matrix (against the candidate image)

Actual snapshot export verified across: Docker named volume, local bind mount,
an existing customer-managed directory, **NFS**, and **SMB/CIFS**; across
different host/container **UID/GID** combinations, **shared groups**, **ACLs**,
and restrictive umasks. For each: traverse, create, write, rename, remove under
the Signals runtime identity, and final snapshot readability by the intended
consumer under ITS own identity. No root, no privileged container, no
world-writable (0777) workaround. Collected metadata confidentiality preserved
(the handoff carries no secrets; authenticity is the signed manifest). The
`doctor` C7 `export_dest_writable` diagnostic is exercised per backend. Contract 3 requires observed case records
as specified by RID-R009 and TC-RID-G5-Remote. Test policy-specific ownership
and actual server access separately. Preserve customer storage policy.
Standard setup requires no identity inputs or permission commands.

### G6 — Upgrade & data preservation (populated persistent volumes)

Populated-volume upgrade acceptance to beta.4 from **1.9.0, beta.1, beta.2,
beta.3**, plus a **clean** beta.4 install. Verifies: registered databases,
configuration, credential references, collection history, snapshot metadata,
and existing data are preserved; migrations are idempotent; restart is clean;
no data loss, no duplicate migration, no migration failure.

Three distinct, non-interchangeable proofs (a Docker named-volume result MUST NOT
be reported as a Kubernetes PVC result):

1. **Data-layer (offline)** — `internal/db/upgrade_acceptance_test.go`, the Go
   migration/preservation logic.
2. **Docker named-volume (container, against the candidate image)** — #945
   `scripts/release-gates/ci-infra/provision-g6-upgrade.sh`: runs the ACTUAL
   previously-distributed immutable images (1.9.0/beta.1/beta.2/beta.3) on a real
   Docker named volume, populates real state, upgrades to the candidate image on
   the same volume, and asserts preservation + migration completeness + idempotent
   restart; plus a clean candidate install. Wired into the `qualify-candidate.yml`
   G6 job and `release-staged.yml`. Its preservation oracle is behaviourally
   regression-tested (`g6-upgrade-helpers-test.sh`, CI `g6-upgrade-helpers-selftest`).
3. **Kubernetes PVC (helm upgrade, Recreate strategy)** — governed by
   `specifications/singleton-store-upgrade.md` (STO-R001/R002). This is a SEPARATE
   acceptance; (2) does NOT establish it, and no gate may claim K8s-PVC
   qualification from the Docker named-volume result.

### G_CLEANROOM — Standalone OSS clean-room (all three install methods)

A DISTINCT mandatory gate (not subsumed by G4): the candidate installs and
operates as independent BSD-3 OSS with **no commercial dependency** (no
Analyzer/Workbench/Insight, no commercial license, no `registry.elevarq.com`),
via **all three** installation methods, each monitoring 2 PostgreSQL + 1 MySQL
and exercising first collection, manual + genuinely-scheduled export, a
different-UID consumer read of the `0640` share-group handoff (revised
SAR-R002 / RID-R003, #1036), and restart persistence:

1. **Docker** — candidate image pulled anonymously from public ghcr (by digest).
2. **Helm (kind)** — the candidate chart pulled **by digest** + candidate image.
3. **Native binaries** — the distributed `signals`/`signalsctl` linux/amd64
   artifacts, **SHA-256-verified** against the distributed `SHA256SUMS` (never
   extracted from the image).

Evidence binds to the exact immutable candidate (image digest, chart digest,
native-binary checksums, source identity, build run, qualification run).
**Failure of any one method is a gate failure.** Enforced permanently at both
authorization points (see below): a mandatory `ci-gate` dependency for merge
(the three `*-cleanroom` jobs) and the mandatory `G_CLEANROOM` release gate in
`qualify-candidate.yml` (#947/#980).

## Permanent enforcement (release workflow)

**ONE authoritative publication path (#984, RSR-R006/R013).** Customer-facing
publication is reachable through exactly one path — three distinct steps across
three workflows — and no entry point can publish on fewer than all nine mandatory
gates:

1. **Build once — `release-staged.yml` (build-stage, BUILD-ONLY).** Builds the
   candidate once from the accepted commit (lineage-gated), pushes the image to a
   `-staging` tag and the chart to an **isolated `charts-staging`** repo, and
   records the immutable inventory — **digest + chart digest + binary SHA-256s +
   SBOM (syft) + signatures (cosign) + SLSA provenance** (RSR-R002/R003/R005).
   It does **not** qualify or publish. (Its former integrated `qualify`(G1–G6)+
   `promote` jobs were **retired in #984** — they could publish customer
   artifacts after only G1–G6, bypassing the nine-gate contract.)
2. **Qualify — `qualify-candidate.yml` (the nine mandatory gates).** Runs
   G1,G2,G3,G4,G5,G6,G6_PVC,G_HELM_HET,G_CLEANROOM as independent parallel jobs
   against the **exact built digests** (never a rebuild) and emits a fail-closed
   aggregate `qualification-decision` (qualified only if valid+matching+success
   evidence exists for EVERY gate).
3. **Promote — `promote-candidate.yml` (owner-approved, decision-bound).**
   `consume-decision.py` requires `decision=qualified` + `all_mandatory_satisfied`
   + `PUBLISH_DIGEST == qualified digest`, behind the `production` Environment
   owner approval, then retags the **same qualified digest** to the customer tags
   (image + Docker Hub + chart repo; `latest` only for GA) — no rebuild.

The legacy tag-driven **`release.yml` is retired fail-closed** (RSR-R013): it has
no tag trigger, and every publish job (`publish`, `publish-chart`,
`build-binaries`, `release`) depends on a `retired-path` guard that `exit 1`s, so
no dispatch or rerun can publish. `beta4-acceptance.yml` remains a manual
recovery-execution runner, not a publication gate.

This single-path invariant is regression-guarded by
`tests/release_publication_path_test.go` (no workflow publishes outside
`promote-candidate.yml`; `release-staged.yml` has no qualify/promote job) and the
behavioural `promote-authz-negatives-selftest` (consume-decision.py refuses an
incomplete / not-qualified decision).

## Single authoritative release process (RSR) — owner decision APPROVED (#899)

One digest-bound release path. Every customer-facing publication (image, Helm
chart, binaries, GitHub release, Docker Hub mirror) is authorized by exactly one
fail-closed gate, `scripts/release-gates/authorize-publication.sh`, invoked
immediately before each distribution step. The gate distributes nothing; it
verifies and either authorizes or refuses. STDD applies to the release
architecture itself: these requirements are the spec, the gate is the
implementation, and `tests/release_authorization_test.go` are the (executed)
acceptance tests — including the mandated negative cases.

| ID | Requirement |
|----|-------------|
| RSR-R001 | A release originates only from an **approved `main`** commit (lineage/ancestry gate). |
| RSR-R002 | All release artifacts are **built once** from that commit; no rebuild downstream. |
| RSR-R003 | The build records **immutable identities** (image digest, chart digest, binary SHA-256s), **checksums, signatures (cosign), SBOMs (syft), and SLSA provenance** — the artifact inventory. |
| RSR-R004 | Qualification (G1–G6) runs against the **exact artifacts** that will be distributed (the recorded digests), never a source build. |
| RSR-R005 | Qualification evidence **binds** to the `{source_sha, release_version, complete artifact inventory}` tuple; a mismatch in any is fatal. |
| RSR-R006 | Publication **promotes** the qualified artifacts (retag/copy the same digest) — **never rebuilds or substitutes** (`PUBLISH_DIGEST == CANDIDATE_IMAGE_DIGEST`). |
| RSR-R007 | Artifact **integrity is verified at every distribution destination** (GHCR, Docker Hub, chart registry, GitHub release) against the recorded digest/checksum. |
| RSR-R008 | **All existing distribution channels + capabilities are preserved** — image, Helm chart, binaries, GitHub release, Docker Hub mirror, cosign/SBOM/provenance. GA functionality is never removed as a shortcut. |
| RSR-R009 | The **beta / rc / GA** channel distinction is preserved and explicit. |
| RSR-R010 | A **beta/rc (prerelease) never updates `latest`/stable** (`MOVE_LATEST` refused for non-GA channels). |
| RSR-R011 | Customer-facing publication requires **explicit owner approval** (the `production` GitHub Environment; `OWNER_APPROVED=true` only when that gate released it). |
| RSR-R012 | The gate **fails closed** when evidence is missing, incomplete, or mismatched — any ambiguity refuses publication. |
| RSR-R013 | **No entry point bypasses the gate** — manual dispatch, tag creation, workflow reruns, and any other trigger route through the same authorization; the legacy tag-triggered rebuild-and-publish path is retired as an alternative route to customer publication. |

**Invariant (fail-closed):** absent complete, matching, owner-approved evidence
binding the exact artifacts, **nothing is published** — on any trigger.

**Mandated negative tests (executed in the `test` leg, `tests/release_authorization_test.go`):**
an **unqualified artifact** (no evidence), a **different/substituted digest**, a
**source-only green CI run** (green but no digest/gate/artifact binding), and an
**unauthorized attempt** (no owner approval) each **cannot** result in
publication — plus a prerelease-cannot-move-latest guard and an
incomplete-inventory guard. A positive control proves a fully-qualified,
owner-approved, digest-matched request authorizes.

**Implementation status:** RSR-R001..R012 are enforced by the authorization gate
+ its executed negative tests. **RSR-R013 is now wired:** `release-staged.yml`'s
owner-gated `promote` job is the single publication path — it runs
`authorize-publication.sh`, then promotes the qualified digest (no rebuild) to
GHCR release tags (prerelease → `:version` only; GA also `:major.minor`,
`:major`, `:latest`), mirrors the same digest to Docker Hub (signed + integrity-
verified at the destination), builds the Go binaries once from the qualified
source, and creates the GitHub release with the SBOM + checksums. `release.yml`'s
`push: tags` rebuild-and-publish path is retired (manual-dispatch only, with a
fail-closed `retired-path` guard on every publication job), so no tag, dispatch,
or rerun can publish an artifact that was not qualified at its exact digest. GA
distribution is migrated, not dropped. End-to-end validation is the owner-gated
staged run; no customer artifact publishes without the `production` approval.

## Analyzer compatibility and commercial integration

Signals is an independent BSD-3-Clause product. For standalone Signals publication,
require all nine gates (G1–G6, G6_PVC, G_HELM_HET and G_CLEANROOM),
CI at the authorized source commit, Trivy scanning,
cosign signature and attestation, release identity, the qualified digests without
rebuilding, and all existing supply-chain and owner approvals. Standalone
installation and operation require no Elevarq account, license, commercial
registry credentials or other Elevarq product.

Commercial integration publication requires separate evidence (#948). Test the
exact distributed Analyzer with fresh, signed Signals exports. Verify read
and retirement under a distinct non-root consumer UID. Trace each
snapshot and source through ingestion, analysis, Insight enrichment and the
authenticated Workbench report. A history_only result, a source review or a
successful pull alone cannot establish compatibility. Record the downstream versions and digests.

Keep commercial download and onboarding evidence (#969) separate from licensed
Analyzer operation. The publisher remains responsible for all required
distribution channels including registry.elevarq.com, with digest and signature
checks for each (#1004). These
obligations place no commercial prerequisite on standalone customers.

## Reviewer coordination — acceptance-test entrypoint interface (G4/G5)

G4 (clean-room install) and G5 (shared-storage matrix) overlap the independent
reviewer's acceptance tests. To avoid duplication, the Signals side owns G1, G2,
G3, and G6 directly, and G4/G5 invoke **reviewer-owned entrypoints** — they fail
closed until wired. The interface the reviewer implements:

| Gate | Env var pointing at the reviewer script | Inputs (env) | Contract |
|---|---|---|---|
| G3 | `G3_REVIEWER_ENTRYPOINT` (executable path) | `CANDIDATE_IMAGE_DIGEST` | exit 0 = full live engine/version matrix (incl. TimescaleDB) passed against the candidate image; non-zero = fail. |
| G4 | `G4_REVIEWER_ENTRYPOINT` (executable path) | `CANDIDATE_IMAGE_DIGEST`, `CANDIDATE_CHART_DIGEST` | exit 0 = all install acceptance passed against the digest; non-zero = fail. Must cover clean Docker + Compose + Helm, JKL shape (2×PG + 1×MySQL + shared storage), external connectivity. |
| G5 | `G5_REVIEWER_ENTRYPOINT` (executable path) | `CANDIDATE_IMAGE_DIGEST` | exit 0 = storage matrix passed; non-zero = fail. Must cover named-volume/bind/existing-dir/NFS/SMB × {UID/GID, shared group, ACL, umask} + consumer-read, no root/privileged/0777. |

**No hollow gates (#898).** Every mandatory gate fails closed independently. No
echo-only step, missing runner, placeholder, skipped test, unexecuted assertion,
or missing/empty required env var (notably `CANDIDATE_IMAGE_DIGEST`) may produce
a successful mandatory gate. G1 (provenance), G3 (live matrix), G4, G5, and the
G6 PVC variant all exit non-zero unless they actually execute against the exact
candidate digest — a no-digest dispatch is a dry run that can never be accepted.

When unset, `g4-install.sh`/`g5-storage.sh` exit non-zero (a not-yet-wired
mandatory gate is a failure, never a pass). The Signals-side artifact-pin check
in G4 always runs regardless.

The reviewer reviews commit `69514e8` (frozen target) and **every** correction
commit (`52d6e10`, `5475283`, `df0eb22`, `44bf12a`, `aae773c`, `39db39e`, and
the commit carrying these review-item follow-ups) and the final candidate SHA.
