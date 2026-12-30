# pg_stat_statements_v1 — Collector Specification

## Purpose

Normalized query-level performance counters: execution time, call
count, rows, shared-block I/O, WAL generation. Highest-value
runtime signal for detectors — enables
`query-latency-regression`, `query-concentration-risk`,
`function-hint-candidate`, and provides workload evidence for
cost-configuration advice.

## Catalog source

- `pg_stat_statements` (extension)

## Query shape

Uses `SELECT *` for cross-version compatibility. The view's schema
varies across PostgreSQL and extension versions — `blk_read_time`
was renamed to `shared_blk_read_time` in PG 17, several fields were
added in extension versions 1.8 and 1.10, etc. The collector
captures whatever columns the installed version exposes and
serializes them dynamically using actual column names.

Rows are returned in a **stable identity order** —
`ORDER BY userid, dbid, queryid, toplevel` — so the same set of
statements serializes to the same row order across snapshots (INV-01
determinism parity with every other rowset collector; #440). This is a
deterministic *identity* sort, **not ranking or selection**: no
`ORDER BY` on a metric column, and no `LIMIT`/`OFFSET`/`TOP`. Signals
still applies no ranking and no row limit — Analyzer owns workload
selection, including any top-N policy by total execution time, mean
execution time, calls, I/O, or another cost model.

## Output columns

Dynamic. Canonical superset across PG 10–17 / extension 1.6–1.11
includes but is not limited to:

| Column | Description |
|---|---|
| queryid | Normalized query fingerprint |
| userid | Executing role OID |
| dbid | Database OID |
| toplevel | True if top-level call (PG14+) |
| query | Normalized query text with `$N` placeholders |
| calls | Execution count (cumulative) |
| total_exec_time | Cumulative execution time, ms |
| min_exec_time, max_exec_time, mean_exec_time, stddev_exec_time | Per-call distribution |
| plans, total_plan_time, mean_plan_time | Plan-time counters (PG13+) |
| rows | Rows returned/affected (cumulative) |
| shared_blks_hit, _read, _dirtied, _written | Shared-buffer I/O |
| local_blks_hit, _read, _dirtied, _written | Local-buffer I/O |
| temp_blks_read, _written | Temp-file blocks |
| blk_read_time, blk_write_time | I/O time, ms (renamed `shared_blk_*` on PG17+) |
| wal_records, wal_fpi, wal_bytes | WAL generation (PG13+) |
| stats_since, minmax_stats_since | Reset-tracking (PG17+) |

## Scope filter

- None. The collector exports the rows exposed by
  `pg_stat_statements` for the connected role. Signals is a data
  collection layer, not an analysis or prioritization layer.

## Query text handling

- Normalized text: `pg_stat_statements` replaces constants with `$N`
  placeholders for parameterized SQL, so ordinary DML literals are not
  retained. **Utility statements are not normalized**, so a literal
  secret in `CREATE`/`ALTER ROLE … PASSWORD '…'` — or a libpq conninfo
  `password=` inside `dblink` / `postgres_fdw` / `CREATE SUBSCRIPTION …
  CONNECTION` — is retained verbatim by the view (#188).
- **REDACT-R001 (structured credential redaction):** the `query`
  column MUST be passed through the statement-secret redactor before
  the row is persisted or exported (the same pre-NDJSON seam as the FDW
  option redactor), so cleartext never reaches the local store or the
  snapshot. This is **unconditional** — independent of the
  high-sensitivity gate (SIGNALS-R075); a credential must never be
  exportable. Reaffirms **INV-SIGNALS-07**.
- **REDACT-R002 (patterns):** the redactor masks the secret literal
  while preserving the surrounding statement shape:
  - `[ENCRYPTED] PASSWORD '<lit>'` in `CREATE`/`ALTER`
    `ROLE`/`USER`/`GROUP` → `PASSWORD '<redacted>'`.
  - libpq conninfo `password=<val>` / `password '<val>'` (in `dblink`,
    `postgres_fdw`, `CREATE SUBSCRIPTION … CONNECTION`, and user-mapping
    option text) → `password=<redacted>`.
- **REDACT-R003 (no over-redaction):** statements with no credential
  syntax — the overwhelming majority, since DML literals are already
  `$N`-normalized — pass through unchanged, preserving diagnostic value.
  Preserve the following clauses after an empty SQL password assignment
  or a PostgreSQL standard string ending in a literal backslash. Distinguish
  doubled quotes from escapes in `E'…'`, and nested conninfo quoting from
  an empty SQL string. Apply the same handling to activity snippets.
- **Out of scope (bucket 2, #189):** secrets hard-coded into free-form
  code (function/procedure bodies, arbitrary non-credential literals,
  comments) are NOT detected or redacted. This collector guarantees
  redaction only of the structured credential syntax above.

## Invariants

- No Analyzer policy is embedded in the collector SQL.
- Column set is whatever the target exposes — never fixed.
- Read-only query, passes linter.
- `queryid` is stable across samples.
- Deterministic identity ordering (`userid, dbid, queryid, toplevel`);
  no ranking (metric-column `ORDER BY`) and no `LIMIT`/`OFFSET` (#440).

## Failure Conditions

- FC-01: Extension not installed → collector is gated out at the
  pgqueries layer via `RequiresExtension: pg_stat_statements`. No
  row is written to `query_results.ndjson` for this collector.
  `collector_status.json` carries one entry with
  `status = "skipped"` and `reason = "extension_missing"` per
  `specifications/extension-absent-emission.md` (EA-R001). The Elevarq
  Analyzer reads that entry and surfaces the collector as
  `ExtensionUnavailable` (distinct from `CollectorEmpty`). The
  parallel `extension_inventory_v1` collector remains available as
  a cross-check for "which other extensions ARE installed".
- FC-02: Role lacks `pg_read_all_stats` / `pg_monitor` → the query
  returns only rows visible to the current role, which is
  incomplete for workload analysis. Analyzer should cross-reference
  `pg_role_capabilities_v1` (future) before trusting workload
  output.

## Configuration

- Category: extensions
- Cadence: 15m (Cadence15m)
- Retention: RetentionMedium
- Min PG version: 10
- Requires extension: pg_stat_statements
- Semantics: cumulative (see `delta-semantics.md`)
- Enabled by default: yes
- MaxRows: none in Signals

## Sensitivity

Low-to-medium. Structured credential syntax in the `query` text
(`PASSWORD '…'`, conninfo `password=`) is redacted before persistence
(REDACT-R001..R003, INV-SIGNALS-07). Non-credential literals on
unparameterized SQL may still appear and, like secrets hard-coded into
free-form code (bucket 2, #189), are not redacted; the snapshot remains
within the customer site by the deployment-boundary assumption.

## Analyzer requirements unblocked

- `query-latency-regression` — primary evidence.
- `query-concentration-risk` — primary evidence.
- `function-hint-candidate` — combined with a future
  `pg_stat_user_functions_v1`, identifies call-site concentration.
- `io-cost-calibration` — per-query cache-hit ratios supplement the
  database-level cache-hit picture.
