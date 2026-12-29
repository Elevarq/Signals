# Oracle Procedural Collector — Increment 1

## Status

DRAFT

## Issue

Elevarq/Signals#1078 (child of epic #1076). Emits the `procedural-source`
area of the [snapshot contract](migration-evidence-snapshot.md); same
per-schema scope envelope as the structural area. Dev evidence: the
committed fixture (`scripts/dev/oracle-fixture.sql`).

## Purpose

Collect verbatim PL/SQL source — procedures, functions, packages (spec and
body), and triggers with their table bindings and events — plus the declared
dependency graph from the data dictionary, so Migrator can document, extract
and test the source logic. View definitions remain structural-area scope.

## Scope

In scope (increment 1), per requested schema:

- Source from `ALL_SOURCE`, lines concatenated in `LINE` order, one object
  per (name, type); package spec and body are distinct objects
  (`object_type` `package` and `package body`) sharing the name — the
  contract's `group_ordinal` stays 0 (Oracle has no procedure groups).
- Wrapped source is Oracle's hidden-source analog: an object whose source
  text starts with the `wrapped` marker is flagged hidden with reason
  `wrapped`, its obfuscated text intentionally omitted (classified, never
  crashed, mirroring the ASE `sp_hidetext` handling).
- Triggers from `ALL_TRIGGERS`: table binding, lowercase events parsed from
  the triggering event description, and the trigger body as source.
- Declared dependency edges from `ALL_DEPENDENCIES` (referenced objects in
  the requested schema set; reliability `declared`).
- Oracle-maintained schemas excluded; per-scope classification identical to
  the structural collector (absent = `unavailable`; denied =
  `insufficient-privileges`).
- `cmd/oracle-collect` emits both areas in one document.

Out of scope: dynamic-SQL name resolution (`resolved`/`unresolved` edges),
object types/UDT bodies, jobs (#1083), fine-grained auditing of DDL.

## Interfaces

- `internal/oracle`: `CollectProcedural(cfg Config) (*migrationsnapshot.ProceduralArea, error)`
  reusing the structural collector's Config, sentinels, and scope rules.

## Behaviors

- B1 — Verbatim source: an object's source is the exact concatenation of its
  `ALL_SOURCE` lines in order, digested per the contract; no reformatting.
- B2 — One object per (name, type): package spec and body appear separately;
  procedures and functions appear once each.
- B3 — Wrapped classification: a wrapped object is hidden=true with reason
  `wrapped` and empty source — never an error, never silently dropped.
- B4 — Trigger facts: each trigger carries its table and its events
  (insert/update/delete), lowercase, sorted.
- B5 — Declared dependencies: `ALL_DEPENDENCIES` rows between collected
  object kinds become edges with reliability `declared`, deterministic order.
- B6 — Per-scope classification mirrors the structural collector exactly.

## Invariants

- INV-OPC-01: identical dictionary state yields byte-identical payloads.
- INV-OPC-02: hidden objects are present with classification, never dropped.

## Failure conditions

Identical table to the structural collector (connect/config sentinels,
per-scope classification, charset refusal is the emitter's shared gate).

## Constraints

Read-only `ALL_*` dictionary queries, bind-parameterized; deterministic
ordering (schema, object name, object type, line). Pure Go (go-ora), default
build.

## Increment 2 — type DDL verbatim (#1077/#1098 parity)

### B7 — Types as procedural objects

Given `ALL_SOURCE` rows of type `TYPE` and `TYPE BODY`, When collected,
Then each appears as a procedural object (`object_type` `type` /
`type body`) with verbatim concatenated source and digest, the same
wrapped-source classification as every other object, and the same
scope gates. The structural type FACTS (increment 5 there) never
substitute for this DDL.
