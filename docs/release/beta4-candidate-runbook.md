# Beta4 candidate — construction, qualification, evidence runbook

Prepared while the independent reviewer completes incremental source review of
`a5c23e0`. Execution order: reviewer accepts corrections → owner approves + merges
the recovery PR into `main` → dispatch `release-staged.yml` → full qualification
in CI → owner approves the `production` promotion. Nothing below is executed
until the PR is merged (the dispatch workflows only exist on the default branch
after that).

## 1. CI infrastructure — confirmed available

| Need | Status | Detail |
|---|---|---|
| Runners | ✅ GitHub-hosted `ubuntu-24.04` | 0 self-hosted registered; none required. |
| Multi-arch image build | ✅ | buildx + QEMU on the hosted runner (arm64 is the ~35–45 min long pole). |
| Live DB matrix | ✅ service containers (pinned digests) | PostgreSQL 14–19, TimescaleDB 2.27.2-pg17, MySQL 8.0/8.4/9.7/26.10, MariaDB 10.6–13.x, ClickHouse (+ replicated), SingleStore (`singlestoredb-dev`, `ROOT_PASSWORD` only — no license secret). |
| SBOM + signature + provenance | ✅ | buildx `sbom:true` + `provenance:mode=max` attestations; `cosign` via `sigstore/cosign-installer` (keyless OIDC — `id-token: write`). |
| GHCR push | ✅ | `GITHUB_TOKEN` + `packages: write`. |
| Owner promotion gate | ✅ configured | `production` environment requires reviewer `fheikens`. |

## 2. Infrastructure provisioning REQUIRED before G4/G5 can pass

The reviewer's vendored suite fails closed on these until wired (correct):

- **G4 — Kubernetes (Helm install).** `g4_reviewer_entrypoint.sh` blocks unless
  `G4_K8S_WIRED` is set; "render is not install." A cluster must exist and the
  candidate image loaded into it. **Provisioning:** a `kind` cluster on the
  hosted runner (install kind, `kind create cluster`, `kind load` the candidate
  digest, `helm install` the chart), then set `G4_K8S_WIRED=1`. Also requires
  `CANDIDATE_CHART_DIGEST` (the chart published alongside the image).
- **G5 — NFS + SMB/CIFS servers.** `g5_reviewer_entrypoint.sh` blocks unless
  `G5_NFS_SMB_WIRED` is set; bind-mount + named-volume run now, NFS/SMB do not.
  **Provisioning:** on the hosted runner, start an NFS server (`nfs-kernel-server`)
  and a Samba server (`samba`), mount them, run the matrix across
  UID/GID/group/ACL/umask, then set `G5_NFS_SMB_WIRED=1`.
- **G3 — live engine/version matrix runner.** No `G3_REVIEWER_ENTRYPOINT` has
  been provided yet; `g3-matrix.sh` fails closed until the reviewer supplies the
  live-matrix runner (or it is wired to the ci.yml integration legs against the
  candidate image).

