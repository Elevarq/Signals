# PostgreSQL Extension Inventory Collector — Increment 1

## Status

ACTIVE

## Issue

Elevarq/Signals#1130 (child of epic #1128). Defines and first-implements
the `extension-inventory.v1` area in the one-off `pg-collect` document.
Facts-only boundary (#1128): availability on any TARGET major or managed
service is evaluated downstream (the managed-PG epics #860/#857/#853
consume this same evidence).

## Scope

In scope (increment 1), for the connected database — all sources
verified live against PostgreSQL 18.6 (probe evidence on issue #1130,
2026-12-29):

- Installed extensions from `pg_extension` (+ namespace join): name,
  installed version, schema, relocatable flag.
- The available-vs-installed pair from `pg_available_extensions` for
  installed extensions (upgrade headroom visible on the source).
- Inter-extension dependencies: requires-edges from `pg_depend`
  (deptype 'n', extension -> extension).

Out of scope (later increments): extension config tables (extconfig
dump policies), per-object extension membership, scripts/control-file
contents.

## Behaviors

### B1 — Installed extensions verbatim

Given `pg_extension`, When collected, Then each installed extension
appears with name, version, schema and relocatable flag,
deterministically ordered.

### B2 — Available-vs-installed pair

Given `pg_available_extensions`, When collected, Then each installed
extension carries its default (available) version alongside the
installed one; a missing catalog row leaves the field absent, never
fabricated.

### B3 — Requires-edges

Given extension dependencies in `pg_depend`, When collected, Then each
requires-edge appears (extension, requires), deterministically ordered;
no dependencies yields an empty list (establishable).

## Interfaces

- `internal/postgres`: `CollectExtensions(ctx, Config)
  (*migrationsnapshot.ExtensionArea, error)`.
- `internal/migrationsnapshot`: `ExtensionArea`, schema
  `extension-inventory.v1`, `MarshalDeterministic`, `ItemCount`
  (= installed extensions).
- `cmd/pg-collect` emits the area alongside the existing areas.

## Invariants

- INV-PEC-01: verbatim values; absent facts absent, never fabricated.
- INV-PEC-02: identical catalog state yields byte-identical payloads.
- INV-PEC-03: read-only.

## Failure conditions

Config/connect sentinels inherited from the structural collector
(tested there). Catalog-unreadable rows are untested defensive paths
(world-readable catalogs; same posture as #1129):

| Trigger | Response |
|---|---|
| pg_extension unreadable | Area `unavailable` with the error |
| pg_available_extensions / pg_depend unreadable | Area `unavailable` with the error; no partial fabrication |
