# Signals 2.0 — independent acceptance suite (G1–G6)

Owner: independent review session. Tracks issue Elevarq/Signals#897 (under umbrella #889).

**Isolation:** developed outside the repo (no second permanent branch, no edit to the
implementation session's worktree). Integrated into the consolidated `main` only under
controlled review once that branch exists.

**Source of truth:** the owner-approved G1–G6 acceptance contract and the customer-facing
product contract — NOT the current implementation. Expected behavior is derived from the
contract; tests are black-box against a running container / published artifact.

**Demonstration rule:** each test must FAIL against the defective historical artifact and
PASS against the Beta4 candidate. `IMAGE` selects the artifact under test:

```
IMAGE=ghcr.io/elevarq/signals:2.0.0-beta.3 ./g1_inbound_connectivity.sh   # expect FAIL (historical)
IMAGE=<beta4-digest>                         ./g1_inbound_connectivity.sh   # expect PASS (candidate)
```

**Artifact-verified:** tests run the published image at its digest, never a local source build.

**NOT VERIFIED is a blocker, not a pass.** A backend/engine/version that cannot be exercised
is recorded in MATRIX.md with the blocker — never silently skipped.

| Test | Contract | Local-runnable | Needs CI/fleet |
|---|---|---|---|
| g1_inbound_connectivity.sh | G1 | yes (1 container) | — |
| g2_shared_storage_write.sh | G2 | bind/named-vol yes; NFS/SMB in CI | NFS/SMB servers |
| g3_jkl_install.sh (spec) | G3 | no | 2×PG+1×MySQL fleet |
| g4_engine_matrix.sh (spec) | G4 | no | full DB fleet incl TimescaleDB |
| g5_helm_install.sh (spec) | G5 | no | Kubernetes cluster |
| g6_lineage_provenance.sh | G6 | yes (git+gh) | — |

See MATRIX.md for the current fail/pass demonstration record.
