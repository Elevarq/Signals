# Migration-Evidence Snapshot Contract

## Status

DRAFT

## Issue

Elevarq/Signals#1092. Consumers: Elevarq/Migrator#66 (inventory report) and the
Migrator delivery pipeline. Producers: the Oracle (#1076) and Sybase ASE (#1084)
collector epics, starting with the structural (#1077/#1085) and procedural
(#1078/#1086) collectors.

## Purpose

Define the versioned wire contract for **migration-evidence snapshots**: the
export Signals produces when collecting a non-PostgreSQL source (Oracle, Sybase
ASE) for a database migration, consumed by Migrator. The contract exists before
either side is implemented so the consumer can develop against synthetic
fixtures and the producer has a fixed target. It extends the existing additive
engine-identity mechanism (`snapshot/schema.go` `Engine` field, `engineid`
registry) and must leave every existing operational snapshot byte-unchanged.

This specification defines the envelope (manifest typing, completeness, digest
rules) and the first two content areas: **structural catalog** (the DDL-level
inventory) and **procedural source**. The remaining areas (security,
configuration, workload, data profile, integrations) are later additive area
specifications under the same envelope.

## Scope

In scope:

- Manifest extensions: snapshot `kind`, run mode, consistency point, per-area
  completeness classification and digests.
- Proposed `engineid` additions: `oracle`, `sybase-ase`.
- `structural-catalog` area schema v1 for both engines.
- `procedural-source` area schema v1 for both engines.
- Consumer boundary rules (Analyzer rejection, Migrator qualification).

Out of scope (follow-ups):

- The five remaining area schemas (each an additive area spec).
- Collector implementations and drivers.
- Transport/storage of snapshots (existing mechanisms apply).
- Conformance fixture corpus (ships with the implementation issues; required
  before this spec becomes ACTIVE).

## Interfaces

### Manifest (additive to `signals-snapshot.v1` Metadata)

- `kind` (string, omitempty): absent or `"operational"` = today's snapshots;
  `"migration-evidence"` = this contract. Omitted for all existing snapshots.
- `engine` / `engine_version`: existing mechanism; new registry values
  `oracle` and `sybase-ase`.
- `run_mode` (string): `on-demand` | `campaign` (migration-evidence only).
- `consistency_point` (object, migration-evidence only): `mechanism`
  (`write-outage` | `quiesce` | `isolated-clone` | `none`), `reference`
  (engine-specific marker, e.g. SCN), `recorded_at`.
- `areas` (map, migration-evidence only): for every area defined by the
  snapshot's contract version an entry
  `{status, schema_version, digest, item_count}` where `status` is
  `collected` | `unavailable` | `insufficient-privileges` | `not-applicable`.
  An area absent from the map is a contract violation, not an empty area.

### Area: `structural-catalog` (v1)

Engine-neutral core, one document per database/schema scope:

- `databases[]` (ASE: real databases; Oracle: one entry per schema scope):
  `name`, `owner`, engine attributes.
- `tables[]`: `database`, `schema_or_owner`, `name`, `kind`
  (`table` | `temp` | `external` | `proxy` | `iot`), columns, constraints,
  indexes, `comment`, `engine_specific`.
- Column: `name`, `position`, `declared_type` (**verbatim engine text**),
  `parsed_type` `{base, length, precision, scale, charset}` (best-effort),
  `nullable_declared` (tri-state: explicit null / explicit not-null / omitted),
  `nullable_effective` (bool, after the engine's default rule — ASE implicit
  NOT NULL, Oracle implicit NULL), `default_expression` (verbatim),
  `identity` `{seed, increment}`, `computed_expression` (verbatim),
  `comment`, `engine_specific`.
- Constraints: `primary_key`, `unique[]`, `foreign_keys[]`
  (`columns`, `referenced {database, schema_or_owner, table, columns}`,
  `on_delete`, `on_update`), `checks[]` (`name`, `expression` verbatim).
- Indexes: `name`, `type`, `unique`, `columns[]` (`name_or_expression`,
  `direction`), `engine_specific` (ASE: clustered, ignore_dup_key, lock
  scheme; Oracle: bitmap, function-based, reverse, compression).
- `sequences[]`, `identity_summary`, `views[]` (`definition` verbatim,
  `declared_dependencies[]`), `user_defined_types[]` (base type, nullability,
  ASE bound rule/default references), `synonyms_or_aliases[]`.
- `engine_specific` envelope at every entity: a schema-versioned object per
  engine (`ase/v1`, `oracle/v1`) for attributes with no neutral equivalent
  (ASE: bound rules/defaults as objects, partition scheme, lock scheme;
  Oracle: partitioning spec, materialized-view attributes, IOT/temp detail).

### Area: `procedural-source` (v1)

- `objects[]`: `database`, `schema_or_owner`, `name`, `object_type`
  (`procedure` | `function` | `trigger` | `package` | `package-body` |
  `type-body`), `group_ordinal` (ASE procedure groups; null otherwise),
  `source` (**verbatim**), `source_digest`, `hidden_source`
  `{hidden: bool, reason}` (ASE `sp_hidetext`, Oracle wrapped), `status`
  (valid/invalid where the engine records it), trigger objects additionally
  `{table_ref, events[], enabled}`, `engine_specific`.
- `dependencies[]`: `{from, to, reliability}` where `reliability` is
  `declared` (engine catalog), `resolved` (name resolution), `unresolved`
  (dynamic SQL or ambiguous reference — recorded, never guessed).

## Behaviors

### B1 — Operational snapshots are unchanged

Given an existing PostgreSQL operational export, When it is marshaled under a
build containing this contract, Then the output is byte-identical to
`signals-snapshot.v1` today (no `kind`, no `areas`).

### B2 — A migration-evidence snapshot is self-describing

Given a valid migration-evidence snapshot, When a consumer reads it with no
connection to the source engine, Then every defined area is either fully
parseable under its declared `schema_version` or explicitly classified
unavailable/insufficient-privileges, and all digests verify.

### B3 — Consumer boundary rejection

Given a snapshot with `kind=migration-evidence`, When Analyzer's import
boundary evaluates it, Then it is rejected with a stated reason (unsupported
kind) before any content parsing.

### B4 — Verbatim preservation

Given any declared type, default, check, computed or view/procedure source
text, When the snapshot is produced, Then the verbatim engine text is present
unmodified alongside any parsed normalization, and the parsed form never
replaces it.

### B5 — Deterministic serialization

Given the same source state collected twice under the same collector version,
When both snapshots are produced, Then area payloads are byte-identical
(stable object ordering by defined sort keys, stable map key order), so area
digests are stable.

### B6 — Effective nullability

Given a column declared without an explicit NULL/NOT NULL, When the structural
catalog is produced, Then `nullable_declared` records the omission and
`nullable_effective` records the engine-rule result (ASE: NOT NULL; Oracle:
NULL), both present.

## Rules

- MES-R001: `kind` discrimination is contractual; consumers enforce at their
  import boundary; file location or naming never carries meaning.
- MES-R002: verbatim source-of-truth text is always preserved (B4).
- MES-R003: serialization is deterministic (B5); every area carries a digest;
  the manifest digest covers the area digest list.
- MES-R004: every contract-defined area appears in `areas` with a status;
  absence is a violation (distinct from `not-applicable`).
- MES-R005: no customer rows, credentials, password hashes, or secrets in any
  area. Statement/source text is in scope; row values are not.
- MES-R006: evolution is additive. New areas and optional fields extend v1;
  any breaking change is a new area or snapshot schema version. Unknown areas
  are ignored by consumers; unknown versions of a known area make that area
  unusable (recorded), never the whole snapshot.
- MES-R007: ASE objects always carry `database` + `schema_or_owner`; Oracle
  objects carry the schema. Cross-database references are representable and
  never flattened.

## Invariants

- INV-MES-01: existing operational snapshots remain byte-compatible (B1).
- INV-MES-02: a migration-evidence snapshot is consumable offline (B2).
- INV-MES-03: an empty area (`collected`, `item_count: 0`) is distinguishable
  from an absent/unavailable one.
- INV-MES-04: digest verification failure invalidates exactly the affected
  scope (area or manifest), with a stated reason.

## Failure conditions

| Trigger | Response |
|---|---|
| Unknown `kind` at a consumer boundary | Reject with reason; no content parsing |
| Area digest mismatch | That area is invalid-evidence; snapshot-level failure recorded |
| Unknown schema version of a known area | Area unusable, recorded; other areas unaffected |
| Area missing from `areas` map | Snapshot rejected as malformed (MES-R004) |
| Collector cannot classify an area | `insufficient-privileges`/`unavailable` with detail — never silent omission |

## Constraints and NFRs

- JSON, UTF-8; source text transcoded to UTF-8 with the original charset
  recorded in the manifest (transcoding failures are fidelity findings, not
  silent replacements).
- Procedural source areas may reach tens of MB; no row data keeps snapshots
  bounded; streaming production is an implementation concern, not contract.
- Conformance fixtures (one synthetic ASE, one synthetic Oracle snapshot)
  are required artifacts before this specification becomes ACTIVE; they are
  the shared test corpus for producer and consumer (Migrator#66).

### New area: security-ownership.v1 (2026-12-20, #1087)

A third area joins the contract: per-scope principals (kind-classified),
membership edges, object grants (privilege names for known engine action
codes, verbatim action-<n> for unknown ones, state grant/deny with
grant-option), and object ownership. Engines: ASE (#1087), Oracle (#1079),
PostgreSQL (#1109).

### New area: workload-usage.v1 (2026-12-28, #1089)

A fifth area joins the contract: monitoring capability state (always
recorded — the enablement under which evidence was gathered is itself
evidence) and per-object usage counters from the MDA tables (logical/
physical reads, operations, used count, rows inserted per object/index)
when the capability gate passes. A failed gate is an honest unavailable
naming the missing options verbatim; counters are volatile point-in-time
values — determinism applies to shape and ordering only. Engines: ASE
(#1089); Oracle (#1081, 2026-12-28: license-free by design — the
control_management_pack_access state always recorded, usage from
ALL_TAB_MODIFICATIONS with additive rows_updated/rows_deleted/
truncated/since on UsageEntry; ASH/DBA_HIST/SQL-text explicitly
deferred behind a future operator license-assertion increment).
### New area: data-profile.v1 (2026-12-28, #1090)

Data-shape evidence for transfer planning and reconciliation: exact
count(*) row counts (meaningful relative to the manifest's
operator-declared consistency point), reserved/used/data pages and
average row length, and the keyless flag (no declarative PK, no unique
index — the reconciliation-strategy signal). Counts, sizes and flags
only; customer row values never appear. Column statistics, LOB
distribution, normalized column checksums and candidate-key analysis
are later increments. Engines: ASE (#1090); Oracle (#1082, 2026-12-28:
exact counts + VERBATIM nullable optimizer statistics as distinct facts
— stat_num_rows/stat_blocks/last_analyzed additive on TableProfile with
size_bytes from own-schema segments; never conflated with exact counts).

### New area: replication-posture.v1 (2026-12-29, #1133)

The last #1128 child: wal_level + the replication GUC family verbatim,
slots, publications/subscriptions (a publication under
wal_level=replica is recorded, not judged — the mismatch IS the
evidence), the point-in-time standby count, and the method-choice size
inputs (database size + top relations, names and bytes only). Facts
only; pg_upgrade-vs-dump-vs-logical is the downstream decision.

### New area: upgrade-blockers.v1 (2026-12-29, #1132)

The catalog facts pg_upgrade --check and per-major release-note breaks
reason about: prepared transactions (count + enumerated), tablespaces
with locations, reg*-typed user columns, large-object count (contents
never), the public-schema ACL verbatim (the PG15 CREATE-revocation
evidence), event triggers, and matviews with populated state. Facts
only; the per-target evaluation is downstream.

### New areas: extension-inventory.v1 + config-surface.v1 (2026-12-29, #1130/#1131)

Two more PG-upgrade evidence areas (epic #1128): installed extensions
with the available-vs-installed pair and requires-edges (#1130 —
target availability is downstream; the managed-PG epics consume this),
and the non-default configuration surface with source attribution,
file:line provenance (named gap when denied), per-database/per-role
overrides, and shared_preload_libraries always recorded (#1131).

### New area: collation-locale.v1 (2026-12-29, #1129)

The first PG-upgrade evidence area (epic #1128; the pg-collect document
routes to Migrator): the database locale posture (collate/ctype,
provider, ICU locale, datcollversion — the index-corruption-risk fact),
versioned collations enumerated with the unversioned bulk counted, and
collation-dependent indexes via pg_depend — the REINDEX-decision
inputs. Facts only; the N->M evaluation is downstream.

### New area: operational-surface.v1 (2026-12-28, #1091)

Remote-server dependencies (sysservers verbatim — never credentials;
sysremotelogins is not read) and Job Scheduler state, where component
absence is a named gap, never an empty success. Jobs enumeration,
replication markers and integration-feature presence follow in later
increments. Engines: ASE (#1091); Oracle (#1083, 2026-12-29: scheduler
jobs enumerated with verbatim actions — an empty list under a collected
status is establishable there, unlike the ASE component-presence case —
and db links as credential-free remote servers with the additive user
field; AQ queues deferred: not a pinned-backend read, no AQ fixture).

### New area: configuration-environment.v1 (2026-12-28, #1088)

A fourth area joins the contract: server identity (verbatim version
string, page size), the default charset and sort order with tri-state
case sensitivity (part of the snapshot identity, epic #1084 decision 6),
an allow-listed set of semantics-relevant server parameters, per-database
decoded options with their raw status bits preserved, allocated sizes,
and physical devices. Engines: ASE (#1088); Oracle (#1080, 2026-12-28:
verbatim full-NLS set as text-valued parameters, grant-gated v$ facts
with named ORA gaps, tri-state NLS_SORT case sensitivity; ConfigParameter
gains the additive text_value for string-valued engines). PostgreSQL
follows its epic.

### Additive per-database source identity (2026-12-28, #1096)

`structural-catalog.v1` database scopes gain an optional `identity`
block (omitted when unreadable; the gap is named in the scope's
`status_detail`): `engine_db_id` (engine-native stable id — ASE
sysdatabases.dbid; Oracle V$DATABASE DBID, landed 2026-12-28 with the
additive `pdb_guid` from V$PDBS for multitenant-stable identity;
partial identity — dbid without guid — is explicit, never silent),
`created` (engine-local creation timestamp, no timezone invented),
`server_name`. Fingerprinting consumers key on the database itself
instead of name/host; falling back to name-based identity is visible,
never silent.

### Additive parity-completion fields (2026-12-28, #1098)

Three additive fields close the verified backend-parity gaps (matrix:
sybase-ase-parity-matrix.md): structural database scopes gain
`user_messages` (sp_addmessage entries, the backend's RAISERROR
resolution source, in its exact read order); data-profile table entries
gain `next_identity` (identity tables only — the backend's
sequence-seeding read); security scopes gain `aliases` (sysalternates
name-resolved; superset evidence — the pinned backend's alias hook is a
stub). All omitempty.

### Additive sequences on database scopes (2026-12-20, #1077)

`structural-catalog.v1` database scopes gain an optional `sequences` list
(omitted when empty; additive): name, increment_by, optional
start_with/min_value/max_value (strings — engine numerics can exceed
int64), cache_size, cycle, and last_number — the generator state at
snapshot time. Identity-backing system sequences are engine plumbing and
never appear.

### Additive column attributes (2026-12-20, #1077)

`structural-catalog.v1` columns gain two optional booleans, omitted when
false (additive; producer digests unchanged for existing content):

- `virtual` — a generated/computed column (Oracle virtual columns); the
  generation expression travels in `default_expression`.
- `invisible` — a column excluded from implicit star-expansion
  (Oracle INVISIBLE); still part of the structural truth, never dropped.