These provisioning steps are **Signals-side CI setup** (they set the wiring
flags the reviewer's assertions consume); they do NOT modify the reviewer's
assertions. They are added to `release-staged.yml`'s `qualify` job in
coordination with the reviewer's expected presentation — **confirm that contract
with the reviewer before wiring**, so the provisioning matches how their suite
expects the cluster / NFS / SMB presented. This is the one open coordination
item; everything else is ready.

## 2b. Provisioning — IMPLEMENTED (wired into `release-staged.yml` qualify)

Real ephemeral infrastructure with actual assertions (not flag-only), in
`scripts/release-gates/ci-infra/`. Each exports its reviewer flag ONLY on
success; a failure exits non-zero and the flag stays unset (fail closed):

- `provision-k8s.sh` — kind cluster + **real `helm install`** of the candidate
  chart+image + rollout/readiness assertions → `G4_K8S_WIRED`.
- `provision-jkl.sh` — **2×PG + 1×MySQL + shared export**, candidate image as
  collector, external `/livez` + `signalsctl` connectivity assertions →
  `G4_JKL_WIRED`.
- `provision-storage.sh` — **real NFS + SMB/CIFS servers**, shared group + POSIX
  **ACLs**, write/rename/remove as the Signals uid + **different-uid consumer
  read**, mode-0644 assertion → `G5_NFS_SMB_WIRED`.
- `g3-produce-evidence.sh` (#904) — for every required leg it **stands up a real
  server of that exact version, creates a least-privilege monitoring role, runs
  the EXACT candidate image (`CANDIDATE_IMAGE_DIGEST`) as the collector against
  it, performs one collect + one export**, queries the live `server_version`
  directly, and writes per-leg evidence JSON (actual `server_version`, collector
  counts parsed from the export's `collector_status.json`, `manifest.json`
  validity, engine-identity) to `G3_EVIDENCE_DIR`. There is no scaffold and no
  commented-out execution: a leg that cannot bring its server up, authenticate
  the candidate, or produce a valid export writes **no** record and fails the run
  (the reviewer's vendored `g3_db_matrix.sh`, `G3_REVIEWER_ENTRYPOINT`, then marks
  it MISSING and rejects). Every mandatory leg is **fatal** (no `|| true`).
  Required legs match the reviewer's list: PostgreSQL 14–19; **TimescaleDB 2.x on
  PG 15/16/17** (collected over the PostgreSQL protocol, engine `postgresql`);
  MySQL 8.0/8.4/9.7/26.10; MariaDB 10.6/10.11/11.4/11.8/12.3/13.1; ClickHouse
  24.8; SingleStore 9.1.
  - **Replicated ClickHouse (#904/#2):** `clickhouse-replicated:24.8` is a
    MANDATORY, FATAL leg in the reviewer's `g3_db_matrix.sh` REQUIRED list. The
    producer stands up the **real** replicated cluster (keeper + ch1 + ch2 with a
    `ReplicatedMergeTree`, via `scripts/clickhouse-cluster-fixture.sh`), asserts
    `system.clusters`=2 replicas + `system.replicas` carries the table, runs the
    candidate against ch1, and emits `clickhouse-replicated-24.8.json`. A
    single-node substitute is never accepted. `ci.yml`'s
    `integration-clickhouse-replicated` leg remains in `ci-gate` for the
    source-build side.

**Known limitation (demonstrated):** kernel `nfsd` may not load on a
GitHub-hosted runner. `provision-storage.sh` detects this and **fails closed
with exit 3**, naming the alternative — userspace **nfs-ganesha** in a
privileged container, or a **self-hosted runner / external NFS**. If the hosted
runner cannot support kernel NFS, that alternative infrastructure is required
to complete G5.

**Reviewer coordination (open items):**
1. RESOLVED — the reviewer delivered `g3_db_matrix.sh` + `INFRA-INTERFACE.md`
   (vendored verbatim). G3 is evidence-driven: the producer writes per-leg JSON,
   the reviewer's script renders the verdict. Reviewer ACCEPTED adding `clickhouse-replicated:24.8` as a mandatory REQUIRED leg (#2); re-vendored.
2. The reviewer's g4/g5 flags are caller-asserted; the REAL ops+assertions live
   in the provisioners above. Confirm this division (I own execution, the
   reviewer owns the independent connectivity/bind/named-volume assertions) and
   the presentation (kubeconfig, mount points, share names) matches the suite.

These execute in CI on the **post-merge** staged dispatch (the only place the
full stack runs); pre-merge they are authored + shellcheck/actionlint-clean.

## 3. Staged Beta4 invocation (after the PR is merged to main)

```
# 1. Construct + qualify the candidate (authorized):
gh workflow run release-staged.yml -f version=2.0.0-beta.4 --ref main
#    → build-stage: builds ONCE, records digest + SBOM + cosign + provenance
#    → qualify:     G1–G6 against that EXACT digest (fail-closed)
#    → promote:     WAITS on the `production` environment (owner approval)
#
# 2. Owner reviews the qualification evidence, then approves `production`
#    in the GitHub UI (do NOT auto-approve). promote then retags the SAME
#    digest to ghcr.io/elevarq/signals:2.0.0-beta.4 — no rebuild.
```

## 4. Expected artifact inventory

| Artifact | Where | Immutable ref |
|---|---|---|
| Multi-arch image (amd64+arm64) | `ghcr.io/elevarq/signals` | `@sha256:…` (build-stage output) |
| SBOM attestation | attached to the image | `cosign download sbom <digest>` |
| SLSA provenance attestation | attached to the image | buildx `provenance:mode=max` |
| cosign signature | sigstore / GHCR | `cosign verify <digest>` |
| Helm chart | `oci://ghcr.io/elevarq/charts/signals` | chart digest (for G4) |
| Binding evidence | workflow artifact `candidate-evidence-2.0.0-beta.4` | `version` + `source_sha` + `image_digest` |
| Promoted release tag | `ghcr.io/elevarq/signals:2.0.0-beta.4` | == the qualified digest (no rebuild) |

## 5. Qualification evidence checklist (all required before promotion)

- [ ] **G1** lineage: candidate descends from `db45491`; SBOM + cosign verify on the digest; GPG release-tag rejection test green.
- [ ] **G2** correctness: traceability + spec-lifecycle + acceptance-test + fingerprint gates; `go test -race ./...`; functionality-inventory diff shows no loss.
- [ ] **G3** DB matrix LIVE against the candidate image: PostgreSQL 14–19, **TimescaleDB**, MySQL 8.0/8.4/9.7/26.10, MariaDB 10.6–13.x, ClickHouse (+replicated), SingleStore — each recording version/digest/collectors/snapshot-validation.
- [ ] **G4** install: clean Docker + Compose + **Helm** against the candidate digests; JKL shape (2×PG + 1×MySQL + shared storage); external `signalsctl` connectivity.
- [ ] **G5** storage: named-volume/bind/existing-dir/**NFS**/**SMB** × {UID/GID, group, ACL, umask} + consumer-read; no root/privileged/0777.
- [ ] **G6** upgrade: populated **container-volume** upgrade 1.9.0/beta.1/beta.2/beta.3 → beta.4 + clean; idempotent; restart-safe; no data loss.
- [ ] **Digest binding (#899):** every gate ran against the one build-stage digest; the promoted tag == that digest.
- [ ] **Analyzer compat (publication gate):** re-confirm against the exact released Analyzer artifact that `manifest.json` (v3 map) is not consumed by its ingest.
- [ ] **Owner approval** of the `production` environment (human gate).
