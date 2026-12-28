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

### Increment 3 (added 2026-12-20, #1085): computed columns

Computed columns (`syscolumns.computedcol` referencing the hidden compute
object's `syscomments` text) are collected with the contract's `virtual`
marking and the verbatim computed expression (including the `materialized`
keyword when present) in `default_expression`, mirroring the #1077 contract
note for generated columns. Partitioning remains a later increment.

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

## Increment 2 — constraints, indexes, views, user types (parity, #1098)

Scope extension per DEC-039 (backend catalog-surface parity): the collector
additionally reads `sysindexes` (with `index_col` resolution),
`sysreferences`, `sysconstraints` + `syscomments` (check expressions and
default/rule/view source), and the `systypes` user-type lineage.

### B6 — Keys and indexes

Given a table with a declarative primary key and secondary indexes, When
collected, Then the table carries its primary key (name, columns in key
order, clustered flag) and every index (unique/clustered derivation plus the
raw `status`/`status2` bits preserved), with columns resolved via
`index_col` in position order. A plain unique index on a pre-declarative
table (pubs2 style) remains an Index only: the collector never infers a
primary key the catalog does not declare (`status2` constraint bit required);
PK inference from unique indexes is a consumer-side mapping decision.

### B7 — Foreign keys with resolved columns

Given `sysreferences` rows, When collected, Then each foreign key carries its
constraint name, ordered local columns, and the referenced owner/table with
ordered referenced columns (all 16 key slots supported).

### B8 — Check constraints and default expressions verbatim

Given a check constraint and a column with a bound or inline default, When
collected, Then the check's expression text and the default object's source
appear verbatim from `syscomments` (MES-R002).

### B9 — Views and user types

Given user views and `sp_addtype` user types, When collected, Then views
carry verbatim definitions with digests, and user types carry base type,
length, and their bound rule/default names with verbatim source.

### B10 — Charset fidelity (increment 2b)

The collector shall read the server default character set
(`master..sysconfigures` config 131 joined to `master..syscharsets`) once per
connection and transcode every collected text value (names, type text,
defaults, check expressions, view and routine source) from it to UTF-8.
Supported source charsets in this increment: `iso_1`/`latin1` (byte-wise
Latin-1) and `ascii_8`/ASCII passthrough. An unsupported source charset
classifies every scope `unavailable` with the charset named — snapshots never
carry silently replaced or invalid UTF-8 text (contract constraint:
transcoding failures are fidelity findings, not silent replacements). The
emitter records the source charset in the manifest.

## Increment 4 — structural metadata completion (#1085)

Table- and index-level semantics the PostgreSQL rebuild needs, from
catalog facts verified against a live ASE 16.0 SP02 (probe evidence on
issue #1085, 2026-12-28). Proxy-table flagging stays OUT of this
increment with reason: there is no live-verifiable fact source without a
remote-server fixture, and unverified status bits do not enter this
specification. Partitioning, comments and sequences-equivalents remain
later increments.

### B11 — Lock scheme and identity gap

Given a user table, When collected, Then the table carries its lock
scheme (`allpages` / `datapages` / `datarows`) as returned by the
`lockscheme(id)` builtin — never decoded from raw bits — and, when an
identity gap is configured, the `identity_gap` value from
`sysindexes.identitygap` on the table's data-layer row (`indid <= 1`;
storage location verified from the `sp_chgattribute` source text). An
unconfigured identity gap (0) is omitted from the snapshot bytes, so
increment-2 content keeps its canonical bytes.

### B12 — ignore_dup_key indexes

Given an index created `with ignore_dup_key`, When collected, Then the
index carries `ignore_dup_key: true`, derived from `sysindexes.status`
bit 1 (live-verified: unique+ignore_dup_key index status = 3, plain
index = 0). The raw bits remain preserved in `engine_status` as before.

### B13 — Foreign-key referential action

ASE declarative referential integrity is restrict-only — `ON DELETE
CASCADE` is a syntax error (live-verified, Msg 156). Given a collected
foreign key, Then it carries `referential_action: "restrict"` explicitly,
so the PostgreSQL rebuild emits `RESTRICT` deliberately rather than by
accident of defaults. Trigger-implemented cascade behavior is procedural
evidence (#1086), never inferred here.

## Increment 5 — stable per-database source identity (#1096)

Migrator licenses migrations per database and fingerprints snapshots;
name/host identity is weak (changes on legitimate moves, evadable by
rename). Structural database scopes gain an additive `identity` block
keyed on the database itself.

### B14 — Engine-native identity block

Given a collectable database, When collected, Then its scope carries
`identity` with `engine_db_id` (`master..sysdatabases.dbid`), `created`
(`crdate`, rendered as the engine-local wall-clock timestamp — no
timezone is invented), and `server_name` (`@@servername`), collected
unconditionally when readable (live-verified sources, probe evidence on
issue #1096). When the identity read fails, the block is ABSENT and the
scope's `status_detail` names the gap while the scope's own status is
unchanged — consumers falling back to name-based identity must be able
to see that they are doing so (classified gap, never silent).

## Increment 6 — user-defined messages (#1098 parity)

The qualified conversion backend resolves RAISERROR numbers through
`sysusermessages` (verified from the pinned credativ-pg-migrator
source: `SELECT error, description FROM sysusermessages ORDER BY
error, langid`). The evidence layer may never know less than the
converter acts on.

### B15 — User messages verbatim

Given a database with `sp_addmessage` entries, When collected, Then its
scope carries `user_messages` with error number, verbatim description
and langid, ordered by (error, langid) — the backend's exact read
order. A database without entries carries none (omitempty).
