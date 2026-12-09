# Demonstration record — fail-against-historical / pass-against-Beta4

Updated by the independent review session. "Demonstrated" = executed this session with evidence.
Beta4 column is pending the consolidated recovery commit + Beta4 candidate.

| Test | Historical artifact | Result vs historical | Beta4 candidate | Blocker if not run |
|---|---|---|---|---|
| G1 inbound connectivity | ghcr.io/elevarq/signals:2.0.0-beta.3 | **FAIL (demonstrated)** — listener `0100007F:1F91` (127.0.0.1:8081); host→published port HTTP 000; exit 1 | pending | — |
| G1 positive control | beta.3 + `SIGNALS_LISTEN_ADDR=0.0.0.0:8081` | reachable: unauth 401 / auth 200 (mechanism confirmed) | pending | — |
| G2 shared-storage write | beta.3 | NOT RUN locally | pending | macOS Docker Desktop virtualizes bind-mount ownership → authoritative run is Linux CI (script exits 2 = NOT VERIFIED on Desktop) |
| G3 JKL install (2×PG+1×MySQL) | beta.3 | NOT RUN | pending | full DB fleet → CI |
| G4 engine matrix incl TimescaleDB | beta.1 (engines) / beta.3 (PG) | NOT RUN | pending | full DB fleet incl a real TimescaleDB server → CI |
| G5 Helm/K8s install | beta.3 | NOT RUN | pending | Kubernetes cluster → CI |
| G6 lineage/provenance | v2.0.0-beta.3 | would FAIL G6.1/G6.2 (beta.3 not descended from a consolidated main; 0 engine files) | pending | needs the Beta4 tag |

## G1 raw evidence (this session)
```
$ IMAGE=ghcr.io/elevarq/signals:2.0.0-beta.3 HOST_PORT=38083 ./g1_inbound_connectivity.sh
  listener (hex): 0100007F:1F91  (127.0.0.1 loopback-only)
  [G1.2] FAIL: loopback-only bind — unreachable via published port
  [G1.3/1.4] host->published 38083: unauth=000 auth=000
  [G1.8] after restart auth=000
G1: FAIL   (exit 1)

# positive control (fix mechanism):
beta.3 + SIGNALS_LISTEN_ADDR=0.0.0.0:8081  ->  unauth=401  auth=200
```
Source facts: `internal/config/config.go:543` default `127.0.0.1:8081`; `docs/container.md:33`/`DOCKER_HUB.md:54` publish `-p 8081:8081` without the override. Issue: Elevarq/Signals#890.

## Consolidation review (origin/recovery-beta4-consolidation @ 39db39e)
- Source: ACCEPTED WITH NON-BLOCKING FINDINGS (verdict on Elevarq/Signals#889). Authorizes Beta4 candidate construction only; not artifact qualification or publication.
- Fixed at source (independently verified): #864 manifest map+v3 (Analyzer unified-v1.5.5 ignores manifest.json → non-breaking), #881 sslmode cloud/IAM guard, #871/#882 storage dir+umask, #890 listener (Dockerfile ENV 0.0.0.0).
- This suite still owns the gaps the recovery harness does not enforce:
  - g1_inbound_connectivity.sh → owner-G1 inbound (recovery workflow has no explicit inbound gate; finding #889/3).
  - g2_shared_storage_write.sh → overlaps recovery g5-storage.sh (currently a fail-closed stub).
  - G3/G4 engine+TimescaleDB against the candidate DIGEST → recovery G3 is hollow (#898); run this suite against the Beta4 image when built.
- Next action: when the Beta4 image+chart digests exist, run g1/g2 + the engine matrix (incl TimescaleDB) against the digest; feed results into beta4-acceptance.yml G4/G5.

## Notes
- All runs leave zero leaked containers (verified `docker ps` == 0 after each).
- No test derives expected behavior from the implementation; expectations come from the G1–G6 contract.
- NOT RUN rows are blockers to release unless the owner grants an explicit exception — not silent skips.
