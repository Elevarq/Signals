# Documentation/migration evidence storage (Signals 2.1)

## Status

DRAFT

Decision record for the Signals 2.1 documentation/migration collection
mode's storage architecture (#1172, owner assignment 2026-12-29).
Investigation + decision only — nothing in this document is shipped;
Signals 2.0 observation behavior, export formats, and Analyzer
consumption are unchanged. This spec becomes ACTIVE only when the 2.1
implementation ships against it.

## Purpose

Signals supports two collection modes:

1. **Observation** (1.x/2.0, shipped): scheduled collection of
   operational metrics/configuration, stored in the local SQLite store,
   exported as signed ZIP snapshots, consumed by Analyzer.
2. **Documentation/migration** (2.1, this decision): explicitly
   initiated, on-demand collection of database structures, DDL,
   procedural source, dependencies and permissions — the evidence
   Migrator needs. No recurring schedule. Evidence must outlive the
   collection run and remain available through multi-month projects.
   Migrator depends on Signals, never the reverse.

This document records where that evidence is stored, in what format, and
how Migrator accesses it.

## Verified current state (implementation, not plans)

Observation storage/export (shipped):

- Store: local SQLite (`database.path`, default `/data/signals.db`);
  snapshots + query_runs + query_results tables, atomic insertion
  (`internal/db/db.go` `InsertCollectionAtomic`), ULID ids, per-target
  engine identity (`internal/engineid`).
- Export package: ZIP with `metadata.json`, `collector_status.json`,
  `snapshots.ndjson`, `query_catalog.json`, `query_runs.ndjson`,
  `query_results.ndjson`, `manifest.json` (SHA-256 per member) +
  `manifest.json.sig` (Ed25519, key persisted at
  `<db-dir>/export-signing.key`; `internal/export/export.go`,
  `signkey.go`).
- Write path: temp file + atomic rename (`O_TMPFILE` fast path,
  `internal/export/scheduled.go:405-446`, `handoff_linux.go`) into
  `export_dest`; filename `<instance>-t<targetID>-<RFC3339Nano>.zip`.
- Destinations: local directory / bind mount / NFS / SMB (a directory is
  a directory — remote-mount semantics qualified by the G5 storage gate
  and `deploy/standalone/STORAGE.md`); S3 (`s3://` `export_dest`,
  `internal/export/s3sink.go`, SE-R020..R025, SSE enforced).
- Retention: `export_max_files` + `export_retention_days`, per target,
  pruned after each export (`scheduled.go pruneTarget`); S3 retention
  delegated to lifecycle rules. Store retention per RetentionClass.
- Consumption: Analyzer polls the destination, verifies manifest digests
  + signature, reads the members (specs: `scheduled-export.md`,
  `multi-engine-report-contract.md`).

Documentation/migration evidence (partially shipped):

- One-off collectors `cmd/ase-collect`, `cmd/oracle-collect`,
  `cmd/pg-collect` emit a single `signals-snapshot.v1` JSON document with
  `metadata.kind: "migration-evidence"`, `run_mode`, `consistency_point`,
  and an `areas` map (`internal/migrationsnapshot/envelope.go`): each
  area carries `status`, `schema_version` (e.g. `structural-catalog.v1`,
  `procedural-source.v1`, `security-ownership.v1`, engine-specific
  additions), `digest` (SHA-256 of canonically re-marshaled payload),
  `item_count`, `payload`. Deterministic marshaling → stable digests.
  Specs: `migration-evidence-snapshot.md`, `migration-evidence-emitter.md`.
- Output today: **stdout JSON only** — no package envelope, no
  signature, no destination handling, no retention, no discovery
  mechanism, no daemon integration. Credentials via env, read-only,
  least-privilege (EMT-R003).
- Boundary: Analyzer REJECTS `kind: "migration-evidence"` before content
  parsing (MES boundary tests); observation snapshots never gain the
  migration fields.
- Migrator side (verified in the Migrator repo): `internal/inventory`
  parses the document, re-marshals canonically and verifies each area
  digest (`load.go:174-183`); `internal/ingest` maintains a consumed-
  evidence registry (`registry.json`) and an append-only hash-chained
  audit log (`audit.jsonl` + `audit.head`); inventory/docs/conversion
  pipelines consume the parsed areas and pin the snapshot digest in
  their reports. NOTE (doc drift to fix downstream): Migrator's
  `docs/product` still describes the Signals collectors as "planned" —
  they are shipped in Signals.

## Rules (the decision)

- **DES-R001 (option B over the shared envelope — one document model,
  two packages):** documentation/migration evidence is a DISTINCT
  package with its own lifecycle, produced by the same connectivity,
  engine-adapter, security and export infrastructure. The document
  model stays the existing shared `signals-snapshot.v1` envelope with
  `kind: "migration-evidence"` and independently versioned area schemas
  (this is what already ships); the PACKAGE for 2.1 is a ZIP containing
  the migration-evidence document plus `manifest.json`/`manifest.json.sig`
  produced by the SAME manifest/signing code path as observation
  exports. Rationale vs alternatives:
  - A (extend the observation snapshot package): rejected — couples
    Analyzer compatibility, retention and scheduling to documentation
    evidence; a pruning rule or single-snapshot collapse tuned for
    observation must never delete or reshape migration baselines; mode
    separation is a security boundary (see DES-R007).
  - C (new common container with separate profiles): already
    effectively exists at the document layer (`kind` discriminator +
    per-area versions); introducing a new outer container would change
    shipped formats for no consumer gain. Rejected as a separate work
    item; B inherits C's real benefit.
