# Sybase ASE Data Profile Collector — Increment 1

## Status

ACTIVE

## Issue

Elevarq/Signals#1090 (child of epic #1084). Defines and first-implements
the `data-profile.v1` contract area. No customer rows leave the source
(umbrella decision 2): counts, sizes and flags only.

## Purpose

The data-shape evidence Migrator needs for transfer planning and
post-migration reconciliation: how many rows each table really has, how
big things are, and which tables lack a usable key. All sources verified
live against ASE 16.0 SP02 (probe evidence on issue #1090, 2026-12-28).

## Scope

In scope (increment 1), per requested database:

- Exact row counts per user table via `count(*)` — the one exact source
  (`row_count()`/`systabstats.rowcnt` are maintained estimates). The
  count is meaningful relative to the manifest's operator-declared
  consistency point; the full-scan cost on large tables is accepted and
  documented (transfer planning needs truth, not estimates).
- Size statistics per table: reserved/used/data pages via the
  `reserved_pages`/`used_pages`/`data_pages` builtins, plus average data
  row length from `systabstats.datarowsize` (data-layer row,
  `indid <= 1`).
- Keyless flag: a table with neither a declarative primary key
  (`sysindexes.status2` bit 2) nor any unique index (`status` bit 2) is
  flagged `keyless: true` — the signal that a reconciliation strategy
  must be chosen for it.

Out of scope (later increments): per-partition counts, column
statistics/histograms, LOB size distribution, column-level normalized
checksums (the datetime 1/300-second and case-insensitive-sort-order
normalization rules deserve their own specification round),
candidate-key analysis beyond the keyless flag.

## Behaviors

### B1 — Exact row counts

Given a collectable user table, When collected, Then its entry carries
the `count(*)` row count. Counts are exact as of collection time; their
cross-table consistency is whatever the operator-declared consistency
point provides (recorded in the manifest, not re-asserted here).

### B2 — Size statistics

Given a user table, When collected, Then its entry carries reserved,
used and data pages (builtins) and the average data-row length
(`systabstats.datarowsize`, data-layer row), each as reported — no
derived byte math beyond what the page size in the
configuration-environment area already enables.

### B3 — Keyless flag

Given a table with no declarative primary key and no unique index, When
collected, Then it carries `keyless: true`; any table with either
carries no flag (omitempty).

## Interfaces

- `internal/sybase` (tag `ase_freetds`):
  `CollectDataProfile(ctx, Config) (*migrationsnapshot.DataProfileArea, error)`.
- `internal/migrationsnapshot`: `DataProfileArea`, schema
  `data-profile.v1`, `MarshalDeterministic`, `ItemCount` (= table
  entries across scopes).
- `cmd/ase-collect` emits the area alongside the existing areas.

## Invariants

- INV-ADP-01: no customer row values, column values or boundary values
  appear anywhere in the area — counts, sizes and flags only.
- INV-ADP-02: identical catalog + data state yields byte-identical
  payloads.
- INV-ADP-03: read-only (`count(*)` scans but never locks beyond the
  engine's read semantics; no writes).

## Failure conditions

| Trigger | Response |
|---|---|
| Database not openable | Scope `insufficient-privileges` with server message |
| count/size query failure mid-scope | Scope `unavailable` with the error; no partial table list |

## Increment 2 — identity next value (#1098 parity)

The conversion backend seeds PostgreSQL sequences from
`SELECT next_identity('owner.table')` (verified from the pinned
credativ-pg-migrator source, connector line 5323; live-verified).

### B4 — Next identity for identity tables

Given a table with an identity column, When collected, Then its profile
carries `next_identity` (the engine's reported next value); tables
without an identity column carry no field (omitempty). A failed
next_identity read is covered by the existing failure row "count/size
query failure mid-scope" — the scope classifies `unavailable`, no
partial table list.
