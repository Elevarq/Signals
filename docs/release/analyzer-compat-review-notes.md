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
