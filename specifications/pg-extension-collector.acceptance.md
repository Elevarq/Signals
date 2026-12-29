# Acceptance — PostgreSQL Extension Collector (#1130)

## AC-PEC-01 — installed extensions verbatim (B1)

- Given the dev target (plpgsql + the committed pg_stat_statements
  fixture, scripts/dev/pg-fixture-extensions.sql)
- When CollectExtensions runs
- Then both appear with non-empty versions and schemas (plpgsql in
  pg_catalog, non-relocatable; pg_stat_statements relocatable), in
  canonical order
- test: TestLive_PGExtensions

## AC-PEC-02 — available-vs-installed (B2)

- Given pg_available_extensions
- When CollectExtensions runs
- Then pg_stat_statements carries an available version equal to its
  installed version on the dev target
- test: TestLive_PGExtensions

## AC-PEC-03 — requires-edges establishable-empty (B3)

- Given the dev target's two independent extensions
- When CollectExtensions runs
- Then the requires list is empty with the area collected
- test: TestLive_PGExtensions

## AC-PEC-04 — determinism (INV-PEC-02)

- Given an ExtensionArea with shuffled lists
- When MarshalDeterministic runs twice
- Then bytes and digest are identical
- test: TestExtensionArea_Deterministic

## AC-PEC-05 — emitter integration

- Given a live pg-collect run
- When the document is emitted
- Then it carries an extension-inventory area with schema_version
  extension-inventory.v1, digest and item_count
- test: TestLive_PGCollectCommand (extended)
