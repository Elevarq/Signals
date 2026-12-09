# Elevarq Signals — Release Acceptance Contract (G1–G6)

Status: ACTIVE for v2.0.0-beta.4 and all subsequent releases.

This contract is the authoritative, mandatory set of release gates for Elevarq
Signals. A release candidate is **rejected** unless every gate below passes
against the **exact immutable candidate artifacts** (image digest + chart
digest), not source alone.

## Independent protection (anti-self-weakening)

This contract and the gate scripts it names MUST be protected independently of
the candidate codebase so a candidate cannot weaken its own gate:

- `docs/release/acceptance-contract.md`, `scripts/release-gates/**`, and
  `.github/workflows/beta4-acceptance.yml` are owned in `CODEOWNERS` by the
  release-engineering owner and require a **separate approval** from the PR that
  changes the candidate.
- The acceptance workflow checks out the contract + gate scripts at the
  protected ref, not from the candidate PR's working tree, so a PR cannot both
  change behaviour and relax the gate that would catch it in the same change.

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
| TimescaleDB | 2.x on PG 15/16/17 | PostgreSQL-compatible; the PG collectors + the TimescaleDB extension gate |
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
`doctor` C7 `export_dest_writable` diagnostic is exercised per backend.

### G6 — Upgrade & data preservation (populated persistent volumes)

Populated-volume upgrade acceptance to beta.4 from **1.9.0, beta.1, beta.2,
beta.3**, plus a **clean** beta.4 install. Verifies: registered databases,
configuration, credential references, collection history, snapshot metadata,
and existing data are preserved; migrations are idempotent; restart is clean;
no data loss, no duplicate migration, no migration failure. The data-layer
logic is covered offline by `internal/db/upgrade_acceptance_test.go`; the
container-volume (PVC) variant runs against the candidate image in CI.

## Reviewer coordination

G4 and G5 (clean-room install + shared-storage matrix) overlap the independent
reviewer's acceptance tests. To avoid duplication, the acceptance workflow
invokes the reviewer-owned test entrypoints where provided
(`scripts/release-gates/g4-install.sh`, `g5-storage.sh`); the Signals-side
workflow owns G1, G2, G3, and G6 directly. The reviewer reviews commit
`69514e8` and every correction commit (`52d6e10`, `5475283`, `df0eb22`,
`44bf12a`, `aae773c`) and the final candidate SHA.
