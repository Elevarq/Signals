# PostgreSQL Replication Posture Collector — Increment 1

## Status

ACTIVE

## Issue

Elevarq/Signals#1133 (last child of epic #1128). Defines and
first-implements the `replication-posture.v1` area in the one-off
`pg-collect` document: the inputs for choosing pg_upgrade (link/copy)
vs dump/restore vs logical replication, and for knowing what must be
rebuilt. Facts only (#1128); the method decision is downstream. All
sources verified live against PostgreSQL 18.6 (probe evidence on issue
#1133, 2026-12-29).

## Scope

In scope (increment 1):

- The replication GUC family verbatim: wal_level,
  max_replication_slots, max_wal_senders, synchronous_standby_names
  (B1). A publication existing under wal_level=replica is exactly the
  kind of mismatch the downstream evaluation needs — both facts are
  recorded, neither is judged here.
- Replication slots (`pg_replication_slots`: name, plugin, type,
  active) (B2).
- Publications (`pg_publication`: name, alltables) and subscriptions
  (`pg_subscription`: name, enabled) (B3).
- Physical standby count from `pg_stat_replication` (point-in-time)
  (B4).
- Method-choice size inputs: database size and the top relations by
  total size (bounded list, size facts only) (B5).

Out of scope (later increments): per-slot lag/LSN detail, origin
tracking, interval sampling, cross-database sweeps.

## Behaviors

### B1 — Replication GUCs verbatim

Given the cluster, When collected, Then the four GUCs appear verbatim.

### B2 — Slots

Given pg_replication_slots, Then each slot appears (name, plugin, type,
active); none yields an empty list (establishable).

### B3 — Publications and subscriptions

Given pg_publication/pg_subscription, Then each appears (name,
alltables / name, enabled), deterministically ordered.

### B4 — Standby count

Given pg_stat_replication, Then the point-in-time standby count
appears (volatile fact; determinism covers shape only).

### B5 — Size inputs

Given the database, Then its size in bytes and the top-10 user
relations by total size appear (names and bytes only).

## Interfaces

- `internal/postgres`: `CollectReplication(ctx, Config)
  (*migrationsnapshot.ReplicationArea, error)`.
- `internal/migrationsnapshot`: `ReplicationArea`, schema
  `replication-posture.v1`, `MarshalDeterministic`, `ItemCount`
  (= slots + publications + subscriptions).
- `cmd/pg-collect` emits the area alongside the existing areas.

## Invariants

- INV-PRC-01: facts verbatim; no method judgment.
- INV-PRC-02: identical state yields byte-identical payloads
  (volatile counts excepted in value, never in shape).
- INV-PRC-03: read-only.

## Failure conditions

Config/connect sentinels inherited from the structural collector
(tested there); catalog-unreadable rows are untested defensive paths
(same posture as #1129/#1131/#1132):

| Trigger | Response |
|---|---|
| Any catalog source unreadable | Area `unavailable` with the error; no partial fabrication |
