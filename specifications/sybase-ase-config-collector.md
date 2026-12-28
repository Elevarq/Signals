# Sybase ASE Configuration and Environment Collector — Increment 1

## Status

ACTIVE

## Issue

Elevarq/Signals#1088 (child of epic #1084). Defines and first-implements
the `configuration-environment.v1` contract area. Umbrella decision 6
makes the server charset and sort order part of the snapshot identity:
they change the meaning of every other collected object.

## Purpose

Collect the environment facts that determine migration feasibility and
PostgreSQL target configuration: which charset/sort-order conversions the
target must plan for, which semantics-affecting options each database
runs with, and the size envelope of the estate. Every catalog source in
this increment was verified against a live ASE 16.0 SP02 (probe evidence
on issue #1088, 2026-12-28).

## Scope

In scope (increment 1):

- Server identity: the verbatim `@@version` string (version, edition,
  EBF/SP level and platform are substrings of it — never re-parsed into
  separate fields this increment) and the server page size
  (`@@maxpagesize`).
- Default character set and sort order: `master..sysconfigures` config
  131 (charset) and config 123 (sort order id), each resolved through
  `master..syscharsets` to its name; the sort order additionally carries
  its verbatim catalog description and a derived tri-state case
  sensitivity (B2).
- Semantics-relevant server parameters: an allow-listed set read from
  `master..sysconfigures` names joined to `master..syscurconfigs` run
  values (B3). Unknown/other parameters are out of scope — the snapshot
  never dumps the whole configuration surface.
- Per-database options from `master..sysdatabases.status` bits, each
  live-verified by toggling: `select into` = bit 4, `trunc log on
  chkpt` = bit 8, `ddl in tran` = bit 512. Raw `status`/`status2` are
  preserved alongside the decoded booleans (B4).
- Database devices (`master..sysdevices` physical devices, status bit 2)
  and per-database allocated size from `master..sysusages` (`size` is in
  server pages; bytes = pages x `@@maxpagesize`, verified live: 1536
  pages x 16384 = exactly the 24 MB created) (B5).
- Extraction-path connectivity metadata: the collector records its own
  negotiated client protocol (driver name and TDS version from the
  collector's configuration — a client-side fact, stated as such).

Out of scope (later increments): per-column charset deviations, unicode
configuration details, per-object size statistics, interfaces-file
enumeration, holistic sp_configure dumps.

## Behaviors

### B1 — Server identity facts

Given a reachable server, When collected, Then the area carries the
verbatim `@@version` string and the integer `@@maxpagesize`, collected
unconditionally (umbrella decision 6).

### B2 — Charset and sort order with case sensitivity

Given the server defaults, When collected, Then the area carries the
charset name (config 131 via `syscharsets`), the sort order name and its
verbatim description (config 123 via `syscharsets`), and `case_sensitive`
derived ONLY from known sort-order name families: binary (`bin_*`) and
dictionary (`dict*`) orderings are case-sensitive; `nocase*` orderings
are case-insensitive; anything else leaves the field absent (tri-state;
never guessed).

### B3 — Allow-listed server parameters

Given the allow-list {`default character set id`, `default sortorder
id`, `identity burning set factor`, `page utilization percent`}, When
collected, Then each present parameter appears as name + run value from
`syscurconfigs`; a parameter absent from the catalog is simply absent
from the snapshot (not an error).

### B4 — Per-database options

Given each requested database, When collected, Then its sysdatabases row
yields decoded `select_into` (bit 4), `trunc_log_on_chkpt` (bit 8) and
`ddl_in_tran` (bit 512) plus the raw `status`/`status2` values, and its
allocated size in pages and bytes from `sysusages`.

### B5 — Devices

Given `master..sysdevices`, When collected, Then physical database
devices (status bit 2) appear with name, physical path and raw status.

## Interfaces

- `internal/sybase` (tag `ase_freetds`):
  `CollectConfiguration(ctx, Config) (*migrationsnapshot.ConfigArea, error)`.
- `internal/migrationsnapshot` (pure Go): `ConfigArea` with
  `MarshalDeterministic` and `ItemCount` (= number of database scopes),
  schema version `configuration-environment.v1`.
- `cmd/ase-collect` emits the area alongside the existing three.

## Invariants

- INV-ACC-01: identical catalog state yields byte-identical payloads.
- INV-ACC-02: decoded option booleans never replace the raw bits — both
  are carried (MES-R002 spirit).
- INV-ACC-03: read-only catalog access; the collector never toggles any
  option.
- INV-ACC-04: case sensitivity is tri-state; unknown sort orders carry
  no claim.

## Failure conditions

Per-scope classification identical to the other ASE collectors (absent
database -> unavailable; permission denial -> insufficient-privileges);
master-catalog read failure classifies the whole area, never a partial
fabrication.