- **DES-R002 (destination and layout):** packages are written with the
  existing atomic write path to a `migration-evidence/` namespace under
  the configured destination (directory: `<export_dest>/migration-evidence/`;
  S3: `<prefix>/migration-evidence/`), filename
  `<instance>-<engine>-<target>-<RFC3339Nano>.migration-evidence.zip`.
  A partially written package can never be observed under its final
  name (temp + atomic rename / O_TMPFILE / S3 PutObject atomicity).
- **DES-R003 (no observation retention applies):** documentation
  packages are EXEMPT from `export_max_files`/`export_retention_days`
  pruning. Signals applies no automatic deletion to them by default; an
  explicit, separate retention knob may be added later (open decision
  OD-3). Signals' copy is a TRANSFER artifact, not the system of
  record.
- **DES-R004 (ownership):** Migrator imports each package, verifies the
  manifest signature and area digests, records it in its consumed-
  evidence registry + audit chain, and retains its own immutable copy
  inside the project workspace. The Migrator copy is authoritative for
  the project. Consequences: removing Signals does not strand a
  project (packages are self-describing; the signing public key is
  embedded in the manifest); a six-month project keeps its original
  baseline by digest while newer collections produce NEW immutable
  packages (comparison is Migrator-side); multiple Migrator projects
  import independent copies — no shared mutable state, retention or
  approval history between projects.
- **DES-R005 (lifecycle):** request (operator/Migrator-initiated,
  explicitly authorized — never scheduled) → validate target + mode +
  permissions → collect (read-only, least-privilege) → record scope,
  timestamps, source identities and the HONEST consistency guarantee
  (`consistency_point.mechanism`: `none` unless a stronger mechanism
  was actually established — a collection of definitions is NOT a
  transactionally consistent snapshot by default) → validate + package
  (deterministic payloads, area digests, manifest, signature) → write
  atomically to the destination → discover (filename convention +
  self-describing document; no new API required for 2.1) → Migrator
  imports + verifies → analysis/documentation/migration downstream →
  subsequent requests produce new immutable baselines. Failed or
  partial collections either produce NO package or a package whose area
  `status` fields record the failure (`insufficient-privileges`,
  `unavailable`, ...) — a failed collection never occupies a completed
  baseline's identity, and an incomplete write never bears the final
  filename.
- **DES-R006 (contract):** the versioned, engine-independent contract
  is the existing `signals-snapshot.v1` migration-evidence document:
  metadata (kind, schema_version, engine, engine_version, collected_at,
  collector_version/commit, run_mode, consistency_point, target
  identity) + per-area status/schema_version/digest/item_count/payload,
  with verbatim definitions, per-object source digests, dependency
  edges with reliability, privilege-limitation statuses, and graceful
  unknown-area/version handling on the consumer. Schema evolution is
  additive; new areas and new area versions never break existing
  consumers (unknown → recorded unusable, never fatal). Signals owns
  collection + packaging; Migrator owns interpretation, functional
  reconstruction, decisions, documentation, testing, migration.
  Insight/RAG are not Signals dependencies. No Migrator business
  concepts enter the Signals document model.
- **DES-R007 (security):** read-only, no superuser, customer-controlled
  infrastructure, air-gap compatible (filesystem destinations need no
  egress). Documentation collection requires EXPLICIT authorization and
  is operationally separate from observation scheduling. Because
  procedural source can contain sensitive logic and literals, the
  `migration-evidence/` namespace is a SEPARATE access-control surface:
  it must be permissioned independently of the observation exchange
  (own directory with its own group/ACL on shared storage; own prefix
  policy on S3), so an audience with access to operational metrics does
  not silently gain access to source code. Packages carry integrity
  (manifest + Ed25519); encryption at rest is the destination's
  responsibility (S3 SSE enforced; filesystem per customer policy —
  documented, not reinvented). Credentials/secrets are never collected;
  engine-stored credentials in definitions (e.g. db-link secrets) are
  redacted at collection per the area specs. Every collection is
  auditable (Signals log/audit events; Migrator's hash-chained import
  audit).

## Invariants

- **INV-DES-01:** observation behavior, formats and Analyzer
  consumption are byte-compatible with 2.0 — the documentation mode is
  purely additive.
- **INV-DES-02:** a package readable under its final name is complete
  and integrity-verifiable; partial state is never discoverable.
- **INV-DES-03:** imported baselines are immutable; re-collection
  creates a new package, never mutates an existing one.

## Open decisions (qualification required before ACTIVE)

- **OD-1:** 2.1 trigger surface — keep the standalone `*-collect` CLIs
  as the authorized entry point, or add a daemon API verb with its own
  authorization scope. (CLIs suffice for the storage decision; the
  trigger decision is separate.)
- **OD-2:** per-engine consistency-point mechanisms stronger than
  `none` (e.g. isolated-clone collection) — qualification evidence per
  engine before any stronger claim is recorded.
- **OD-3:** an explicit documentation-evidence retention knob and
  secure-cleanup procedure for the Signals-side transfer copies.
- **OD-4:** incremental collection / change detection (per-object
  digests make diffing possible downstream; whether Signals itself ever
  emits deltas is unresolved — baselines-only is the 2.1 position).
- **OD-5:** producer/consumer conformance fixtures shared with Migrator
  (its `ase-migration-evidence-*.json` fixtures) promoted to a
  cross-repo qualification gate.

## Traceability

Cross-references: `specifications/migration-evidence-snapshot.md`,
`specifications/migration-evidence-emitter.md`, `docs/architecture.md`
(collection modes section), Migrator `docs/architecture/
evidence-and-artifacts.md` (authoritative for Migrator-side artifact
layout — not duplicated here). Tests: none yet (DRAFT; implementation
ships with its own STDD increments).
