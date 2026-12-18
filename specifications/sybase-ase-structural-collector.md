# Sybase ASE Structural Collector — Increment 1

## Status

DRAFT

## Issue

Elevarq/Signals#1085 (child of epic #1084). Consumes the
[migration-evidence snapshot contract](migration-evidence-snapshot.md) (#1092).
Driver decision and dev-environment evidence: #1084 comment trail (2026-12-18).

## Purpose

First increment of the ASE structural collector: connect to a Sybase ASE server
through FreeTDS db-lib, enumerate databases, tables, and columns, and emit a
contract-conformant `structural-catalog` area fragment with correct completeness
classification. Later increments add constraints, indexes, views, UDTs, bound
rules/defaults, sequences-equivalents and comments under the same specification
family; nothing in this increment claims them.

## Scope

In scope (increment 1):

- FreeTDS/cgo connectivity behind the `ase_freetds` build tag — the default
  Signals build stays `CGO_ENABLED=0`; the ASE collector ships only in builds
  made with the tag and a FreeTDS-provided `libsybdb`.
- On-demand collection of: databases (user databases; system databases
  excluded and recorded as such), tables (`sysobjects` type `U`), columns
  (`syscolumns` joined to `systypes`) with verbatim declared type text,
  declared and effective nullability, defaults presence, and identity flag.
- Contract-conformant serialization through the shared pure-Go
  `migrationsnapshot` types: deterministic bytes, area digest, empty-vs-absent
  semantics.
- Completeness classification on failure: a database the login cannot read is
  `insufficient-privileges`, never silently skipped.

Out of scope (follow-up increments): constraints, indexes, views, UDTs, bound
rules/defaults, partitions, comments, procedural source (#1086), run-mode
enforcement wiring, CLI integration, packaging of tagged builds.

## Interfaces

- Go package `internal/sybase` (build tag `ase_freetds`):
  `Collect(ctx, Config{Host, Port, User, Password, Databases []string})
  (migrationsnapshot.StructuralArea, error)`.
- Go package `internal/migrationsnapshot` (pure Go, no tag): the
  `structural-catalog` v1 area types from the contract (increment-1 subset:
  `Database`, `Table`, `Column`), `MarshalDeterministic() ([]byte, string)`
  returning canonical bytes and their SHA-256 digest, and area-status
  construction (`collected` / `insufficient-privileges` / `unavailable`).
- Live tests gate on `SIGNALS_ASE_DSN` (`host=...;user=...;pwd=...`) and skip
  without it.

## Behaviors

### B1 — Structural collection from a live server

Given a reachable ASE server containing pubs2, When `Collect` runs for
database pubs2, Then the area lists pubs2's 11 user tables, each with its
columns in `colid` order, verbatim declared type text (e.g. `varchar(80)`,
`numeric(5,0) identity`), and no system tables.

### B2 — Effective nullability per the ASE rule

Given collected columns, When the area is emitted, Then `nullable_effective`
carries the catalog's stored nullability (`syscolumns` status) and
`nullable_declared` carries the catalog form (`null`/`not-null`). The ASE
catalog does not preserve whether NULL/NOT NULL was written or omitted at
declaration time — after creation only the effective form exists — so the
contract's `omitted` value is recoverable only from DDL source text, not from
this collector; this limitation is recorded here rather than papered over
(contract B6 applies at the source-text level, #1086).

### B3 — Deterministic serialization

Given the same collected content, When marshaled twice, Then the bytes are
identical and the digest is stable (contract B5); object ordering is by
database, owner, name, and column ordering by `colid`.

### B4 — Empty is not absent

Given a database with zero user tables, When collected, Then the area is
`collected` with `item_count: 0` — distinguishable from an area that was not
collected (contract INV-MES-03).

### B5 — Failure yields classification, not partial silence

Given an unreachable server or a database the login cannot open, When
`Collect` runs, Then it returns an error (unreachable) or marks that
database's scope `insufficient-privileges` with detail (permission), and never
emits a partially filled scope labeled `collected`.

## Rules

- ASC-R001: the collector is read-only; it executes only catalog SELECTs.
- ASC-R002: verbatim type text is reconstructed from `systypes`/`syscolumns`
  (base name, length/precision/scale, identity) and is never post-processed;
  parsed fields accompany, never replace, it (contract MES-R002).
- ASC-R003: every emitted object carries `database` + `schema_or_owner`
  (contract MES-R007).
- ASC-R004: the default build contains no cgo; the collector exists only
  under the `ase_freetds` build tag.
- ASC-R005: connection failures and permission failures are distinguishable
  in the result (B5).

## Invariants

- INV-ASC-01: output round-trips through `migrationsnapshot` types with a
  stable digest (B3).
- INV-ASC-02: no write statement is ever sent to the source.
- INV-ASC-03: system databases/tables never appear as user objects; their
  exclusion is recorded in the area metadata.

## Failure conditions

| Trigger | Response |
|---|---|
| Server unreachable / login refused | `Collect` returns an error; no area emitted |
| Database not openable by the login | That scope marked `insufficient-privileges` with the server message |
| Catalog query fails mid-collection | The affected scope is not `collected`; error detail retained |

## Constraints and NFRs

- FreeTDS and the `gofreetds` wrapper are pinned; the archived-wrapper risk
  is tracked per RISK-016 (epic decision trail).
- Collection issues bounded, index-supported catalog queries only; no
  table-data reads (production-impact posture per the epic's run-mode rules).
- Dev/test reference environment: ASE 16.0 SP02 with pubs2/pubs3 (epic
  comment 2026-12-18); version qualification beyond SP02 happens per project.
