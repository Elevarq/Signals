# Oracle Security and Ownership Collector — Increment 1

## Status

DRAFT

## Issue

Elevarq/Signals#1079. Implements the shared `security-ownership.v1` area
for Oracle. Fixture: `scripts/dev/oracle-fixture-security.sql` (applied as
the admin user; collection runs as the ordinary app user).

## Scope

In scope (increment 1), per requested schema:

- Object grants from `ALL_TAB_PRIVS` for the scope's objects (tables,
  views, routines — Oracle exposes them uniformly): grantee, lowercase
  privilege, grantor, grantable flag, state `grant`. Object type resolved
  through `ALL_OBJECTS`.
- Ownership of tables, views, functions, procedures, packages and triggers
  from `ALL_OBJECTS`.
- Principals: every grantee, grantor, or owner the scope's evidence
  touches — kind `user` when present in `ALL_USERS`, otherwise `role`
  (Oracle's dictionary hides role inventories from ordinary users; the
  classification is evidence-bounded and says so).
- Role memberships from `DBA_ROLE_PRIVS` when the login can read it;
  otherwise memberships are omitted and the scope's status detail records
  the limitation — the scope itself stays `collected` (grants and
  ownership are complete without it).
- Per-scope classification, determinism and sentinels identical to the
  Oracle structural collector; `cmd/oracle-collect` emits the area as its
  third.

Out of scope: system privileges, column privileges, profiles, VPD/OLS
policies, proxy users, audit policy inventory.

## Interfaces

- `internal/oracle`: `CollectSecurity(cfg Config) (*migrationsnapshot.SecurityArea, error)`.

## Invariants

- INV-OSEC-01: identical dictionary state yields byte-identical payloads.
- INV-OSEC-02: read-only dictionary access; no privilege is ever exercised.

## Failure conditions

Identical to the Oracle structural collector.
