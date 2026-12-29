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

## Independent G3 verifier (#912) — evidence-contract v2 (signed binding sidecar)

- `g3-verify.py` — the raw-evidence verifier: `--evidence <legdir> --expected <json> --leg <engine:label> --digest <...> --pubkey <signals ed25519 pub> --qual-pubkey <qualification ed25519 pub>`. Verifies `manifest.json.sig` under the pinned SIGNALS key + recomputes every `manifest.files` SHA-256 (snapshot integrity, untouched); verifies `binding.json.sig` under the pinned QUALIFICATION key + requires `contract_version==2`; binds the sidecar to THIS snapshot (`snapshot_manifest_sha256`) and candidate (`image_digest`) and rejects replay (`execution_timestamp`/`qualification_run_id`). Snapshot facts (engine, server_version, extensions, snapshot_count, collectors) are read ONLY from the signed snapshot; execution facts (fixture_id, replica_count) from the signed binding — trusting no producer boolean.
- `g3-expected.json` — authoritative per-`<engine>:<label>` expectations (23 legs incl `timescaledb:2.19.x-pg14` and `timescaledb:2.x-pg18`). A leg with no entry is fail-closed REJECTED.
- `g3_negative_test.sh` — the executable v2 negative suite (positive control + 14 negatives = 15/15, incl modified-binding / swapped-snapshot / substituted-candidate / untrusted-binding-signer / replayed-evidence); self-generates throwaway SIGNALS + QUALIFICATION keys, needs no external secret; run in mandatory CI (`ci.yml` job `g3-verifier-negatives`, in `ci-gate.needs`).
- `EVIDENCE-CONTRACT.md` — the versioned producer⇄verifier evidence contract (**v2**, signed binding sidecar): per-leg `G3_EVIDENCE_DIR/<engine>-<label>/` = the untouched extracted signed snapshot + a separately-signed `binding.json` + `binding.json.sig`.

Vendored digests (drift tracking — verified against the committed files):

```
g1_inbound_connectivity.sh sha256:8d7e20381641d1921afac4b9d860cf44ef969c457bcaa98ffbc84c3976861433
g2_shared_storage_write.sh sha256:6a6df28ec3010b8d0c8df368d73fa803f996cc9ae3effa6266a654a9aabdd594
g3_db_matrix.sh            sha256:68abea08887856d1c7f583df157b3f2cbd7fe98cbda6fba4478ed1ed5ba5d57b
g4_reviewer_entrypoint.sh  sha256:8f0adabc633baa20122d076ab71d56f1c368bfc0be5614345c1a6a58fdec641b
g5_reviewer_entrypoint.sh  sha256:b65bd485ab497f0d688cc4e47709485f3228779a617e79f9cf47fb78d03d262c
g6_lineage_provenance.sh   sha256:f791d86a76c251a2118963fc1c44bb2f09ee97069d83df3a0bb17a3e2eef75e6
g3-verify.py               sha256:36f29a56a3a8b3461c130a75a55c3b630b233b3d040c81d4721f6602f34acea9
g3-expected.json           sha256:055a1ef4961199169ee25799194da34e454793cb9925ac89dc5e34b013b66958
g3-expected.pinned.json    sha256:cb00eee244f2e5861307dc6921566ef8f9baa08a63f86b42580ab151b9fe500d
g3_negative_test.sh        sha256:5e8594e4225e0862f73453d1318029515fd0988a1d942268d3c055f553beaa1e
EVIDENCE-CONTRACT.md       sha256:4b86c51971b6d92abb6d674191b31e003e6ff8c26b125de4cc9b3ea0db79b70a
INFRA-INTERFACE.md         sha256:a0b5fef8cf01b9a9a746966dc0337bc069ae803ebf5acd0b02fb59f729ae105e
MATRIX.md                  sha256:ecebff14d8f0aaa84739744b11c11e14ab18d5be5652e1a70fcf0fa7927d45d3
README.md                  sha256:5dccb1b8e38a24f82ae0b5a06046e176767cb251c586af5afb752ec53b27bf58
```

Provenance: re-vendored byte-identically via `git checkout
origin/delivery/independent-acceptance-suite -- scripts/release-gates/reviewer/`
(delivery branch @ **defaa09** — "Evidence-contract v2: signed binding sidecar
(#912)"). The reviewer's own `VENDORED.md` digest block on that branch still
listed the superseded v1 digests; this ledger records the v2 files actually
committed here (recomputed above). The delivery branch is a transfer artifact —
to be retired in the #888 branch cleanup (provenance preserved here).

`g3-verify.py` is the authoritative G3 verdict engine (raw-evidence, two signed
inputs, trusts-no-boolean); the legacy inline-python `g3_db_matrix.sh` is
superseded by it.

Re-vendor only from the reviewer's released suite, preserving the assertions
exactly.

## #996 correction — no longer byte-identical to the delivery branch

Evidence-era pinning (#1165, 2026-12-29): the replay regression now verifies
the preserved candidate #9 evidence against
`testdata/g3-replay/g3-expected.pinned.json` — the expectations
contemporaneous with that evidence (the pre-#825 `g3-expected.json`,
digest above) — never against the live contract
(`specifications/genuine-evidence-replay.md`, GER-R001). The live
`g3-expected.json` therefore carries no replay-driven exemptions
(GER-R002); the brief #825 postgresql:16 exemption is reverted. The pinned
snapshot is immutable fixture material: replace it only together with
re-preserved evidence, as one documented correction (INV-GER-01).

`g3-expected.json` was extended under #825 (2026-12-29): `io_timing_flags_v1`
(new ungated PG flag collector; spec
`specifications/collectors/io_timing_flags_v1.md`) added to
`mandatory_collectors` of every PostgreSQL/TimescaleDB leg, provenance note
appended, digest refreshed. No other legs or semantics touched.

`g3-expected.json`, `g3-verify.py` and `g3_negative_test.sh` were CORRECTED under
**#996** and the digests above were recomputed; they are intentionally no longer
byte-identical to `defaa09`. The vendored suite had been accepted (#912) without
ever executing against genuine product evidence, so it penalised Signals' documented
fault tolerance: collectors that a least-privilege fixture / disabled optional
feature makes legitimately `skipped` (`pg_hba_file_rules_v1`/`privilege_restricted`,
`pg_statistic_ext_data_v1`/`privilege_owner_only`, `mariadb_statement_digests_v1`/
`perf_schema_disabled`) were marked mandatory-success. The correction:

- moves those collectors from `mandatory_collectors` to a per-leg `expected_skips`
  map (exact status+reason the spec defines for that fixture) — `g3-verify.py`
  asserts actual == expected (present + `skipped` + exact reason);
- `g3_negative_test.sh` gains the `expected_skips` drift negatives (E1–E4);
- a MANDATORY genuine-evidence replay regression (`g3-replay-regression-test.sh` +
  `testdata/g3-replay/`) prevents re-accepting any verifier change that has not
  demonstrated correct behaviour against real preserved evidence.

Future re-vendoring must preserve these corrections (do not blind-overwrite from
the delivery branch).
