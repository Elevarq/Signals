# PostgreSQL Upgrade-Blocker Facts Collector — Increment 1

## Status

ACTIVE

## Issue

Elevarq/Signals#1132 (child of epic #1128). Defines and first-implements
the `upgrade-blockers.v1` area in the one-off `pg-collect` document: the
catalog FACTS that `pg_upgrade --check` and the per-major release-note
breaks reason about. Facts only (#1128): the evaluation against any
target major is downstream. All sources verified live against
PostgreSQL 18.6 (probe evidence on issue #1132, 2026-12-29); fixtures:
scripts/dev/pg-fixture-blockers.sql.

## Scope

In scope (increment 1), for the connected database/cluster:

- Prepared transactions: count plus enumerated gid/owner/database when
  present (`pg_prepared_xacts`) — zero is an honest, establishable
  state (B1).
- Tablespaces with locations (`pg_tablespace` +
  `pg_tablespace_location`); the built-ins carry empty locations (B2).
- reg*-typed user columns (`pg_attribute` over user relations, the
  non-upgradable reg family) — table, column, type name (B3).
- Large-object count (`pg_largeobject_metadata`) (B4).
- The public-schema ACL verbatim (`pg_namespace.nspacl`) — the PG15
  CREATE-revocation evidence (B5).
- Event triggers (name, event, function) (B6).
- Materialized views with populated state (B7).

Out of scope (later increments): WITH-OIDS legacy detection (pre-12
sources), sql_identifier/unknown-type columns, checksum state,
pg_upgrade-specific library checks.

## Behaviors

### B1 — Prepared transactions honest

Given pg_prepared_xacts, When collected, Then the count and any
enumerated entries appear; zero with an empty list is the normal state.

### B2 — Tablespaces verbatim

Given pg_tablespace, Then every tablespace appears with its location
(empty for the built-ins), canonically ordered.

### B3 — reg*-typed user columns

Given a user table column of a reg* type, Then it appears with table,
column and type name; none yields an empty list.

### B4 — Large objects counted

Given pg_largeobject_metadata, Then the count appears (contents never).

### B5 — Public ACL verbatim

Given pg_namespace public, Then its ACL string appears verbatim.

### B6 — Event triggers

Given pg_event_trigger, Then each appears with name, event and function.

### B7 — Matviews with populated state

Given materialized views, Then each appears with its populated flag.

## Interfaces

- `internal/postgres`: `CollectUpgradeBlockers(ctx, Config)
  (*migrationsnapshot.BlockerArea, error)`.
- `internal/migrationsnapshot`: `BlockerArea`, schema
  `upgrade-blockers.v1`, `MarshalDeterministic`, `ItemCount`
  (= reg columns + event triggers + matviews + prepared entries).
- `cmd/pg-collect` emits the area alongside the existing areas.

## Invariants

- INV-PBC-01: counts and names only — never large-object contents or
  row data.
- INV-PBC-02: identical state yields byte-identical payloads.
- INV-PBC-03: read-only.

## Failure conditions

Config/connect sentinels inherited from the structural collector
(tested there). All sources are world-readable or superuser-readable on
the collection login; catalog-unreadable rows are untested defensive
paths (same posture as #1129/#1131):

| Trigger | Response |
|---|---|
| Any catalog source unreadable | Area `unavailable` with the error; no partial fabrication |
