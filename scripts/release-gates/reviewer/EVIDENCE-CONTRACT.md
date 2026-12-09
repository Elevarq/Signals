# Producer ⇄ independent-verifier G3 evidence contract (v1)

Coordination artifact for Recovery to vendor byte-identically. Defines the exact
layout both sides implement so the independent verifier consumes the REAL
producer's evidence (not synthetic records).

## Directory layout (per leg)
`G3_EVIDENCE_DIR/<engine>-<label>/` containing the **extracted** export:
- `manifest.json` — v3 schema: `manifest_version`, `signals_version`, `generated_at`, `public_key`, `signature_alg`, `algorithm`, `files` (name→sha256 map).
- `manifest.json.sig` — detached Ed25519 signature (hex) over the exact `manifest.json` bytes.
- `metadata.json` — with the producer-injected binding fields (below) plus the export's own fields.
- `collector_status.json` — array of `{collector, status, reason?}`.
- every data file listed in `manifest.files` (so the verifier recomputes each SHA-256).

Raw ZIP handling: the producer MUST extract the export ZIP into `<engine>-<label>/`
(not leave only the `.zip`), because the independent verifier recomputes hashes and
re-verifies the signature over the loose files. The `.zip` MAY also be kept under
`raw/<leg>/` for archival.

## Producer-injected binding fields (in metadata.json)
`image_digest` (== the qualified candidate `@sha256:`), `engine`, `server_version`
(actual, queried from the live server), `fixture_id`, `execution_timestamp`
(freshness), `snapshot_count`; for `extensions`: `{timescaledb: "<version>"}`;
for replicated ClickHouse: `replica_count` and `replication_collectors`.

## Trusted signing-key provenance
The verifier is given the trusted Ed25519 **public key** out-of-band (`--pubkey`),
pinned from the Signals signing identity — NOT read from the evidence. The verifier
rejects any manifest whose embedded `public_key` != the pinned key (no self-certified
swap). Key provenance: the Signals export signing key (SAR-R005), published once and
pinned in the qualification workflow secret/variable.

## Validation behavior (verifier)
Per leg, fail-closed unless ALL hold: signature verifies under the pinned key;
every `manifest.files` entry's recomputed SHA-256 matches; `image_digest` == candidate;
`execution_timestamp` present; `engine` == expected; `server_version` matches the
version regex; required extension+version present (TimescaleDB); `fixture_id` matches;
every mandatory collector `success`; any non-success collector is an approved skip
with a matching reason; `snapshot_count` exact; replicated ClickHouse has
`replica_count>=2` + the cluster/replica collectors. A leg with no authoritative
expectation entry is REJECTED (fail-closed, never a pass).

## Versioning
`contract_version: 1`. Any change to the layout or binding fields bumps it; the
verifier refuses an evidence set whose contract version it does not implement.
