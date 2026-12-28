# Sybase ASE Security and Ownership Collector — Increment 1

## Status

DRAFT

## Issue

Elevarq/Signals#1087 (child of epic #1084). Defines and first-implements the
`security-ownership.v1` contract area (shared with Oracle #1079 and
PostgreSQL #1109). Dated contract note in
[migration-evidence-snapshot.md](migration-evidence-snapshot.md).

## Purpose

Collect who exists, who belongs to what, who may do what, and who owns what
— per database — so the documentation security matrix and the stage-7
role-mapping decisions run on evidence. User direction 2026-12-20: a very
important area.

## Scope

In scope (increment 1), per requested database:

- Principals from `sysusers`: users and groups (`gid` self-reference
  distinguishes groups), kind classified; aliases out of scope this
  increment.
- Memberships: user -> group edges from `sysusers.gid`.
- Object grants from `sysprotects`: grantee resolved, privilege names for
  the known action codes (select/insert/delete/update/references/execute),
  unknown codes rendered verbatim as `action-<n>` — never dropped, never
  guessed; `protecttype` mapped to state (`grant`/`deny`) with
  grant-option flag; grantor resolved. Column-level grant detail is a later
  increment.
- Ownership of user objects (tables, views, procedures, functions,
  triggers) from `sysobjects.uid`.
- Per-scope classification and determinism identical to the other ASE
  collectors; `cmd/ase-collect` emits the area alongside the existing two.

Out of scope: server-level logins and server roles (`master..syslogins`,
`syssrvroles`, `sysloginroles` — next increment), column-level grant
detail, encryption-key ownership, proxy identities.

## Interfaces

- `internal/sybase` (tag `ase_freetds`):
  `CollectSecurity(ctx, Config) (*migrationsnapshot.SecurityArea, error)`.

## Invariants

- INV-SEC-01: identical catalog state yields byte-identical payloads.
- INV-SEC-02: unknown action codes are preserved verbatim, never dropped.
- INV-SEC-03: read-only catalog access; no permission is ever exercised.

## Failure conditions

Per-scope classification identical to the structural collector (absent ->
unavailable, denied -> insufficient-privileges); connect/config sentinels
shared via Config.

## Increment 2 — aliases (#1098 parity)

The conversion backend's capability surface includes aliases; they were
explicitly out of scope in increment 1. `sysalternates` rows resolve to
login -> user mappings via `suser_name(suid)` / `user_name(altsuid)`
(live-verified).

### B-SEC-ALIAS — Aliases per scope

Given a database with `sp_addalias` entries, When collected, Then its
scope carries `aliases` as {login, user} pairs, deterministically
ordered; a database without aliases carries none. No credential
material is involved (names only).
