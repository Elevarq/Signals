# Acceptance — Oracle Configuration Collector (#1080)

## AC-OCC-01 — server identity under documented grants (B1)

- Given FREEPDB1 with the committed grants
  (scripts/dev/oracle-fixture-config.sql)
- When CollectConfiguration runs
- Then the banner contains "Oracle", dbid > 0, database name/role/
  platform and edition/version are non-empty
- test: TestLive_OracleConfiguration

## AC-OCC-02 — full NLS set verbatim + case sensitivity (B2, B3)

- Given the dev PDB (AL32UTF8, BINARY sort)
- When CollectConfiguration runs
- Then NLS_CHARACTERSET=AL32UTF8 appears among the verbatim NLS
  entries, default_charset mirrors it, and case_sensitive is true
  (BINARY)
- test: TestLive_OracleConfiguration

## AC-OCC-03 — allow-listed parameters only (B4)

- Given the allow-list
- When CollectConfiguration runs
- Then every emitted v$parameter entry is from the allow-list, each
  with a non-empty text value, and db_block_size also lands in
  page_size
- test: TestLive_OracleConfiguration

## AC-OCC-04 — missing grant is a named gap (B1, failure)

- Given a v$database read failing with ORA-00942 (fault-injected at the
  read seam; NLS remains live)
- When CollectConfiguration runs
- Then the area stays collected with the NLS facts present, the
  v$database facts absent, and the detail naming the ORA error
- test: TestLive_OracleConfigurationGrantGap

## AC-OCC-05 — tri-state derivation (B3)

- Given sorts BINARY, GERMAN_CI, XGERMAN_AI, FRENCH
- When the derivation runs
- Then true, false, false, absent respectively
- test: TestOracleCaseSensitivity

## AC-OCC-06 — emitter integration

- Given a live oracle-collect run
- When the document is emitted
- Then it carries a configuration-environment area with schema_version
  configuration-environment.v1, digest and item_count
- test: TestLive_OracleCollectCommand (extended)


## AC-OCC-07 — datafile layout (increment 2, B5)

- Given the committed DBA_DATA_FILES grant
- When CollectConfiguration runs
- Then the devices list contains the USERS tablespace datafile with a
  non-empty path and size_bytes > 0
- test: TestLive_OracleConfiguration (extended)
