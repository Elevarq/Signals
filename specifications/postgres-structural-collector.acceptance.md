# PostgreSQL Migration-Evidence Collector — Acceptance (Increment 1)

Spec: [postgres-structural-collector.md](postgres-structural-collector.md)
Issue: Elevarq/Signals#1105

Live cases gate on `SIGNALS_PG_DSN` with `scripts/dev/pg-fixture.sql` applied.

## AC-PGC-01 — structural fidelity and determinism (INV-PGC-01)

- Given the fixture schema
- When the collector runs for `elevarq_fixture`
- Then table kinds classify (`patients`/`admissions` heap, `events_part`
  partitioned); `patients` columns carry `bigint`, `character varying(16)`,
  `numeric(5,2)`, identity on `patient_id`, generated `bmi` as virtual with
  its expression; the primary key, unique, foreign key (with referenced
  columns) and check (verbatim expression) are present; the
  `admissions_ward_ix` index carries its columns; the view carries its
  verbatim definition; two consecutive collections are byte-identical
- test: TestLive_PGStructuralFixture

## AC-PGC-02 — procedural fidelity (routines, triggers, recorded deps)

- Given the fixture
- When the collector runs
- Then `ward_census` (function) and `admit_patient` (procedure) carry
  verbatim `pg_get_functiondef` source with digests; the trigger
  `admissions_audit` carries table `admissions` and events
  `insert`,`update`; the SQL-body function's recorded edge
  `ward_census -> admissions` is present with reliability `declared`; the
  view edge `recent_admissions -> patients` is present
- test: TestLive_PGProceduralFixture

## AC-PGC-03 — system schemas and scope classification (INV-PGC-02)

- Given a request naming `pg_catalog`, `elevarq_fixture`, and an absent
  schema
- When the collector runs
- Then `pg_catalog` lands in the system exclusions, the absent schema is
  `unavailable`, the fixture schema collects, and all three are accounted
  exactly once
- test: TestLive_PGScopeClassification

## AC-PGC-04 — invalid: sentinels

- Given an empty schema list, then a wrong password
- When collection is attempted
- Then `ErrInvalidConfig` names the field; `ErrConnect` carries driver
  detail; no partial areas are produced
- test: TestPG_ConfigSentinels (unit) and TestLive_PGConnectFailure

## AC-PGC-05 — emitter: both areas in one verified document

- Given a live run of `cmd/pg-collect`
- When the document is emitted
- Then both areas pass the digest gate and the manifest carries engine
  `postgresql`, the server version, and the server encoding
- test: TestLive_PGCollectCommand
