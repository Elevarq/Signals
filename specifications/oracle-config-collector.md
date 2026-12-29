# Oracle Configuration and Environment Collector — Increment 1

## Status

ACTIVE

## Issue

Elevarq/Signals#1080 (child of epic #1076). First-implements the
`configuration-environment.v1` area for Oracle (contract area shared
with ASE #1088). All sources verified live against Oracle Free 23ai
FREEPDB1 (probe evidence on issue #1080, 2026-12-28).

## Purpose

The environment facts that determine migration feasibility and
PostgreSQL target configuration: which character-set/collation
conversions the target must plan for, and the semantics-affecting
server state. NLS facts change the meaning of every other collected
object (epic decision: snapshot identity).

## Scope

In scope (increment 1):

- Server identity: the verbatim `v$version` banner, and
  `v$database`/`v$instance` facts (dbid, database name, database role,
  platform, edition, full version). These views are SYS-owned and
  REQUIRE documented grants to the collection user
  (`grant select on sys.v_$database / v_$instance / v_$parameter` —
  live-verified: ORA-00942 without them, SYSTEM cannot grant them, the
  grant ceremony runs AS SYSDBA; committed as
  scripts/dev/oracle-fixture-config.sql). A missing grant is a
  classified gap naming the ORA error — never a silent skip, never a
  collection failure for the readable remainder (B1).
- The FULL `nls_database_parameters` set, verbatim name/value (B2).
- Case sensitivity, tri-state (B3): derived ONLY from NLS_SORT/NLS_COMP
  — `BINARY` sort is case-sensitive; a sort ending `_CI` or `_AI` is
  case-insensitive; anything else leaves the field absent (never
  guessed).
- Allow-listed `v$parameter` run values: `compatible`,
  `optimizer_features_enable`, `max_string_size`, `db_block_size` (the
  block size also lands in the shared page_size field) (B4).

Out of scope (later increments): per-PDB option enumeration,
init-parameter full dumps, CDB$ROOT
traversal.

## Behaviors

### B1 — Server identity with documented grants

Given the documented grants, When collected, Then the area carries the
verbatim banner and the v$database/v$instance facts. Given a missing
grant, Then the affected facts are absent, the area's detail names the
ORA error, the area status stays `collected` when the NLS core (B2) is
readable — the NLS facts are the identity-critical part — and nothing
is fabricated.

### B2 — Full NLS set verbatim

Given `nls_database_parameters`, When collected, Then every parameter
appears verbatim as a text-valued entry. An unreadable NLS set
classifies the whole area `unavailable` (identity-critical).

### B3 — Tri-state case sensitivity

Given NLS_SORT `BINARY`, Then case_sensitive true; given a `_CI`/`_AI`
sort, Then false; anything else, absent.

### B4 — Allow-listed parameters

Given the allow-list, Then each readable parameter appears with its
text value; a missing grant on v$parameter follows B1's gap handling.

## Interfaces

- `internal/oracle`: `CollectConfiguration(ctx, Config)
  (*migrationsnapshot.ConfigArea, error)`.
- Contract (additive): `ConfigParameter` gains `text_value` for
  string-valued engines; the ASE int `value` is untouched.
- `cmd/oracle-collect` emits the area as the fourth area.

## Invariants

- INV-OCC-01: NLS values are verbatim; no normalization.
- INV-OCC-02: identical server state yields byte-identical payloads.
- INV-OCC-03: read-only; grants are operator ceremony, never collector
  action.

## Failure conditions

| Trigger | Response |
|---|---|
| NLS set unreadable | Area `unavailable` with the error (identity-critical) |
| v$ grant missing | Facts absent; detail names the ORA error; area stays collected (B1) |


## Increment 2 — datafile layout (#1077/#1098 parity)

### B5 — Datafiles as devices

Given `DBA_DATA_FILES` under the documented grant, When collected, Then
each datafile appears in the shared devices list (name = tablespace,
physical_name = file path, size_bytes); a missing grant is a named gap
in the area detail while the rest stands (same B1 semantics).
