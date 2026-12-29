# Oracle Structural Collector — Increment 1

## Status

DRAFT

## Issue

Elevarq/Signals#1077 (child of epic #1076). Consumes the
[migration-evidence snapshot contract](migration-evidence-snapshot.md) (#1092).
Dev environment: the gvenzl/oracle-free container with the committed fixture
(`scripts/dev/oracle-fixture.sql`), app user `ELEVARQ_MIGRATION`.

## Purpose

First increment of the Oracle structural collector: connect to an Oracle
database through the pure-Go go-ora driver, enumerate schema scopes, tables,
and columns from the data dictionary, and emit a contract-conformant
`structural-catalog` area fragment with correct completeness classification.
Later increments add constraints, indexes, views, materialized views,
sequences, partitioning, synonyms, comments and UDT definitions under this
specification family; nothing in this increment claims them.

## Scope

In scope (increment 1):

- Pure-Go connectivity (github.com/sijms/go-ora/v2) — no cgo, no build tag:
  the collector ships in the default `CGO_ENABLED=0` Signals build.
- On-demand collection per requested schema: tables from `ALL_TABLES`
  (kind classified: `heap`, `index-organized`, `temporary`; external tables
  via `ALL_EXTERNAL_TABLES` as `external`), columns from `ALL_TAB_COLS`
  with dictionary-canonical declared type text, nullability, default
  presence and verbatim default expression, identity, virtual and invisible
  markings.
- Oracle-maintained schemas are never user content: requested schemas with
  `ALL_USERS.ORACLE_MAINTAINED = 'Y'` are refused per scope and the area
  records them under `excluded_system_databases`.
- Contract-conformant serialization through the shared pure-Go
  `migrationsnapshot` types: deterministic bytes, area digest,
  empty-vs-absent semantics. The contract's `Database` is the schema scope
  for Oracle (owner name), per the contract's own definition.
- Completeness classification on failure: a schema the login cannot read is
  `insufficient-privileges`; a schema that does not exist is `unavailable`
  with the server detail; never a silent skip.
- The database character set (`NLS_CHARACTERSET`) is captured for the
  manifest's `source_charset`; go-ora delivers UTF-8 — a database whose
  character set cannot be read refuses collection rather than emitting
  unattributed text.

### Increment 2 (added 2026-12-20, #1077)

- Constraints from `ALL_CONSTRAINTS`/`ALL_CONS_COLUMNS`: primary key,
  unique (as unique index entries, mirroring the PostgreSQL collector's
  shape), foreign keys with referenced table and columns resolved through
  the referenced constraint, and user-named check constraints with the
  verbatim `SEARCH_CONDITION`. System-generated NOT NULL checks are engine
  plumbing and never appear (the column already carries nullability).
- Indexes from `ALL_INDEXES`/`ALL_IND_COLUMNS` (uniqueness, column order),
  excluding indexes that back collected constraints; function-based index
  expressions resolve to their plain columns only (expression text is a
  later contract increment) — never dropped.
- Views from `ALL_VIEWS` with verbatim definitions and digests.
- Sequences from `ALL_SEQUENCES` with snapshot-time state (contract
  addition above); identity-backing `ISEQ$$` sequences never appear.

Out of scope (follow-up increments): materialized views, partitioning,
synonyms, comments, UDTs/LOB attribute detail, procedural source (#1078),
workload/security/config areas (#1079–#1081), CLI run-mode enforcement.

## Interfaces

- Go package `internal/oracle`:
  - `Collect(cfg Config) (*migrationsnapshot.StructuralArea, Meta, error)`
    where `Config` carries host, port, service, user, password, requested
    schemas, and `Meta` carries the server version banner and database
    character set.
  - Sentinel errors: `ErrConnect`, `ErrInvalidConfig`.
- Command `cmd/oracle-collect`: flags `-host -port -service -user -schemas
  -engine-version`; the password arrives only via `SIGNALS_ORACLE_PASSWORD`
  (never a flag); emits one migration-evidence snapshot document on stdout.

## Behaviors

- B1 — Table enumeration: every table of a requested schema appears exactly
  once with its kind; IOT overflow/mapping segments are not separate tables.
- B2 — Column fidelity: declared type text is the dictionary-canonical
  rendering — `NUMBER(p,s)` with real precision/scale, `NUMBER` bare when
  unconstrained, `VARCHAR2(n BYTE)` vs `VARCHAR2(n CHAR)` per the column's
  char-used semantics, `TIMESTAMP(n) WITH [LOCAL] TIME ZONE`, `FLOAT(b)`,
  `RAW(n)`, LOB types by name. Position follows `COLUMN_ID`.
- B3 — Nullability: `NOT NULL` columns are `not-null` declared and
  effective false; others `null`/true. (Oracle's dictionary exposes no
  declared-vs-omitted distinction; the mapping is recorded here, not
  guessed downstream.)
- B4 — Defaults verbatim: a column with `DATA_DEFAULT` carries
  `has_default` and the verbatim expression text (trailing whitespace
  trimmed, nothing else altered).
- B5 — Identity, virtual, invisible: identity columns are flagged; virtual
  columns carry their generation expression as the default expression and
  the virtual marking; invisible columns appear with the invisible marking
  and position after visible columns (dictionary order), never dropped.
- B6 — Per-scope classification: one unreadable or absent schema never
  poisons the others (mirrors ASE B5).

## Invariants

- INV-OSC-01: Oracle-maintained schemas never appear as collected scopes.
- INV-OSC-02: identical catalog state yields byte-identical area payloads.
- INV-OSC-03: every requested schema is accounted for exactly once —
  collected, classified, or excluded.

## Failure conditions

| Trigger | Response |
|---|---|
| Unreachable host / bad credentials | `ErrConnect` with driver detail; no partial area |
| Empty schema list / missing config | `ErrInvalidConfig` naming the field |
| Schema absent | Scope status `unavailable` with server detail |
| Dictionary query denied | Scope status `insufficient-privileges` with server detail |
| Character set unreadable | Collection refused (no unattributed text) |

## Constraints

Read-only dictionary queries only (`ALL_*`/`NLS_DATABASE_PARAMETERS`); no
customer rows are read. Identifier filters are bind-parameterized, never
interpolated. Deterministic ordering: schemas, tables, columns sorted by
name/position before serialization.

## Increment 3 — stable per-database source identity (#1096)

The Oracle half of the #1096 identity block (contract field shared with
ASE): schema scopes carry `identity` with `engine_db_id`
(`V$DATABASE.DBID`), `created` (`v$database.created`, engine-local wall
clock, no timezone invented), `server_name` (the database name) and the
additive `pdb_guid` (`V$PDBS.GUID` — the multitenant-stable identity).
Reads are grant-gated (ceremony: scripts/dev/oracle-fixture-config.sql,
AS SYSDBA; live-verified: v$pdbs needs its own grant).

### B7 — Identity block with named gaps

Given the grants, When collected, Then every collected schema scope
carries the identity block. Given v$database unreadable, Then the block
is ABSENT and the scope's status_detail names the gap while the scope
stays collected. Given dbid readable but v$pdbs unreadable, Then the
block is PRESENT without pdb_guid and the gap is named — partial
identity is explicit, never silent.

## Increment 4 — materialized views, synonyms, comments (#1077, #1098 parity)

Backend reads per the Oracle parity matrix, closing three MISSING rows.
All sources verified live (probe evidence on issue #1077, 2026-12-28).

### B8 — Materialized views verbatim

Given `ALL_MVIEWS` rows, When collected, Then each appears with its
verbatim query (LONG column, read whole like ALL_VIEWS.TEXT), digest,
and the refresh facts (refresh_mode, refresh_method, build_mode).

### B9 — Synonyms

Given `ALL_SYNONYMS` rows, When collected, Then each appears as name ->
target (owner, table, optional db_link), deterministically ordered.

### B10 — Comments verbatim

Given `ALL_TAB_COMMENTS`/`ALL_COL_COMMENTS` rows with non-null text,
When collected, Then the table and its columns carry the verbatim
comments; objects without comments carry none (omitempty).

## Increment 5 — object/collection types and domains (#1077, #1098 parity)

The dictionary FACTS of user-defined types land here; the VERBATIM type
DDL is procedural-source material (ALL_SOURCE types TYPE/TYPE BODY,
procedural increment 2) — the rebuild's source of truth. All sources
verified live (probe evidence on issue #1077, 2026-12-28).

### B11 — Object and collection types

Given `ALL_TYPES` rows, When collected, Then each appears with its
typecode; an OBJECT type carries its ordered attributes
(`ALL_TYPE_ATTRS`: name, type, position) and a COLLECTION type its
shape (`ALL_COLL_TYPES`: collection kind, upper bound where bounded,
element type). Deterministic ordering throughout.

### B12 — Domains (23ai)

Given `ALL_DOMAINS` rows, When collected, Then each domain appears with
its own column structure from `ALL_DOMAIN_COLS` (name, data type,
nullability, default expression — the domain's definition surface,
which is exactly what the pinned backend reads) and, when the domain
declares one, its display expression (`DATA_DISPLAY` — live-verified
NULL for a plain domain; the field is optional, never fabricated).

## Increment 6 — identity generation detail (#1077, #1098 parity)

### B13 — Identity generation verbatim

Given a column in `ALL_TAB_IDENTITY_COLS`, When collected, Then it
carries `identity_generation` (`ALWAYS` / `BY DEFAULT`) and the verbatim
`identity_options` string (START WITH / INCREMENT BY / CACHE ... — the
backend's sequence-rebuild read, live-verified). Non-identity columns
carry neither (omitempty).
