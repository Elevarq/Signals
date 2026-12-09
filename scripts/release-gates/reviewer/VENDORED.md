# Vendored independent acceptance suite — DO NOT MODIFY assertions

These scripts are the **independent reviewer's** acceptance suite, vendored
verbatim into the repository so the Beta4 qualification is reproducible from the
repo and does **not** depend on files residing on anyone's laptop
(source: `~/signals-acceptance-suite/`, 2026-12-08).

- `g3_db_matrix.sh` — G3 live DB-matrix entrypoint (`CANDIDATE_IMAGE_DIGEST`,
  `G3_EVIDENCE_DIR`); renders the verdict from per-leg evidence JSON the CI
  producer writes.
- `INFRA-INTERFACE.md` — the reviewer's CI-infrastructure interface contract.
- `g4_reviewer_entrypoint.sh` — G4 install acceptance entrypoint
  (`CANDIDATE_IMAGE_DIGEST`, `CANDIDATE_CHART_DIGEST`).
- `g5_reviewer_entrypoint.sh` — G5 storage-matrix entrypoint
  (`CANDIDATE_IMAGE_DIGEST`).
- `g1_inbound_connectivity.sh`, `g2_shared_storage_write.sh`,
  `g6_lineage_provenance.sh` — helpers the entrypoints invoke.
- `MATRIX.md`, `README.md` — the reviewer's documentation.

**These are independent acceptance assertions. Do not modify them without the
independent reviewer's approval.** `.github/workflows/beta4-acceptance.yml`
points `G4_REVIEWER_ENTRYPOINT` / `G5_REVIEWER_ENTRYPOINT` at the entrypoints
here. Changes are gated by `CODEOWNERS` + `require_last_push_approval` on `main`,
so a modification cannot be both authored and approved by the same identity.

Vendored entrypoint digests (drift tracking):

```
g3_db_matrix.sh            sha256:68abea08887856d1c7f583df157b3f2cbd7fe98cbda6fba4478ed1ed5ba5d57b
g4_reviewer_entrypoint.sh  sha256:8f0adabc633baa20122d076ab71d56f1c368bfc0be5614345c1a6a58fdec641b
g5_reviewer_entrypoint.sh  sha256:b65bd485ab497f0d688cc4e47709485f3228779a617e79f9cf47fb78d03d262c
```

Re-vendor only from the reviewer's released suite, preserving the assertions
exactly.
