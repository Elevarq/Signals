# CI infrastructure interface for the independent acceptance suite

For the recovery session to provision on ephemeral CI runners. The reviewer suite
is driven ONLY by real execution evidence, never by a boolean "wired" flag — a
flag that is set but whose backend did nothing is a FAIL, not a pass.

## G3 — live DB matrix (`g3_db_matrix.sh`, pointed at by `G3_REVIEWER_ENTRYPOINT`)
Inputs: `CANDIDATE_IMAGE_DIGEST` (pinned `@sha256:`), `G3_EVIDENCE_DIR`.
For EACH approved (engine,version) leg the CI must, against the **candidate image
digest** (not a source build), run the Signals daemon → one collect → one export,
then write `G3_EVIDENCE_DIR/<engine>-<version>.json` with the fields in the
`g3_db_matrix.sh` header: `image_digest` (== candidate), **actual** `server_version`
read from the server, `collectors_expected/success/failed/skipped` (+reasons), and
`snapshot{snapshot_count,manifest_ok,all_collectors_status_success,no_foreign_engine}`.
A leg with no evidence file → MISSING → qualification fails. Required legs:
PostgreSQL 14–19; TimescaleDB 2.x on PG 15/16/17; MySQL 8.0/8.4/9.7/26.10;
MariaDB 10.6/10.11/11.4/11.8/12.3/13.1; ClickHouse 24.8; SingleStore 9.1.x.

## G4 — install acceptance (`g4_reviewer_entrypoint.sh`)
Inputs: `CANDIDATE_IMAGE_DIGEST`, `CANDIDATE_CHART_DIGEST`.
Provision:
- **Kubernetes**: an ephemeral cluster (kind/k3s on the runner). Export `KUBECONFIG`
  and set `G4_K8S_WIRED=1` ONLY after `kubectl get nodes` returns Ready. The test
  performs a real `helm install` of `CANDIDATE_CHART_DIGEST` (image pinned to
  `CANDIDATE_IMAGE_DIGEST`) and asserts: pod Ready, external API reachable + auth,
  PVC bound, one collect+export, survives pod restart. Render alone is not install.
- **JKL shape**: 2× PostgreSQL + 1× MySQL containers + a shared-storage dir + a
  separate consumer uid. Set `G4_JKL_WIRED=1` after they are up; the test drives
  the canonical docs end-to-end and records elapsed time (≤15 min) + manual steps.

## G5 — storage matrix (`g5_reviewer_entrypoint.sh`)
Input: `CANDIDATE_IMAGE_DIGEST`. Must run on **Linux** (not Docker Desktop).
Provision each backend and point the test at it; the test performs REAL
create/write/rename/remove as the Signals uid/gid and verifies via `stat`/consumer-read:
- bind mount + docker named volume (always).
- **NFS**: an in-runner NFS server export (e.g. `nfs-ganesha`/`kernel nfsd`);
  provide the mount; set `G5_NFS_SMB_WIRED=1` only after a real file write+stat on
  the NFS mount succeeds (and across `all_squash,anonuid=` mapping).
- **SMB/CIFS**: an in-runner Samba share; mount with `uid=/gid=/file_mode=`.
Scenarios per backend: different-owner + shared group (setgid), POSIX ACL, umask
022 and 077, configurable runtime UID/GID. No chmod 777 / root / privileged.

## Execution-evidence rule
Each entrypoint asserts the operation actually happened (file created and `stat`ed,
API actually answered, snapshot actually validated). The `*_WIRED` env vars must be
set by the provisioning step that stood the backend up, and the entrypoint still
performs and verifies a real operation — the flag gates, the operation proves.
