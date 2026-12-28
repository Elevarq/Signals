# Sybase ASE Workload and Usage Evidence Collector — Increment 1

## Status

ACTIVE

## Issue

Elevarq/Signals#1089 (child of epic #1084). Defines and first-implements
the `workload-usage.v1` contract area. Collection is capability-gated
per umbrella decision 4: the MDA monitoring tables only carry evidence
when the server's monitoring options are enabled, and the enablement
state under which evidence was gathered is itself part of the evidence.

## Purpose

Distinguish actively used, rarely used, and unused objects so Migrator
can prioritize objects, derive test scenarios, and find dead code. All
monitoring facts verified live against ASE 16.0 SP02 (probe evidence on
issue #1089, 2026-12-28): the server itself names the required options
in Msg 12052.

## Scope

In scope (increment 1):

- Monitoring capability state, ALWAYS recorded: the run values of
  `enable monitoring`, `per object statistics active`, and
  `object lockwait timing` (the exact option set the server names when
  refusing `monOpenObjectActivity`).
- Per-object usage evidence from `master..monOpenObjectActivity` for the
  requested databases, one row per (object, index): logical reads,
  physical reads, operations, used count, rows inserted — collected ONLY
  when all three options are enabled.
- When any required option is off, the area is `unavailable` and its
  detail names the missing options verbatim; the mon tables are never
  queried blind. The capability state is still recorded.
- `mon_role` denial on the mon-table read classifies the area
  `insufficient-privileges` with the server message.

Out of scope (later increments): statement/procedure activity and SQL
text (data-embedding risk — needs the redaction pass, umbrella decision
2), procedure cache and query reuse, connection/application profile,
peak/average throughput indicators.

## Behaviors

### B1 — Capability state always recorded

Given any reachable server, When collected, Then the area carries the
three monitoring option run values regardless of whether usage evidence
could be collected.

### B2 — Usage evidence under full capability

Given all three options enabled and `mon_role` held, When collected,
Then each requested database scope carries its `monOpenObjectActivity`
rows (object, owner-independent object name as the MDA table reports
it, index id, logical/physical reads, operations, used count, rows
inserted), deterministically ordered. Counters are point-in-time MDA
values — volatile by nature; determinism applies to shape and ordering,
never to counter values.

### B3 — Capability gap is honest and named

Given any required option disabled, When collected, Then the area is
`unavailable`, its detail names the missing option(s) verbatim, the
capability state is recorded, and no mon table is queried.

## Interfaces

- `internal/sybase` (tag `ase_freetds`):
  `CollectWorkload(ctx, Config) (*migrationsnapshot.WorkloadArea, error)`.
- `internal/migrationsnapshot`: `WorkloadArea`, schema
  `workload-usage.v1`, `MarshalDeterministic`, `ItemCount` (= usage rows
  across scopes).
- `cmd/ase-collect` emits the area alongside the existing four.

## Invariants

- INV-AWC-01: capability state is recorded on every outcome.
- INV-AWC-02: mon tables are never queried when the capability gate
  fails (no blind errors, no partial fabrication).
- INV-AWC-03: read-only; the collector never changes a configuration
  option.

## Failure conditions

| Trigger | Response |
|---|---|
| Any required option off | Area `unavailable`, options named, capability recorded (B3) |
| mon_role denied | Area `insufficient-privileges` with server message |
| Config read failure | Area `unavailable` with the error |
