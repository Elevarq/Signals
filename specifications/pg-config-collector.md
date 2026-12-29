# PostgreSQL Configuration Surface Collector — Increment 1

## Status

ACTIVE

## Issue

Elevarq/Signals#1131 (child of epic #1128). Defines and first-implements
the `config-surface.v1` area in the one-off `pg-collect` document.
Facts-only boundary (#1128): the removed/renamed/default-changed
evaluation against any target major is downstream. All sources verified
live against PostgreSQL 18.6 (probe evidence on issue #1131,
2026-12-29).

## Scope

In scope (increment 1), for the connected cluster/database:

- Non-default settings, verbatim: `pg_settings` rows whose `source` is
  neither `default` nor `override` — name, setting, unit, source,
  boot_val, pending_restart (B1).
- File attribution for file-sourced settings: `pg_file_settings`
  (sourcefile, sourceline, applied) where readable; a permission denial
  is a NAMED gap while the rest stands (B2).
- Per-database / per-role overrides: `pg_db_role_setting` with database
  and role names resolved (0 = all), setconfig verbatim (B3).
- `shared_preload_libraries` ALWAYS recorded, even when default-empty —
  semantics-critical for extension/preload planning (B4).

Out of scope (later increments): full pg_settings dumps, pg_hba
enumeration (the #1125-adjacent auth posture work owns hba), GUC
history.

## Behaviors

### B1 — Non-default settings verbatim

Given a setting changed from its default, When collected, Then it
appears with its source attribution and pending_restart flag; default
settings do not appear (the snapshot never dumps the whole surface).

### B2 — File attribution with named gaps

Given a file-sourced setting and a readable pg_file_settings, When
collected, Then the setting carries sourcefile:line and the applied
flag; an unreadable pg_file_settings is a named gap in the area detail
while B1/B3/B4 stand.

### B3 — Per-database/per-role overrides resolved

Given pg_db_role_setting rows, When collected, Then each appears with
database name (or "" for all), role name (or "" for all) and the
verbatim setconfig entries.

### B4 — Preload libraries always recorded

Given any cluster, When collected, Then shared_preload_libraries
appears with its value (possibly empty) and source.

## Interfaces

- `internal/postgres`: `CollectConfigSurface(ctx, Config)
  (*migrationsnapshot.ConfigSurfaceArea, error)`.
- `internal/migrationsnapshot`: `ConfigSurfaceArea`, schema
  `config-surface.v1`, `MarshalDeterministic`, `ItemCount`
  (= non-default settings).
- `cmd/pg-collect` emits the area alongside the existing areas.

## Invariants

- INV-PCS-01: names and values verbatim; never interpreted.
- INV-PCS-02: identical state yields byte-identical payloads.
- INV-PCS-03: read-only.

## Failure conditions

Config/connect sentinels inherited from the structural collector
(tested there).

| Trigger | Response |
|---|---|
| pg_settings unreadable | Area `unavailable` with the error. Untested defensive path (world-readable) |
| pg_file_settings denied | NAMED gap in the area detail; the rest stands (B2; seam-tested) |
| pg_db_role_setting unreadable | Area `unavailable` with the error. Untested defensive path (world-readable) |
