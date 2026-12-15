# Collector Execution Status — Specification

## Status

ACTIVE

## Purpose

Record the execution outcome of every registered collector for each
snapshot cycle. This metadata enables the Elevarq Analyzer to assess
evidence completeness and communicate reduced reliability when
collector data is missing or incomplete.

## File

`collector_status.json` — written alongside `metadata.json` in the
Elevarq Signals output ZIP.

## Schema

```json
{
  "schema_version": "1",
  "collected_at": "RFC3339 timestamp",
  "collectors": [ ...CollectorStatus entries... ]
}
```

## CollectorStatus entry

| Field | Type | Description |
|---|---|---|
| id | string | Collector ID (e.g., "pg_constraints_v1") |
| attempted | bool | true if the query was executed |
| status | string | success, partial, skipped, failed |
| reason | string | Reason category (empty on success) |
| detail | string | Human-readable explanation |
| row_count | int | Rows returned (0 for skipped/failed) |
| duration_ms | int | Execution wall-clock time (0 for skipped) |
| collected_at | string | RFC3339 timestamp of execution (empty for skipped) |

## Status values

| Status | Meaning |
|---|---|
| success | Query ran and returned results (or legitimate empty) |
| partial | Query ran with known limitations |
| skipped | Collector unavailable at planning or execution time |
| failed | Query was attempted but produced an error |

## Reason categories

| Reason | Status | When used |
|---|---|---|
| (empty) | success | No explanation needed |
| version_unsupported | skipped | PG version below MinPGVersion, or required extension installed but below the collector's RequiresExtensionMinVersion (R115) |
| extension_missing | skipped | Required extension not installed |
| config_disabled | skipped | Collector disabled in configuration |
| execution_error | failed | SQL query failed at runtime |
| permission_denied | failed | Insufficient privileges (SQLSTATE 42501) |
| object_missing | skipped | Best-effort version lacks a catalog object at execution (VSP-R004). Preserve the diagnostic. |
| object_missing | failed | Referenced relation or function absent at execution (SQLSTATE 42P01 / 42883) — e.g. an extension view removed upstream, or the extension's API schema not on the collector role's search_path (R115) |
| timeout | failed | Query exceeded timeout |
| savepoint_rollback | failed | Query failed within savepoint |

## Invariants

- Every registered collector appears exactly once in the array
- Collectors are ordered by ID for determinism
- Skipped collectors have attempted=false, duration_ms=0, collected_at=""
- The file is written even when all collectors succeed
- Empty collector list serializes as []
