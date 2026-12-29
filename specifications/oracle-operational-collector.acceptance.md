# Acceptance — Oracle Operational Surface Collector (#1083)

## AC-OOP-01 — scheduler jobs verbatim (B1)

- Given the fixture job NIGHTLY_CENSUS_JOB (PLSQL_BLOCK, disabled,
  FREQ=DAILY;BYHOUR=2; committed:
  scripts/dev/oracle-fixture-operational.sql)
- When CollectOperational runs
- Then the job appears with type PLSQL_BLOCK, enabled false, that
  repeat interval, and a verbatim action containing "null;"
- test: TestLive_OracleOperational

## AC-OOP-02 — db links credential-free (B2)

- Given the fixture link SELFLOOP (connected user ELEVARQ_MIGRATION,
  host FREEPDB1; committed with a fake password in
  scripts/dev/oracle-fixture-operational.sql — the dictionary never
  exposes it)
- When CollectOperational runs
- Then a remote-server entry SELFLOOP appears with host FREEPDB1 and
  user ELEVARQ_MIGRATION, and the marshaled payload contains no
  password/credential needle and not the fixture password
- test: TestLive_OracleOperational

## AC-OOP-03 — empty jobs is establishable (B1 boundary)

- Given the ELEVARQ_AUX schema (no jobs)
- When CollectOperational runs for it
- Then its jobs list is empty with the scope collected
- test: TestLive_OracleOperationalEmpty

## AC-OOP-04 — emitter integration

- Given a live oracle-collect run
- When the document is emitted
- Then it carries an operational-surface area with schema_version
  operational-surface.v1, digest and item_count
- test: TestLive_OracleCollectCommand (extended)
