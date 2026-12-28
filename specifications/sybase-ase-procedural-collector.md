# Sybase ASE Procedural Source Collector — Increment 1

## Status

DRAFT

## Issue

Elevarq/Signals#1086 (child of epic #1084). Produces the `procedural-source`
area of the [snapshot contract](migration-evidence-snapshot.md); the area
payload mirrors the structural area's per-database scope envelope (the
contract is DRAFT; this collector fixes the v1 shape).

## Purpose

Collect verbatim procedural source — procedures (including procedure groups),
and triggers with their table bindings and events — plus the declared
dependency graph, so Migrator can document, extract, and test the source
logic. Views' definitions remain structural-area scope.

## Scope

In scope (increment 1): per-database collection of procedure and trigger
source from `syscomments` (chunks concatenated in `colid` order, group
members separated by `number`), hidden-source detection (`sp_hidetext`),
trigger bindings/events from the table rows' `instrig`/`deltrig`/`updtrig`,
and `sysdepends` edges marked `declared`.

In scope (increment 2, added 2026-12-20, #1086): scalar SQL functions
(`sysobjects` type `SF`) — verbatim source through the same syscomments
path, object type `function`, hidden-source handling and declared
dependency edges identical to procedures. Full ASE procedural DDL coverage
for the documentation/tests MVP requires functions; they were the known gap.

Out of scope: name-resolution (`resolved`/`unresolved`) edges, which arrive
with the dynamic-SQL scan increment.

## Interfaces

- `internal/migrationsnapshot`: `ProceduralArea` (schema version
  `procedural-source.v1`), per-database scopes with `Objects`
  (database, owner, name, object type, group ordinal, verbatim source,
  source digest, hidden flag + reason, trigger table/events) and
  `Dependencies` (`from`, `to`, `reliability`), plus deterministic
  marshaling with SHA-256 digest.
- `internal/sybase` (tag `ase_freetds`): `CollectProcedural(ctx, Config)`.
- `cmd/ase-collect` emits both areas in one document.

## Behaviors

### B1 — Verbatim source with digests

Given pubs2, When collected, Then every procedure and trigger carries its
verbatim concatenated source and a SHA-256 digest of it; `byroyalty`'s source
contains its `titleauthor` query text unmodified.

### B2 — Procedure groups

Given a two-member procedure group (fixture `demo_group;1` / `demo_group;2`),
When collected, Then two objects named `demo_group` exist with group ordinals
1 and 2 and distinct sources. (Multi-chunk source like `history_proc` — same
`number`, several `colid` rows — concatenates into ONE object; chunks are
never mistaken for group members.)

### B3 — Trigger bindings

Given `totalsales_trig` on `salesdetail` and `deltitle` on `titles`, When
collected, Then each trigger object carries its table reference and exactly
its bound events (insert/update/delete per the table's trigger id columns).

### B4 — Declared dependencies

Given pubs2, When collected, Then `sysdepends` edges appear as dependencies
with reliability `declared`, including an edge from `byroyalty` to
`titleauthor`.

### B5 — Hidden source is a classified gap

Given an object whose text is hidden (`sp_hidetext`) or unreadable, When
collected, Then it appears with `hidden: true` and a reason, an empty source,
and no digest — never a fabricated or partial source.

## Rules

- APC-R001: read-only catalog SELECTs only.
- APC-R002: source text is verbatim; chunk concatenation preserves bytes
  (contract MES-R002); digests are over the concatenated source.
- APC-R003: per-database scopes classify permission failures exactly like the
  structural collector (insufficient-privileges with the server message).
- APC-R004: dependency edges in increment 1 carry reliability `declared` and
  both endpoints carry database + owner (contract MES-R007).

## Failure conditions

| Trigger | Response |
|---|---|
| Database not openable | Scope `insufficient-privileges` with server message |
| syscomments unreadable mid-scope | Scope not `collected`; detail retained (deferred: exercised with the dynamic-SQL scan increment — no committed test yet) |
| Hidden source | Object flagged hidden with reason, no digest (B5) |

## Constraints

Same driver, tag, and production-impact posture as the structural collector.

## Increment 3 — rules and defaults as code objects (#1086)

ASE rules and defaults (`sysobjects` types `R`/`D`) are standalone code
objects created with their own DDL and bound to columns and user types;
the PostgreSQL rebuild re-expresses them as CHECK constraints/DOMAINs
and column defaults. Until now they appeared only as bound-source
references on user types (structural B9). This increment makes them
first-class procedural objects.

### B6 — Rules and defaults collected verbatim

Given `sysobjects` rows of type `R` and `D`, When collected, Then each
STANDALONE object appears as a procedural object with `object_type`
`rule` or `default`, verbatim concatenated `syscomments` source with
digest, and the same hidden-source classification as every other
procedural object. Inline column defaults also create type-D rows
(live-verified: auto-named `<table>_<column>_<id>`, source stored as
the bare `DEFAULT <expr>` with no create statement; sysstat does NOT
discriminate — both are 6) — they are EXCLUDED here and remain captured
as the column's `default_expression` in the structural area. The same applies to table CHECK
constraints, which ASE stores as type-R artifacts (live-verified:
pubs2's chk_qty_positive, source `CONSTRAINT ... CHECK (...)`) — they
are captured as structural check constraints, not procedural objects.
The discriminator is catalog semantics, not a name heuristic: a
standalone object's syscomments text is its `create rule`/`create
default` DDL verbatim; an object whose readable source carries no
leading `create` token is a constraint or inline artifact. A hidden (sp_hidetext) R/D object has no
readable source to classify and is INCLUDED as standalone with the
hidden flag — an honest over-inclusion, never a silent drop.

### B7 — Bindings both ways

Given column bindings (`syscolumns.domain` for rules,
`syscolumns.cdefault` for defaults, excluding inline defaults that have
no standalone object) and user-type bindings (`systypes.domain` /
`systypes.tdefault`, usertype > 99), When collected, Then each rule or
default object carries its `bindings` list: `{kind: column, table,
column}` and `{kind: user_type, user_type}` entries, deterministically
ordered. A rule or default with no bindings carries none (not an
error).
