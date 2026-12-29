# Oracle Operational Surface Collector — Increment 1

## Status

ACTIVE

## Issue

Elevarq/Signals#1083 (child of epic #1076). The Oracle producer of the
shared `operational-surface.v1` area (ASE #1091): the operational
surface a migration must re-home. SUPERSET territory by the parity
matrix — the pinned backend reads neither scheduler jobs nor db links
(verified absent from its extraction); Signals collects them so nothing
is discovered for the first time at cutover. Sources verified live
(probe evidence on issue #1083, 2026-12-29). Fixtures:
scripts/dev/oracle-fixture-operational.sql under the ceremony grants in
scripts/dev/oracle-fixture-config.sql (create job, create database
link).

## Scope

In scope (increment 1), per requested schema:

- Scheduler jobs from `ALL_SCHEDULER_JOBS`: name, job type, enabled
  state, repeat interval, and the VERBATIM job action (operator code —
  the thing being re-homed; same verbatim discipline as triggers).
  Additive `jobs.jobs` list on the shared scope; the ASE side keeps its
  presence-only shape.
- DB links from `ALL_DB_LINKS` as remote-server entries: link name,
  connected user, target host. The dictionary view never exposes
  passwords; the payload is credential-needle-tested like the ASE side
  (INV-AOP-01 applies).

Out of scope (with reasons): AQ queues/queue tables (not a pinned-
backend read; no AQ fixture on the dev PDB — a later increment with a
dbms_aqadm fixture), job run history, credential/wallet material of any
kind.

## Behaviors

### B1 — Scheduler jobs verbatim

Given `ALL_SCHEDULER_JOBS` rows for the schema, When collected, Then
each job appears with name, type, enabled flag, repeat interval and
verbatim action, deterministically ordered; a schema without jobs
carries an empty jobs list with the scope collected (absence of jobs IS
establishable here, unlike the ASE component-presence case).

### B2 — DB links, credential-free

Given `ALL_DB_LINKS` rows, When collected, Then each appears as a
remote-server entry: name = link name, net_name = target host, user =
the link's connected username (its own additive field). No password
material anywhere — the dictionary view never exposes it, and the
marshaled payload is needle-tested (including the fixture password).

## Interfaces

- `internal/oracle`: `CollectOperational(ctx, Config)
  (*migrationsnapshot.OperationalArea, error)`.
- Contract (additive): `JobsScope` gains `jobs []ScheduledJob`;
  `RemoteServer` gains `user` (string, omitempty). ASE bytes untouched.
- `cmd/oracle-collect` emits the area as the seventh area.

## Invariants

- INV-OOP-01: no credential material ever (needle scan in the test).
- INV-OOP-02: identical state yields byte-identical payloads.
- INV-OOP-03: read-only.

## Failure conditions

| Trigger | Response |
|---|---|
| ALL_SCHEDULER_JOBS unreadable | Jobs scope `unavailable` with the error |
| ALL_DB_LINKS unreadable | Area `unavailable` with the error |
| Schema absent / Oracle-maintained | Scope classified as in the structural collector |
