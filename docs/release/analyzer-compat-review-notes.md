# Analyzer compatibility — review notes for the Signals beta.4 manifest change

Recorded for **tomorrow's Analyzer review**. Analyzer was NOT modified tonight;
Analyzer implementation remains out of scope. These are read-only findings to
drive that review. Compatibility with the **exact currently distributed
Analyzer artifact** is a Signals beta.4 **publication gate**.

## What changed in Signals

- `manifest.json` `files` is now a **map** (`{name: hex-sha256}`), not an array
  of `{name, sha256}` (`#864`, SAR-R003 conformance), and carries the required
  `signals_version` + `generated_at`. The manifest is signed (`manifest.json.sig`,
  Ed25519). `manifest_version` bumped 1→2 (signing, beta.2/beta.3) →3 (map).

## Finding 1 — the Analyzer ingest does NOT consume `manifest.json`

Read-only inspection of the Analyzer worktree
(`internal/analyzer/ingestion/ingestion.go`, confirmed on branch
`4499-supervisor-emit`): ingestion reads a fixed control set —
`metadata.json`, `collector_status.json`, `target_context.json` — plus the
per-collector `*.ndjson` files. There is **no** parsing of `manifest.json`'s
`files` anywhere in Analyzer `internal/` or `cmd/` (zero `json:"sha256"`
structs), so the array→map shape change does **not** break the Analyzer's
snapshot-ingest contract.

## Finding 2 — the Analyzer does NOT verify the manifest signature (for review)

The Analyzer ingest path does **not** verify `manifest.json.sig` / the Ed25519
`public_key`. It trusts `metadata.json` + the `replay_attestation` carried in
run-metadata (the Workbench-enforced contract), not the Signals integrity
manifest. Signals produces a tamper-evident, origin-authenticatable signed
manifest, but **no consumer currently verifies it**. For tomorrow's Analyzer
review: decide whether the Analyzer (or Workbench importer) SHOULD verify the
signed manifest at ingest — if so, it must parse the v3 **map** shape and pin
the expected `public_key`. This is a consumer-side enhancement, tracked for the
Analyzer review, not a Signals change.

## Publication gate (must clear before beta.4 ships)

1. Re-confirm Finding 1 against the **exact released** Analyzer image (not a dev
   worktree): the released ingest does not parse `manifest.json.files`.
2. If any released consumer DOES parse `files`, the v3 map change is a
   coordinated-release blocker — Analyzer must be updated to the map shape in
   lockstep, or an explicitly-versioned compatibility path provided. Do not ship
   a silent breaking snapshot-format change.

## #915 — observed `server_version` + `extensions` in signed `metadata.json` (2026-12-09)

**Change:** the exporter adds three additive keys to `metadata.json` for all
engines (including PostgreSQL): `server_version` (observed, normalized),
`extensions` (observed `pg_extension` inventory), and
`metadata_contract_version` (currently `1`). `schema_version` is unchanged;
collector output (`snapshots.ndjson`, `query_runs.ndjson`,
`collector_status.json`, `query_catalog.json`) and the `pg_version` row carrier
are unchanged (INV-MKR-02 as amended).

**Read-only review of the currently distributed Analyzer** (`~/Projects/Analyzer`,
branch `main`): ingest decodes `metadata.json` via `readMetadata` →
`json.Unmarshal(data, &snapshotMetadata{})`
(`internal/analyzer/ingestion/ingestion.go`), a **plain, tolerant** Unmarshal —
**no `DisallowUnknownFields`** on this path (all `DisallowUnknownFields` usages in
the Analyzer tree are in unrelated subsystems: `ai/*`, `license-mint`,
`decisionconformance`, `decisionresource`, `outcomeevaluator`). Unknown keys are
ignored. `isSupportedSchemaVersion(meta.SchemaVersion)` still passes because
`schema_version` is unchanged.

**Verdict: backward-compatible — no Analyzer change required.** The new
identity block is additive, ignored by the current Analyzer ingest, and does not
alter any field Analyzer reads (`schema_version`, `collected_at`, `ingest_mode`,
`snapshot_count`, `run_scope`). Re-confirm against the exact RELEASED Analyzer
image at the publication gate (same method: grep the ingest path for
`DisallowUnknownFields`; confirm plain Unmarshal).
