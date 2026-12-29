# Oracle Data Profile Collector — Increment 1

## Status

ACTIVE

## Issue

Elevarq/Signals#1082 (child of epic #1076). The Oracle producer of the
shared `data-profile.v1` area (ASE #1090). No customer rows leave the
source. All sources verified live against Oracle Free FREEPDB1 (probe
evidence on issue #1082, 2026-12-28).

## Scope

In scope (increment 1), per requested schema:

- Exact `count(*)` row counts per table — the one exact source. A
  SELECT-grant denial classifies the scope `insufficient-privileges`.
- Optimizer statistics VERBATIM as distinct, clearly-labeled facts:
  `num_rows`, `blocks`, `avg_row_len`, `last_analyzed` from
  `ALL_TABLES` — statistics-based, nullable (live-verified: a
  never-analyzed table carries NULLs), and NEVER conflated with the
  exact counts. Staleness is visible through `last_analyzed`.
- Segment bytes: `DBA_SEGMENTS` under the documented grant (ceremony:
  scripts/dev/oracle-fixture-config.sql; #1077 parity completion closed
  the original own-schema deferral), falling back to `USER_SEGMENTS`
  for the connected schema when the grant is absent — the fallback is
  named in the scope detail, never silent.
- Keyless flag: no P/U constraint (`ALL_CONSTRAINTS`) and no unique
  index (`ALL_INDEXES`) — the reconciliation-strategy signal.

Out of scope (later increments): partition-level counts, column
histograms, LOB distribution, normalized checksums, DBA_SEGMENTS
cross-schema sizes.

## Behaviors

### B1 — Exact counts and verbatim statistics are distinct facts

Given a collectable table, When collected, Then its entry carries the
exact `count(*)` row count AND, separately, the nullable
statistics-based facts (`stat_num_rows`, `stat_blocks`,
`avg_row_length`, `last_analyzed`) — a never-analyzed table carries the
exact count with absent statistics.

### B2 — Own-schema segment bytes

Given the requested schema equals the connected user, Then entries
carry `size_bytes` from USER_SEGMENTS; for other schemas the field is
absent by design this increment.

### B3 — Keyless flag

Given a table with neither a P/U constraint nor any unique index, Then
`keyless: true`; otherwise no flag.

## Interfaces

- `internal/oracle`: `CollectDataProfile(ctx, Config)
  (*migrationsnapshot.DataProfileArea, error)`.
- Contract (additive): `TableProfile` gains `stat_num_rows`,
  `stat_blocks` and `last_analyzed` (nullable statistics facts; the ASE
  int fields are untouched).
- `cmd/oracle-collect` emits the area as the fifth area.

## Invariants

- INV-ODP-01: no customer values — counts, sizes, flags, dates only.
- INV-ODP-02: statistics facts are never presented as exact counts.
- INV-ODP-03: read-only; statistics are never gathered/refreshed by the
  collector.

## Failure conditions

| Trigger | Response |
|---|---|
| Schema absent / Oracle-maintained | Scope classified as in the structural collector |
| SELECT denied on a table (count) | Scope `insufficient-privileges` with the ORA error (untested this increment: the dev PDB has no partially-granted login; acceptance follows with a lowpriv-login fixture increment) |
| Statistics query failure | Scope `unavailable` with the error; no partial list (untested defensive path) |
