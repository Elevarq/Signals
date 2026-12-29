# Oracle Structural Collector — Acceptance (Increment 1)

Spec: [oracle-structural-collector.md](oracle-structural-collector.md)
Issue: Elevarq/Signals#1077

Live cases gate on `SIGNALS_ORACLE_DSN` (go-ora URL for the dev container's
`ELEVARQ_MIGRATION`@FREEPDB1 with the committed fixture applied).

## AC-OSC-01 — normal: fixture schema collects faithfully (B1, B2, INV-OSC-02)

- Given the dev fixture (`scripts/dev/oracle-fixture.sql`) applied to
  ELEVARQ_MIGRATION
- When the collector runs for that schema
- Then the area carries exactly the fixture tables with kinds
  (`patients`/`admissions` heap, `intake_scratch` temporary), `patients`
  columns render `NUMBER(10,0)`, `VARCHAR2(16 BYTE)`, `VARCHAR2(120 CHAR)`,
  `TIMESTAMP(6) WITH TIME ZONE`, `NUMBER(5,2)`, bare `NUMBER` (virtual),
  `CLOB`; and two consecutive collections yield byte-identical payloads
- test: TestLive_OracleFixtureStructural

## AC-OSC-02 — column semantics: identity, virtual, invisible, defaults (B3, B4, B5)

- Given the fixture
- When `patients` and `admissions` columns are collected
- Then `patient_id` is identity + not-null; `bmi` is virtual with its
  generation expression captured; `audit_note` is invisible and present;
  `weight_kg` has the verbatim default `0`; `admitted_at` (admissions) has
  the verbatim default `SYSTIMESTAMP`
- test: TestLive_OracleColumnSemantics

## AC-OSC-03 — boundary: Oracle-maintained schema refused (INV-OSC-01, INV-OSC-03)

- Given a request naming `SYS` alongside the fixture schema
- When the collector runs
- Then `SYS` lands in `excluded_system_databases`, is not a collected scope,
  and the fixture schema still collects
- test: TestLive_OracleSystemSchemaExcluded

## AC-OSC-04 — invalid: configuration and connection sentinels

- Given an empty schema list, then a wrong password
- When collection is attempted
- Then `ErrInvalidConfig` names the field; `ErrConnect` carries driver
  detail; no partial area is produced
- test: TestOracle_ConfigSentinels (unit) and TestLive_OracleConnectFailure

## AC-OSC-05 — failure: absent schema classified per scope (B6)

- Given a request for the fixture schema plus a nonexistent schema
- When the collector runs
- Then the nonexistent scope is `unavailable` with detail, the fixture
  scope is `collected`, and every requested schema is accounted for exactly
  once
- test: TestLive_OracleScopeClassification

## AC-OSC-06 — emitter: snapshot document round-trips (contract)

- Given a live collection
- When `cmd/oracle-collect` emits the snapshot document
- Then the document verifies against the contract gates (digest over
  compacted payload bytes; manifest carries engine `oracle`, the server
  version, and the database character set) and the committed consumer
  (Migrator inventory loader) parses it — asserted here by re-verifying
  digest and schema version
- test: TestLive_OracleCollectCommand

## AC-OSC-07 — constraints, indexes, views (increment 2)

- Given the dev fixture
- When the collector runs
- Then `patients` carries its primary key (`patient_id`), the unique
  constraint on `mrn` as a unique index entry, and the verbatim
  `weight_kg >= 0` check; `admissions` carries the foreign key with
  referenced table `PATIENTS` and column `PATIENT_ID`, and the
  `ADMISSIONS_WARD_IX` index with both columns in order; `patients` indexes
  are exactly the MRN unique entry plus the mixed function-based
  `PATIENTS_MIXED_FX` carrying only its resolvable plain column (`MRN`) —
  the PK-backing index is absent and the unique constraint is not reported
  twice; no system-generated NOT NULL checks appear; `RECENT_ADMISSIONS` is present
  with its verbatim definition and digest
