# PostgreSQL Migration-Evidence Collector — Increment 1

## Status

DRAFT

## Issue

Elevarq/Signals#1105. Emits BOTH contract areas (structural-catalog and
procedural-source) — PostgreSQL's dictionary makes the pair one increment.
Dev fixture: `scripts/dev/pg-fixture.sql` (schema `elevarq_fixture`).
Serves the engine-agnostic documentation-and-tests product
(Elevarq/Migrator#142) and the post-migration PostgreSQL artifacts.

## Purpose

Collect structural and procedural evidence from a live PostgreSQL database
through pgx (pure Go, default build): schema scopes, tables with
constraints and indexes, views, columns with full fidelity, routines and
triggers with verbatim definitions, and the dependency edges PostgreSQL
records.

## Scope

In scope (increment 1), per requested schema:

- Tables from `pg_class` (relkind `r` ordinary -> `heap`, `p` ->
  `partitioned`, `f` -> `foreign`); TOAST/system relations never appear.
- Columns from `pg_attribute`: `format_type` verbatim type text, NOT NULL,
  defaults via `pg_get_expr` verbatim, identity (`attidentity`), generated
  columns (`attgenerated`) as `virtual` with the generation expression in
  `default_expression` (contract note #1077).
- Constraints from `pg_constraint`: primary key, unique (as unique indexes),
  foreign keys with referenced table/columns and on-delete action ignored in
  v1 shape (contract has no action field), checks with
  `pg_get_constraintdef` verbatim expression.
- Indexes from `pg_index`: name, uniqueness, column names for plain column
  indexes; an expression index appears with its resolvable columns only
  (expression text is a later contract increment) — never dropped.
- Views with `pg_get_viewdef` verbatim definitions and digests.
- Routines from `pg_proc` (prokind `f` function, `p` procedure; aggregates
  and window functions excluded): `pg_get_functiondef` verbatim source.
- Triggers from `pg_trigger` (non-internal): verbatim
  `pg_get_triggerdef`, table binding, lowercase sorted events from
  `tgtype`.
- Dependency edges PostgreSQL actually records, reliability `declared`:
  view -> relation edges via the rewrite system, and SQL-standard-body
  function -> relation edges. PL/pgSQL bodies carry no recorded
  dependencies — that absence is documented behavior here; name-resolution
  scanning is a later increment, mirroring the ASE/Oracle posture.
- System schemas (`pg_catalog`, `information_schema`, `pg_toast%`) are
  refused as scopes and recorded under `excluded_system_databases`;
  per-scope classification identical to the Oracle collector (absent ->
  `unavailable`, denied -> `insufficient-privileges`).
- Manifest facts: `server_version` and `server_encoding` (refuse when
  unreadable).
- `cmd/pg-collect` emits both areas in one document; password only via
  `SIGNALS_PG_PASSWORD` when flags are used, or a full DSN via
  `SIGNALS_PG_DSN`-style env in tests.

Out of scope: materialized views, partitioning bounds detail, sequences as
standalone objects, extensions inventory, grants/roles (security area),
event triggers, publications/subscriptions.

## Interfaces

- Go package `internal/postgres`:
  `Collect(cfg Config) (*migrationsnapshot.StructuralArea, *migrationsnapshot.ProceduralArea, Meta, error)`
  — one connection, both areas, shared scope classification. Sentinels
  `ErrConnect`, `ErrInvalidConfig`. `ParseDSN` for test wiring.
- Command `cmd/pg-collect`: flags `-host -port -dbname -user -schemas
  -engine-version`; password via `SIGNALS_PG_PASSWORD`.

## Invariants

- INV-PGC-01: identical catalog state yields byte-identical payloads.
- INV-PGC-02: every requested schema accounted exactly once across
  collected scopes, classified scopes, and system exclusions.
- INV-PGC-03: no customer row data is read — catalog and definition
  functions only.

## Failure conditions

Mirrors the Oracle collector's table (connect/config sentinels, per-scope
classification, encoding refusal).

## Constraints

Bind-parameterized catalog queries; deterministic ordering everywhere
(schemas, tables, columns by attnum, constraints/indexes/views/objects by
name). Pure Go (pgx), default `CGO_ENABLED=0` build.
