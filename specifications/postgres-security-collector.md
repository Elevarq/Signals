# PostgreSQL Security and Ownership Collector — Increment 1

## Status

DRAFT

## Issue

Elevarq/Signals#1109. Implements the shared `security-ownership.v1` area
(defined with #1087) for PostgreSQL. Fixture: the security section of
`scripts/dev/pg-fixture.sql`.

## Scope

In scope (increment 1), per requested schema:

- Grants from `aclexplode` over `pg_class.relacl` (tables, views) and
  `pg_proc.proacl` (functions, procedures): grantee and grantor resolved to
  role names, privilege names lowercase, grant-option flag; a NULL ACL
  (owner-default privileges only) yields no rows — that is PostgreSQL
  semantics, not a gap. Column-level ACLs and default privileges
  (`pg_default_acl`) are the next increment.
- Ownership of tables, views, functions, procedures and triggers' tables
  via `pg_get_userbyid`.
- Principals: every role appearing as grantee, grantor, or owner in the
  scope, plus members of those roles (transitive holders of the scope's
  privileges) — kind `login` (rolcanlogin) or `role`; membership edges
  touching the principal set from `pg_auth_members`. Cluster-wide role inventory
  beyond the referenced set is a later increment (roles are cluster
  objects; the scope lists what the schema's evidence touches).
- Per-scope classification, determinism and sentinels identical to the
  PostgreSQL structural collector; `cmd/pg-collect` emits the area as its
  third.

Out of scope: column ACLs, default privileges, RLS policies, memberships of
unreferenced roles, superuser/attribute inventory.

## Interfaces

- `internal/postgres`: `CollectSecurity(cfg Config) (*migrationsnapshot.SecurityArea, error)`.

## Invariants

- INV-PGS-01: identical catalog state yields byte-identical payloads.
- INV-PGS-02: read-only catalog access; no permission is ever exercised.

## Failure conditions

Identical to the PostgreSQL structural collector.
