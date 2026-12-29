# Acceptance — PostgreSQL Config Surface Collector (#1131)

## AC-PCS-01 — non-default settings verbatim (B1)

- Given the dev target (max_connections file-sourced among ~16
  non-default settings)
- When CollectConfigSurface runs
- Then max_connections appears with source "configuration file" and
  pending_restart false; password_encryption (default on the target)
  does NOT appear; entries are canonically ordered
- test: TestLive_PGConfigSurface

## AC-PCS-02 — file attribution (B2)

- Given the readable pg_file_settings
- When CollectConfigSurface runs
- Then max_connections carries a non-empty sourcefile and a line > 0
- test: TestLive_PGConfigSurface

## AC-PCS-03 — per-database override (B3)

- Given the committed fixture (ALTER DATABASE sybase_target SET
  work_mem = '32MB'; scripts/dev/pg-fixture-config.sql)
- When CollectConfigSurface runs
- Then an override appears for database sybase_target, all roles, with
  setconfig containing work_mem=32MB
- test: TestLive_PGConfigSurface

## AC-PCS-04 — preload libraries always recorded (B4)

- Given the dev target (shared_preload_libraries default-empty)
- When CollectConfigSurface runs
- Then the preload record exists with an empty value and source default
- test: TestLive_PGConfigSurface

## AC-PCS-05 — file-attribution gap is named (B2, failure)

- Given a pg_file_settings read failing (fault-injected at the seam)
- When CollectConfigSurface runs
- Then the area stays collected with B1/B3/B4 intact and the detail
  names the file-attribution gap
- test: TestLive_PGConfigSurfaceFileGap

## AC-PCS-06 — determinism (INV-PCS-02)

- Given a ConfigSurfaceArea with shuffled lists
- When MarshalDeterministic runs twice
- Then bytes and digest are identical
- test: TestConfigSurfaceArea_Deterministic

## AC-PCS-07 — emitter integration

- Given a live pg-collect run
- When the document is emitted
- Then it carries a config-surface area with schema_version
  config-surface.v1, digest and item_count
- test: TestLive_PGCollectCommand (extended)
