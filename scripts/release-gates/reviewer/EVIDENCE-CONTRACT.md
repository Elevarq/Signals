# Producer ⇄ independent-verifier G3 evidence contract — v2 (signed binding sidecar)

v1 required producer-injected fields inside `metadata.json`, which is inside the
Ed25519-signed snapshot — injecting them invalidates the signature. v2 keeps the
signed snapshot byte-for-byte intact and carries execution-binding in a SEPARATE,
SEPARATELY-SIGNED `binding.json` sidecar that is cryptographically bound to the
exact snapshot and candidate. Unsigned sidecar assertions are never trusted.

## Directory layout (per leg) `G3_EVIDENCE_DIR/<engine>-<label>/`
Signed snapshot (extracted, UNTOUCHED):
- `manifest.json` (v3: `files` name→sha256 map), `manifest.json.sig` (Ed25519 by the SIGNALS signing key over manifest.json bytes), `metadata.json`, `collector_status.json`, every data file in `files`.
Signed binding sidecar:
- `binding.json` + `binding.json.sig` (Ed25519 by the QUALIFICATION key over binding.json bytes).

## binding.json (contract_version: 2) — REQUIRED fields
- `snapshot_manifest_sha256` = `sha256(manifest.json)` — binds the sidecar to THIS snapshot (swap detection).
- `image_digest` = the exact candidate `<ref>@sha256:…` under qualification (substitution detection).
- `fixture_id` (e.g. `replicated-keeper-ch1-ch2` / `single-node`), `replica_count` (replicated), `execution_timestamp`, `qualification_run_id` (ties to a trusted qualification execution; replay detection).

## Two pinned trusted keys (out-of-band, not read from evidence)
- `--pubkey` = SIGNALS snapshot signing key (SAR-R005). Verifies `manifest.json.sig`; the manifest's embedded `public_key` must equal it.
- `--qual-pubkey` = QUALIFICATION execution key (the CI identity that ran the matrix). Verifies `binding.json.sig`.

## Verifier behavior (fail-closed; `g3-verify.py`)
1. Verify `manifest.json.sig` under the pinned SIGNALS key; recompute every `files` sha256 (snapshot integrity, untouched).
2. Verify `binding.json.sig` under the pinned QUALIFICATION key; require `contract_version==2`.
3. Bind: `binding.snapshot_manifest_sha256 == sha256(manifest.json)` (reject swapped snapshot); `binding.image_digest == candidate` (reject substituted candidate); `execution_timestamp` + `qualification_run_id` present (reject replay/stale).
4. **Snapshot facts** (engine, server_version, extensions, snapshot_count, collectors) are read ONLY from the SIGNED snapshot — never the sidecar. **Execution facts** (candidate digest, fixture_id, replica_count) from the SIGNED binding.
5. Per the authoritative expectation (`g3-expected.json`): engine/version/extension/fixture/mandatory-collectors/approved-skips-only/snapshot-count/replication. Missing expectation entry ⇒ reject.

## Negative behavior (all demonstrated, `g3_negative_test.sh` 15/15)
Rejected: wrong version, wrong engine, plain-PG-as-TimescaleDB, missing/one-only/unexpected-skip/invalid-reason collectors, missing snapshot_count, tampered snapshot file, untrusted snapshot signature, **modified binding, swapped snapshot, substituted candidate identity, untrusted binding signer, replayed evidence**.

## Producer requirement (v2) — coordinate
The producer (`g3-produce-evidence.sh`) currently emits `binding.json` UNSIGNED and WITHOUT `snapshot_manifest_sha256` (contract_version 1). v2 requires it to (a) add `snapshot_manifest_sha256` + `qualification_run_id`, set `contract_version: 2`, and (b) sign `binding.json` with the qualification key → `binding.json.sig`. Until then the verifier fails closed (missing `binding.json.sig` / wrong contract_version) — never a silent pass.