- test: TestLive_OracleConstraintsIndexesViews

## AC-OSC-08 — sequences with snapshot-time state (increment 2)

- Given the fixture's `VISIT_SEQ` (start 100, increment 10, cache 20)
- When the collector runs
- Then the scope's sequences carry `VISIT_SEQ` with increment 10, cache
  20 and a last_number; no `ISEQ$$` identity-backing sequences appear
- test: TestLive_OracleSequences

## AC-OSC-09 — identity block (increment 3, B7, #1096)

- Given FREEPDB1 with the committed grants
- When the structural collector runs for ELEVARQ_MIGRATION
- Then the scope carries identity with engine_db_id > 0, a non-empty
  created timestamp, server_name FREE, and a 32-hex pdb_guid; two
  collections yield identical identity blocks
- test: TestLive_OracleSourceIdentity

## AC-OSC-10 — identity gaps are named (increment 3, B7, failure)

- Given a fault-injected v$database failure (identity seam; the rest
  of the collection is live)
- When the structural collector runs
- Then the scope has no identity block, stays collected with tables,
  and status_detail names the identity gap
- test: TestLive_OracleSourceIdentityGap

## AC-OSC-11 — partial identity is explicit (increment 3, B7, failure)

- Given a readable v$database but an unreadable v$pdbs (seam-injected
  partial result: identity without guid + a gap detail)
- When the structural collector runs
- Then the scope's identity block is PRESENT with engine_db_id and no
  pdb_guid, the scope stays collected, and status_detail names the
  pdb_guid gap
- test: TestLive_OracleSourceIdentityPartial

## AC-OSC-12 — materialized views (increment 4, B8)

- Given the fixture mview ward_census_mv (refresh complete on demand)
- When the structural collector runs
- Then it appears with a verbatim query containing "group by ward", a
  64-hex digest, refresh_mode DEMAND, refresh_method COMPLETE and
  build_mode IMMEDIATE
- test: TestLive_OracleMviewsSynonymsComments

## AC-OSC-13 — synonyms (increment 4, B9)

- Given the fixture synonym patients_syn -> ELEVARQ_MIGRATION.PATIENTS
- When the structural collector runs
- Then it appears with that target and no db_link
- test: TestLive_OracleMviewsSynonymsComments

## AC-OSC-14 — comments verbatim with omitempty (increment 4, B10)

- Given the fixture comments (patients: 'Master patient index';
  patients.mrn: 'Medical record number')
- When the structural collector runs
- Then the patients table carries its comment and the mrn column its
  comment verbatim; an uncommented table (admissions) and column carry
  none
- test: TestLive_OracleMviewsSynonymsComments

## AC-OSC-15 — object/collection types (increment 5, B11)

- Given the fixtures address_t (object: street, city) and tag_list_t
  (varray(10) of varchar2)
- When the structural collector runs
- Then address_t appears typecode OBJECT with ordered attrs
  street/city (VARCHAR2); tag_list_t appears typecode COLLECTION with
  kind VARYING ARRAY, upper bound 10, element VARCHAR2
- test: TestLive_OracleTypesAndDomains

## AC-OSC-16 — domains (increment 5, B12)

- Given the fixture domain mrn_d (varchar2(12) with a check constraint)
- When the structural collector runs
- Then mrn_d appears with one domain column of data type VARCHAR2 and
  NO display expression (plain domains carry none — live-verified; an
  invented value would be fabrication)
- test: TestLive_OracleTypesAndDomains

## AC-OSC-17 — identity generation detail (increment 6, B13)

- Given patients.patient_id (GENERATED ALWAYS) and
  admissions.admission_id (BY DEFAULT) from the committed fixture
- When the structural collector runs
- Then patient_id carries identity_generation ALWAYS and an
  identity_options string containing "START WITH: 1"; admission_id
  carries BY DEFAULT; a non-identity column (patients.mrn) carries
  neither field
- test: TestLive_OracleIdentityDetail
