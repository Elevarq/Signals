# Sybase ASE Operational Surface Collector — Increment 1

## Status

ACTIVE

## Issue

Elevarq/Signals#1091 (child of epic #1084). Defines and first-implements
the `operational-surface.v1` contract area: the operational surface
outside tables and code that a migration must re-home, so nothing is
discovered for the first time at cutover.

## Purpose

Enumerate remote-server dependencies and the Job Scheduler state. All
sources verified live against ASE 16.0 SP02 (probe evidence on issue
#1091, 2026-12-28); the dev server has no Job Scheduler, which makes
the absent-component path the live-tested one.

## Scope

In scope (increment 1):

- Remote servers from `master..sysservers`, verbatim: server name, net
  name, class (as reported, including null). Credentials are NEVER
  collected — `sysremotelogins` is not read at all (umbrella: no
  credential material in snapshots).
- Job Scheduler presence: whether the `sybmgmtdb` component database
  exists. When absent, the jobs scope is an honest `unavailable` naming
  the missing component — never an empty "no jobs" claim (absence of
  the component is not absence of jobs).

Out of scope (later increments, each with reason): the jobs/schedules/
history enumeration for installed Job Schedulers (needs a JS-installed
fixture); Replication Server/RepAgent and logtransfer markers plus
webservices/XML presence (no live-verifiable fixture on the dev
server; unverified catalog claims do not enter specifications);
server-level cross-database dependency grouping (derivable from the
structural and procedural collectors' references; candidate for the
#1098 parity work).

## Behaviors

### B1 — Remote servers verbatim

Given `master..sysservers` rows, When collected, Then each appears with
name, net name and class as reported, deterministically ordered, with
no credential material anywhere.

### B2 — Job Scheduler presence is honest

Given a server without `sybmgmtdb`, When collected, Then the jobs scope
is `unavailable` with a detail naming the absent Job Scheduler
component; Given a server with it, Then the jobs scope reflects the
component's presence (enumeration is the next increment and its scope
carries an explicit not-yet-collected classification until then).

## Interfaces

- `internal/sybase` (tag `ase_freetds`):
  `CollectOperational(ctx, Config) (*migrationsnapshot.OperationalArea, error)`.
- `internal/migrationsnapshot`: `OperationalArea`, schema
  `operational-surface.v1`, `MarshalDeterministic`, `ItemCount`
  (= remote-server entries).
- `cmd/ase-collect` emits the area alongside the existing areas.

## Invariants

- INV-AOP-01: no credential material, ever (sysremotelogins unread).
- INV-AOP-02: identical catalog state yields byte-identical payloads.
- INV-AOP-03: component absence is a named gap, never an empty success.

## Failure conditions

| Trigger | Response |
|---|---|
| sysservers unreadable | Area `unavailable` with the error (untested defensive path: master..sysservers is readable by any login, so no live fixture can produce this) |
| sybmgmtdb absent | Jobs scope `unavailable` naming the component (B2) |
