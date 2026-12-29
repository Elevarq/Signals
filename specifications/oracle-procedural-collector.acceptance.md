# Oracle Procedural Collector — Acceptance (Increment 1)

Spec: [oracle-procedural-collector.md](oracle-procedural-collector.md)
Issue: Elevarq/Signals#1078

Live cases gate on `SIGNALS_ORACLE_DSN` with the committed fixture applied.

## AC-OPC-01 — normal: fixture routines collect verbatim (B1, B2, INV-OPC-01)

- Given the dev fixture
- When the procedural collector runs for ELEVARQ_MIGRATION
- Then `ADMIT_PATIENT` (procedure), `WARD_CENSUS` (function), `BILLING`
  (package) and `BILLING` (package body) each appear once with verbatim
  source containing their distinctive text, and two consecutive collections
  yield byte-identical payloads
- test: TestLive_OracleProceduralFixture

## AC-OPC-02 — boundary: wrapped source classified (B3, INV-OPC-02)

- Given the fixture's DBMS_DDL-wrapped `SECRET_BILLING_ADJUSTMENT`
- When the collector runs
- Then the object is present, hidden=true, reason `wrapped`, empty source —
  and the run succeeds
- test: TestLive_OracleWrappedClassified

## AC-OPC-03 — trigger facts and declared dependencies (B4, B5)

- Given the fixture's `ADMISSIONS_AUDIT` trigger and `ADMIT_PATIENT`'s
  insert into `ADMISSIONS`
- When the collector runs
- Then the trigger carries table `ADMISSIONS` and event `insert`, and a
  declared edge `ADMIT_PATIENT -> ADMISSIONS` exists
- test: TestLive_OracleTriggerAndDependencies

## AC-OPC-04 — invalid/failure: sentinels and scope classification (B6)

- Given an empty schema list, then a request including an absent schema
- When collection is attempted
- Then `ErrInvalidConfig` names the field; the absent scope is
  `unavailable` while the fixture scope collects
- test: TestOracleProcedural_ConfigSentinel (unit) and TestLive_OracleProceduralScopes

## AC-OPC-05 — emitter: both areas in one document

- Given a live run of `cmd/oracle-collect`
- When the document is emitted
- Then it carries `structural-catalog` and `procedural-source` areas, each
  passing the digest gate
- test: TestLive_OracleCollectCommand

## AC-OPC-06 — type DDL verbatim (increment 2, B7)

- Given the fixtures address_t and tag_list_t
- When CollectProcedural runs
- Then both appear as object_type "type" with verbatim source
  containing their definitions ("street" / "varray(10)") and 64-hex
  digests; the fixture measured_t (member function) additionally
  appears as object_type "type body" with its verbatim body
- test: TestLive_OracleTypeDDL
