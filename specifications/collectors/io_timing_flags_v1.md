# io_timing_flags_v1 — Collector Specification

## Status

ACTIVE

## Purpose

Explicit I/O-timing instrumentation flags for the I/O Calibration Pack
(#825, narrowed post-Beta4 scope). `pg_stat_io` / `pg_stat_wal` expose
`*_time` columns that are only populated when `track_io_timing` (and, for
WAL, `track_wal_io_timing`) is on; consumers of `pg_stat_io_v1` must know
whether a zero timing means "fast" or "not measured". Today that fact is
buried as rows of the generic `pg_settings_v1` dump; this collector
surfaces it as an explicit, stable signal alongside the I/O counters.
Cost-relation DERIVATION is Analyzer-side (Elevarq/Analyzer#4349); the
active calibration probe is #826 — both out of scope here.

## Catalog source

- `pg_settings` (filtered to the two I/O-timing GUCs)

## Query shape

```sql
SELECT name, setting, source
FROM pg_settings
WHERE name IN ('track_io_timing', 'track_wal_io_timing')
ORDER BY name
```

Plain `SELECT`, readable with `pg_monitor` (no superuser, no `SET`).
`source` records where the value came from (default/configuration
file/...), so "off by default" and "explicitly disabled" are
distinguishable.

## Output columns

| Column | Type | Description |
|---|---|---|
| name | text | `track_io_timing` or `track_wal_io_timing` |
| setting | text | `on` / `off` |
| source | text | GUC source (default, configuration file, ...) |

## Version behavior

Registered for ALL supported majors (no `MinPGVersion` gate):
`track_io_timing` exists on every supported major; `track_wal_io_timing`
was added in PG 14, so on any supported target (floor PG 14) both rows
are present. The `WHERE name IN` filter degrades gracefully by emitting
fewer rows if a GUC is absent — never an error.

## Rules

- **IOTF-R001** — `io_timing_flags_v1` is registered in the query catalog
  under category `io` for every supported PG major (no version gate, no
  high-sensitivity gate), and its SQL reads exactly the two I/O-timing
  GUCs from `pg_settings` with `name`, `setting`, and `source`,
  deterministically ordered. It is listed in the collector inventory.

## Acceptance

- Normal: `Filter` at PG 14 and PG 18 both return the query; SQL names
  both GUCs and the three columns; category `io`.
- Boundary: the query carries no `MinPGVersion` and no sensitivity gate —
  it appears in a default (high-sensitivity off) filter.
- Failure: covered by the generic collector contract — a query error
  records `status='failed'`, never a silent skip (collector-output
  contract, integration-pg).

test: tests/signals_io_timing_flags_test.go; live column/row contract via
the integration-pg output-contract suite (enumerates the registry).
