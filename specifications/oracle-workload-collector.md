# Oracle Workload and Usage Evidence Collector — Increment 1

## Status

ACTIVE

## Issue

Elevarq/Signals#1081 (child of epic #1076). The Oracle producer of the
shared `workload-usage.v1` area (ASE #1089). All sources verified live
against Oracle Free FREEPDB1 (probe evidence on issue #1081,
2026-12-28). Conservative and license-free by design.

## Licensing boundary (the load-bearing decision)

`V$ACTIVE_SESSION_HISTORY` and the `DBA_HIST_*` family require the
Diagnostics Pack license; querying them on a customer system asserts
that license. This increment NEVER touches them — even when
`control_management_pack_access` permits — because the assertion
belongs to the operator, not the collector. An operator
license-assertion knob that unlocks ASH/AWR evidence is a LATER
increment with its own specification round. SQL text
(`V$SQL.sql_text`) is deferred for the same redaction reason as the
ASE statement-text increment (literals can embed customer data).

## Scope

In scope (increment 1), per requested schema:

- The licensing capability state, ALWAYS recorded:
  `control_management_pack_access` from `v$parameter` (grant-gated by
  the #1080 ceremony; unreadable -> recorded gap in the area detail,
  the license-free collection proceeds).
- Object usage from `ALL_TAB_MODIFICATIONS` (license-free): per-table
  DML counts since the last statistics gathering — inserts, updates,
  deletes, truncated flag, modification timestamp. The counts are
  flushed by the engine on its own schedule; the collector NEVER calls
  the privileged `dbms_stats.flush_database_monitoring_info`
  (live-verified ORA-20000; read-only invariant). Counters are
  volatile point-in-time facts; determinism covers shape and ordering
  only.

## Behaviors

### B1 — Capability state always recorded

Given any reachable service, When collected, Then the area carries the
`control_management_pack_access` value (or the named gap when the
grant is absent) regardless of the usage outcome.

### B2 — License-free usage evidence

Given a collectable schema, When collected, Then its scope carries one
entry per ALL_TAB_MODIFICATIONS row (table, inserts, updates, deletes,
truncated, since-timestamp), canonically ordered. A table with no
modifications row simply has no entry (the engine only tracks modified
tables — absence means no tracked DML, not an error).

### B3 — The licensing boundary holds

The collector contains no reference to V$ACTIVE_SESSION_HISTORY,
DBA_HIST or V$SQL text. (Enforced by a source-level test so a later
edit cannot silently cross the boundary.)

## Interfaces

- `internal/oracle`: `CollectWorkload(ctx, Config)
  (*migrationsnapshot.WorkloadArea, error)`.
- Contract (additive): `UsageEntry` gains `rows_updated`,
  `rows_deleted`, `truncated`, `since` (the ASE fields untouched).
- `cmd/oracle-collect` emits the area as the sixth area.

## Invariants

- INV-OWC-01: read-only — no flush, no stats gathering, ever.
- INV-OWC-02: no licensed view is queried this increment (B3).
- INV-OWC-03: no SQL text, no customer values.

## Failure conditions

| Trigger | Response |
|---|---|
| pack parameter unreadable | Area detail names the gap; collection proceeds (B1) |
| ALL_TAB_MODIFICATIONS unreadable | Scope `unavailable` with the error |
| Schema absent / Oracle-maintained | Scope classified as in the structural collector |
