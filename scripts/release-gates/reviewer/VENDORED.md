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

## Independent G3 verifier (#912) — vendored byte-identically 2026-12-09 from `~/signals-acceptance-suite/`

- `g3-verify.py` — the raw-evidence verifier: `--evidence <legdir> --expected <json> --leg <engine:label> --digest <...> --pubkey <...>`. Recomputes every `manifest.files` SHA-256, verifies the Ed25519 signature under the PINNED trusted key (rejects a self-certified/substituted signer), and checks engine/version/extension+version/fixture/mandatory-collectors/approved-skips/snapshot-count/digest/freshness/replication — trusting no producer boolean.
- `g3-expected.json` — authoritative per-`<engine>:<label>` expectations (22 configs). A leg with no entry is fail-closed REJECTED.
- `g3_negative_test.sh` — the executable negative suite (positive control + 14 negatives = 15/15); run in mandatory CI (`ci.yml` job `g3-verifier-negatives`, in `ci-gate.needs`).
- `EVIDENCE-CONTRACT.md` — the versioned producer⇄verifier evidence contract (v1): per-leg `G3_EVIDENCE_DIR/<engine>-<label>/` extracted export + injected binding fields.

Vendored digests (drift tracking):

```
g3_db_matrix.sh            sha256:68abea08887856d1c7f583df157b3f2cbd7fe98cbda6fba4478ed1ed5ba5d57b
g4_reviewer_entrypoint.sh  sha256:8f0adabc633baa20122d076ab71d56f1c368bfc0be5614345c1a6a58fdec641b
g5_reviewer_entrypoint.sh  sha256:b65bd485ab497f0d688cc4e47709485f3228779a617e79f9cf47fb78d03d262c
g3-verify.py               sha256:7b35a3cfd2adf63cd6fdf8a2ab32c7757f73c0700a1107fb64924d744f25ffd3
g3-expected.json           sha256:9a9f1739c6e695ab9e38861fa3b9bcfeb0f43d10de2fdba56f563076a8afd90e
g3_negative_test.sh        sha256:aeb1b7d8f5134b54ece618d6bb16ce7355ce309a6ee92146ea8c35d20a55d6be
EVIDENCE-CONTRACT.md       sha256:945add9189c8569a7e5f3d7730759c317a1e27ade3e1cb66db9a3ab441b98caf
```

COORDINATION (#912): `g3-expected.json` currently has timescaledb `2.x-pg15/16/17`.
The TimescaleDB investigation added **pg18** (upstream 2.23+) and a **pg14** leg
(TimescaleDB ≤2.19). The reviewer must regenerate `g3-expected.json` to add
`timescaledb:2.x-pg18` (+ a pg14 entry on the compatible TimescaleDB version) so
the expected inventory matches the producer matrix; I will not edit their
assertions — coordinated on #912.

Re-vendor only from the reviewer's released suite, preserving the assertions
exactly.
