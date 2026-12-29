# PostgreSQL Collation and Locale Evidence Collector — Increment 1

## Status

ACTIVE

## Issue

Elevarq/Signals#1129 (child of epic #1128). Defines and first-implements
the `collation-locale.v1` area, emitted by the one-off `pg-collect`
document (delivery decision on #1128: the document routes to Migrator,
never Analyzer). Facts-only boundary: Signals records what IS; the
N->M upgrade evaluation lives downstream.

## Purpose

Collation-version drift is the classic silent-index-corruption pitfall
of PostgreSQL upgrades and OS moves. This area records the database's
locale posture, the collations in use with their recorded versions, and
the objects depending on them — the REINDEX-decision inputs. All
sources verified live against PostgreSQL 18.6 (probe evidence on issue
#1129, 2026-12-29; datcollversion 2.41 on the dev target).

## Scope

In scope (increment 1), for the connected database:

- Database locale posture: `datcollate`, `datctype`, the provider
  (libc/icu/builtin from `datlocprovider`), the ICU locale where the
  provider is ICU, and `datcollversion` — recorded verbatim; absent
  catalog columns on older majors are honestly absent, never fabricated
  (version-gated reads).
- Collations with a RECORDED version: every `pg_collation` row whose
  `collversion` is not null (name, provider, collversion). Collations
  without a recorded version are counted, not enumerated (the unversioned
  bulk is noise; the count keeps the completeness honest).
- Collation-dependent indexes via `pg_depend` -> `pg_class` ->
  `pg_collation` (index name, collation name, recorded collversion) —
  the direct REINDEX-on-upgrade input. Non-default collation
  dependencies only (every text column depends on the default; the
  database posture above carries that).

Out of scope (later increments): constraint/partition-bound
dependencies, per-column collation enumeration, cross-database sweeps
(pg-collect is per-database by its DSN).

## Behaviors

### B1 — Database locale posture verbatim

Given the connected database, When collected, Then the area carries the
posture facts verbatim with the provider decoded (libc/icu/builtin) and
`datcollversion` present exactly when the catalog carries it.

### B2 — Versioned collations enumerated, unversioned counted

Given `pg_collation`, When collected, Then rows with a recorded
`collversion` appear (name, provider, version), deterministically
ordered, and the count of unversioned collations is recorded.

### B3 — Collation-dependent indexes

Given an index depending on a non-default collation, When collected,
Then it appears with the collation name and its recorded version; a
database without such indexes carries an empty list (establishable).

## Interfaces

- `internal/postgres`: `CollectCollation(ctx, Config)
  (*migrationsnapshot.CollationArea, error)`.
- `internal/migrationsnapshot`: `CollationArea`, schema
  `collation-locale.v1`, `MarshalDeterministic`, `ItemCount`
  (= dependent-index entries).
- `cmd/pg-collect` emits the area alongside the existing three.

## Invariants

- INV-PCC-01: verbatim values; no normalization, no fabrication for
  absent catalog columns.
- INV-PCC-02: identical catalog state yields byte-identical payloads.
- INV-PCC-03: read-only.

## Failure conditions

Config/connect sentinels are inherited from the structural collector
and already tested there (TestPG_ConfigSentinels,
TestLive_PGConnectFailure).

| Trigger | Response |
|---|---|
| pg_database posture unreadable | Area `unavailable` with the error (posture is the identity-critical core). Untested defensive path: no live fixture can produce it — the PG catalogs are world-readable |
| pg_collation / pg_depend unreadable | Area `unavailable` with the error; no partial fabrication. Untested defensive path, same reason |
