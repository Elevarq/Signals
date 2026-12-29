# Traceability Matrix: Elevarq Signals

## Legend

- **BEHAVIORAL**: Tests exercising actual code behavior (function calls, HTTP requests, data output)
- **STRUCTURAL**: Tests verifying code structure (source scanning, file inspection)
- **INTEGRATION**: Tests requiring live PostgreSQL (build-tag guarded)

Coverage Status values:

- **COVERED**: rule is implemented and has at least one passing test.
- **PLANNED**: rule is design-only at this point; implementation
  and tests land in a phased follow-up. The Test ID column lists
  the test cases the design anticipates.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| R001 | PostgreSQL connection with supplied params | TC-SIG-001 | COVERED | BEHAVIORAL | Connection config validates host/port/dbname/user, application_name, default port |
| R002 | Execute only approved collector queries | TC-SIG-002, TC-SIG-003 | COVERED | BEHAVIORAL | Linter rejects DDL/DML/dangerous functions; accepts valid SELECT |
| R003 | Collect diagnostic data from PG sources | TC-SIG-004, TC-SIG-005 | COVERED | BEHAVIORAL | Catalog contains 9+ required query IDs; sorted output verified |
| R004 | Structured snapshot format (NDJSON) | TC-SIG-006, TC-SIG-007, TC-SIG-023 | COVERED | BEHAVIORAL | Encode/decode roundtrip; compression at 4096 threshold; data types preserved |
| R005 | Snapshot metadata present | TC-SIG-008 | COVERED | BEHAVIORAL | Export produces metadata.json with schema_version, collector fields, RFC3339 timestamp |
| R006 | Package snapshots into ZIP | TC-SIG-009, TC-SIG-024, TC-SIG-128, TC-SIG-129 | COVERED | BEHAVIORAL | ZIP contains required files; omits analyzer-only files; default no-data export is refused (no false-clean, R125); every emitted ZIP carries `collection_status` |
| R007 | No scoring, recommendations, LLM | TC-SIG-010, TC-SIG-011, TC-SIG-012 | COVERED | STRUCTURAL | Source scan confirms no analysis/scoring/LLM modules present |
| R008 | No external AI network calls | TC-SIG-013 | COVERED | STRUCTURAL | Source scan confirms no LLM transport code |
| R009 | Suitable for OSS release | TC-SIG-014 | COVERED | STRUCTURAL | LICENSE present; no proprietary markers in source |
| R010 | Stable CLI with commands | TC-SIG-015 | COVERED | STRUCTURAL | CLI help output includes required commands |
| R011 | HTTP API endpoints (see Appendix A) | TC-SIG-016, TC-SIG-017, TC-SIG-041 | COVERED | BEHAVIORAL | /health 200 no auth; /status fields + no secret fields; /collect/now 202; /export ZIP |
| R012 | Per-query and per-target timeouts | TC-SIG-018 | COVERED | BEHAVIORAL | Default timeouts verified; timeout options override correctly |
| R013 | Three-layer read-only enforcement | TC-SIG-019 | COVERED | BEHAVIORAL + STRUCTURAL | Linter tested (10 cases); session param verified; ReadOnly tx verified |
| R014 | Version and extension filtering | TC-SIG-020 | COVERED | BEHAVIORAL | Extension exclusion/inclusion; sorted output |
| R015 | Cadence-based scheduling | TC-SIG-021 | COVERED | BEHAVIORAL | Duration constants; due-selection behavior; no catch-up |
| R016 | Credentials never cached/exported | TC-SIG-022 | COVERED | STRUCTURAL | No password column in schema; no Password field in storage types |
| R017 | Session read-only guard | TC-SIG-025 | COVERED | BEHAVIORAL + STRUCTURAL | Connection config sets read-only param; verified on acquired connection |
| R018 | Refuse superuser role | TC-SIG-026, TC-SIG-034 | COVERED | BEHAVIORAL | Superuser hard failure blocks; default is blocking |
| R019 | Refuse replication role | TC-SIG-027 | COVERED | BEHAVIORAL | Replication hard failure blocks |
| R020 | Refuse bypassrls role | TC-SIG-028 | COVERED | BEHAVIORAL | BypassRLS hard failure blocks |
| R021 | Read-only transaction enforcement | TC-SIG-025 | COVERED | BEHAVIORAL + STRUCTURAL | Dedicated connection; SET LOCAL timeouts inside transaction |
| R022 | Session timeout enforcement | TC-SIG-029 | COVERED | BEHAVIORAL + STRUCTURAL | Default timeouts; SET LOCAL verified; lock_timeout=5000 |
| R023 | Hard vs soft failure distinction | TC-SIG-030 | COVERED | BEHAVIORAL | Warnings do not block; hard failures do |
| R024 | No secrets in logs/API/export | TC-SIG-031, TC-SIG-041 | COVERED | BEHAVIORAL | DSN redaction; /status excludes secret fields |
| SETTINGS-HBA-REDACT-R001 (#708) | Credential-bearing pg_settings GUC values (primary_conninfo, archive/restore/ssl_passphrase *_command) and pg_hba_file_rules options (ldapbindpasswd/radiussecret) redacted before NDJSON encode — never reach the store/export/S3 (F01, INV-SIGNALS-07) | TestRedactSettingsSecrets, TestRedactSettingsSecrets_NoOpForOtherCollector, TestRedactHBAOptions, TestRedactHBAOptions_NoOpForOtherCollector | COVERED | BEHAVIORAL | `redactSettingsSecretsIfNeeded` + `redactHBAOptionsIfNeeded` (`internal/collector/settings_hba_postprocess.go`) run after queryToMaps, before encode, mirroring the FDW/statement scrubbers; HBA reuses `pgqueries.RedactOptionsArray` (key-name based), array shape preserved; empty GUC value stays empty (presence signal). Spec: `specifications/collectors/pg_settings_v1.md` + `pg_hba_file_rules_v1.md` REDACT-R001. |
| R025 | Actionable error messages | TC-SIG-032 | COVERED | BEHAVIORAL | Error contains remediation guidance |
| R026 | Unsafe override model | TC-SIG-033, TC-SIG-034, TC-SIG-042 | COVERED | BEHAVIORAL | Override option; default false; export metadata with bypass reasons |
| R027 | Configuration via YAML + env vars | TC-SIG-040 | COVERED | BEHAVIORAL | YAML loading, env override precedence, default values |
| R028 | Config file search order | TC-SIG-040 | COVERED | BEHAVIORAL | Defaults applied when no file found |
| R029 | Single-target container mode via env | TC-SIG-040 | COVERED | BEHAVIORAL | SIGNALS_TARGET_* creates target with correct fields and defaults |
| R030 | Config validation at startup | TC-SIG-040 | COVERED | BEHAVIORAL | Validate catches short interval, zero retention, empty fields, multiple secrets, bad durations |
| R031 | Initial forced collection | TC-SIG-037 | COVERED | BEHAVIORAL | First cycle fires immediately; collect_error event proves execution |
| R032 | Overlap prevention | TC-SIG-038 | COVERED | BEHAVIORAL | Rapid CollectNow calls do not block (buffered channel dedup) |
| R033 | Concurrent multi-target collection | TC-SIG-039 | COVERED | BEHAVIORAL | 3 targets with maxConcurrent=2; all 3 attempted; errors per target |
| R034 | Commit failure blocks persistence | TC-SIG-036 | COVERED | STRUCTURAL | Commit error checked; return precedes downstream persistence |
| R035 | Export metadata contract | TC-SIG-042 | COVERED | BEHAVIORAL | Export metadata contains unsafe_mode and dynamic bypass reasons |
| R036 | Persistence guarantees | TC-SIG-043 | COVERED | BEHAVIORAL | Migration creates tables; instance ID stable; retention cleanup; batch insert atomic |
| R037 | Dynamic column capture for version-sensitive views | TC-SIG-044 | COVERED | BEHAVIORAL | pg_stat_statements uses SELECT *; linter accepts; NDJSON preserves all dynamic columns including future/renamed ones |
| R038 | Query failure isolation | TC-SIG-045 | COVERED | BEHAVIORAL + STRUCTURAL | Savepoint isolation in collector; ROLLBACK TO SAVEPOINT on failure; transaction not aborted |
| R039 | Dynamic capture preserves safety model | TC-SIG-046 | COVERED | BEHAVIORAL | Dynamic query passes linter; no write keywords; extension gating preserved |
| R040 | Server identity collection | TC-SIG-047 | COVERED | BEHAVIORAL | Registered, passes linter |
| R041 | Extension inventory | TC-SIG-047 | COVERED | BEHAVIORAL | Registered, passes linter |
| R042 | Checkpoint/bgwriter health | TC-SIG-047 | COVERED | BEHAVIORAL | Registered, passes linter |
| R043 | Long-running transactions | TC-SIG-047 | COVERED | BEHAVIORAL | Registered, passes linter |
| R044 | Lock-blocking chains | TC-SIG-047 | COVERED | BEHAVIORAL | Registered, passes linter |
| R045 | Login roles inventory (no password hashes) | TC-SIG-047 | COVERED | BEHAVIORAL | Registered, passes linter, no pg_authid/password access |
| R046 | Connection utilization | TC-SIG-047 | COVERED | BEHAVIORAL | Registered, passes linter |
| R047 | Planner stats staleness | TC-SIG-047 | COVERED | BEHAVIORAL | Registered, passes linter |
| R048 | pg_stat_statements reset check | TC-SIG-047 | COVERED | BEHAVIORAL | Registered, requires extension, gracefully skipped when absent |
| R049 | Replication slot risk | TC-SIG-048 | COVERED | BEHAVIORAL | Registered, no extension required, graceful empty result when no slots |
| R050 | Replication status/lag | TC-SIG-048 | COVERED | BEHAVIORAL | Registered, graceful empty result when no replicas |
| R051 | Checkpointer stats (PG 17+) | TC-SIG-048 | COVERED | BEHAVIORAL | Registered, MinPGVersion=17 verified, excluded on PG 16 |
| R052 | Vacuum health diagnostic | TC-SIG-048 | COVERED | BEHAVIORAL | Registered, includes dead_pct/xid_age/reloptions, adds value over raw stats |
| R053 | Idle-in-transaction offenders | TC-SIG-048 | COVERED | BEHAVIORAL | Registered, filters for idle-in-txn state, excludes own PID |
| R054 | Database sizes | TC-SIG-048 | COVERED | BEHAVIORAL | Registered, passes linter |
| R055 | Largest relations | TC-SIG-048 | COVERED | BEHAVIORAL | Registered, passes linter |
| R056 | Temp I/O pressure | TC-SIG-048 | COVERED | BEHAVIORAL | Registered, passes linter, no secrets |
| R057 | Schema constraint inventory | TC-SIG-050 | COVERED | BEHAVIORAL | pg_constraints_v1: registered, linter pass, 24h cadence, schema filter, unnest/ordinality multi-column, deterministic order, constraint validity (is_validated from convalidated, #342) |
| R058 | Schema index definitions | TC-SIG-050 | COVERED | BEHAVIORAL | pg_indexes_v1: registered, linter pass, 24h cadence, schema filter, indexdef included, COALESCE tablespace |
| R059 | Column planner statistics | TC-SIG-051 | COVERED | BEHAVIORAL | pg_stats_v1: registered, linter pass, 24h cadence, schema filter, no data samples, n_distinct/correlation included |
| R060 | Column inventory with types | TC-SIG-052 | COVERED | BEHAVIORAL | pg_columns_v1: registered, linter pass, 24h cadence, schema filter, pg_attribute native, format_type, no default text, excludes system/dropped columns |
| R061 | Schema namespace inventory | TC-SIG-053 | COVERED | BEHAVIORAL | pg_schemas_v1: registered, linter pass, 24h cadence, schema filter, pg_namespace + pg_roles join, nspname/nspowner/is_default |
| R062 | View inventory | TC-SIG-054 | COVERED | BEHAVIORAL | pg_views_v1: registered, linter pass, 24h cadence, schema filter, inventory mode (no definition), pg_views source |
| R063 | View definitions | TC-SIG-054 | COVERED | BEHAVIORAL | pg_views_definitions_v1: registered, linter pass, includes pg_get_viewdef definition column, separate from inventory |
| R064 | Materialized view inventory | TC-SIG-055 | COVERED | BEHAVIORAL | pg_matviews_v1: registered, linter pass, 24h cadence, schema filter, inventory mode, ispopulated + hasindexes |
| R065 | Materialized view definitions | TC-SIG-055 | COVERED | BEHAVIORAL | pg_matviews_definitions_v1: registered, linter pass, includes definition column, separate from inventory |
| R066 | Partition topology | TC-SIG-056 | COVERED | BEHAVIORAL | pg_partitions_v1: registered, linter pass, 24h cadence, schema filter, pg_partitioned_table + pg_inherits + pg_get_partkeydef, parent/child with bounds |
| R067 | Trigger inventory | TC-SIG-057 | COVERED | BEHAVIORAL | pg_triggers_v1: registered, linter pass, 24h cadence, schema filter, tgtype bitmask, excludes internal triggers, pg_trigger + pg_proc |
| R068 | Trigger definitions | TC-SIG-057 | COVERED | BEHAVIORAL | pg_triggers_definitions_v1: registered, linter pass, includes pg_get_triggerdef, separate from inventory |
| R069 | Function/procedure inventory | TC-SIG-058 | COVERED | BEHAVIORAL | pg_functions_v1: registered, linter pass, 24h cadence, PG 11+, schema filter, prokind, no body, pg_proc + pg_language |
| R070 | Function body definitions | TC-SIG-058 | COVERED | BEHAVIORAL | pg_functions_definitions_v1: registered, linter pass, PG 11+, includes prosrc as body; HighSensitivity = true on the skip-path under R075 v2 (runs by default; opt-out via `signals.high_sensitivity_collectors_enabled: false` drops it as `status=skipped, reason=config_disabled`) |
| R071 | Sequence inventory and health | TC-SIG-059 | COVERED | BEHAVIORAL | pg_sequences_v1: registered, linter pass, 24h cadence, schema filter, pg_sequences view, 9 output columns |
| R072 | Collector execution status metadata | TC-SIG-060 | COVERED | BEHAVIORAL | collector_status.json: status types (success/partial/skipped/failed), reason categories, JSON shape, deterministic ordering, builder helpers, ZIP integration |
| R073 | Multi-target export correctness | TC-SIG-061 | COVERED | BEHAVIORAL | Target-filtered query runs/results, target-scoped collector_status.json, BuildStatusFromRuns, error classification, GetTargetName |
| R074 | Deterministic ordering | TC-SIG-050..061 | COVERED | BEHAVIORAL | All schema collectors use ORDER BY; collector_status sorted by ID; export ZIP in fixed file order |
| R075 | High-sensitivity collectors: default-on with opt-out (revised 2026-05) | TC-SIG-062 | COVERED | BEHAVIORAL | `signals.high_sensitivity_collectors_enabled` defaults to `true` (collect-everything default). When set to `false`, the opt-out branches per collector via `QueryDef.SensitiveColumns`: redact-path collectors (live `pg_stat_activity`: `long_running_txns_v1`, `blocking_locks_v1`, `idle_in_txn_offenders_v1`, `wraparound_blockers_v1`) keep running with their declared columns NULL-ed at execution time; skip-path collectors (whole-row-sensitive — DDL definitions, sampled-value stats, RLS policies, rewrite rules) are dropped and appear with `status=skipped, reason=config_disabled` (EA-R001). `metadata.json.high_sensitivity_collectors_enabled` records the effective state. |
| R076 | Strict startup config validation | TC-SIG-063 | COVERED | BEHAVIORAL | `ValidateStrict` returns `(warnings, error)`; daemon aborts on hard errors (malformed env ints, duplicate target names, multiple credential sources, non-positive intervals, missing required fields); warnings logged and continue (sslmode=prefer in non-prod, very short intervals) |
| R077 | Atomic collection-cycle persistence | TC-SIG-064 | COVERED | BEHAVIORAL | Query runs, query results, and snapshot row persist in a single SQLite transaction via `InsertCollectionAtomic`; partial state not observable to readers or exports |
| R078 | Audit logging and export metadata | TC-SIG-065 | COVERED | BEHAVIORAL | `audit_event` slog records for startup config validation, per-target collection cycles, and export requests; export `metadata.json` carries signals_version, schema_version, generated_at, instance_id, target_name (when scoped), high_sensitivity_collectors_enabled, collector_status_schema_version; no secrets or query payloads in audit attributes |
| R079 | Operational metrics endpoint | TC-SIG-066 | COVERED | BEHAVIORAL | Optional Prometheus `/metrics` endpoint, off by default, gated by `signals.metrics_enabled`; emits 12 operational counters/gauges/histograms with bounded labels (target, status, reason, error_category); never exposes SQL text, query results, definitions, hostnames, dbnames, usernames, or paths; inherits the API's bearer auth |
| R079 (`signals_instance` label, #408) | Every exposed metric carries a `signals_instance` const label = the daemon `instance_id`, so multi-instance dashboards can group/filter by instance | `TestMetricsCarrySignalsInstanceLabel` (`tests/signals_metrics_test.go`) | COVERED | BEHAVIORAL | Applied via `prometheus.WrapRegistererWith` in `metrics.New(instanceID)`; asserted present on EVERY `signals_*` sample line (vec, unlabelled counter/gauge, and histogram `_bucket`/`_sum`/`_count`). Per-deployment constant → no cardinality widening. |
| R080 | Per-collector export view | TC-SIG-067, TC-SIG-130..137 (`tests/signals_per_collector_export_test.go`) | COVERED | BEHAVIORAL | Optional `per-collector/<query_id>.json` directory in the export ZIP, off by default, gated by `signals.export_per_collector_files`; canonical NDJSON layout remains authoritative. Strict regrouping of the **already-resolved in-scope run set** used by `query_runs.ndjson` / `query_results.ndjson` (issue #322) — never re-queried with a narrower selector, so `--snapshot-id`, `--target-id`, `--all`, `--since`/`--until`, and the R084 default (active targets only, orphans/disabled excluded) all match the canonical files. Grouped by `(target_id, query_id)`, latest-run-wins, so multi-target exports keep target attribution (`per-collector/<target_id>/<query_id>.json`) instead of one target silently winning a `query_id`-only grouping. A missing/corrupt payload for a successful in-scope run **fails the export** (same guard as `query_results.ndjson`), never a success stub. |
| R081 | Version-aware query catalog | TC-SIG-068 | COVERED | BEHAVIORAL | Per-cycle discovery probe (server_version_num, major, extensions, database, current_user); per-major catalog files pg14..pg18 + pg19 placeholder; stable logical collector IDs; output column normalization across majors; PG 18 fixes pg_stat_io_v1 (read_bytes/write_bytes/extend_bytes vs op_bytes) and pg_stat_wal_v1 (wal_writes/wal_syncs vs wal_write/wal_sync); experimental fallback for PG 19 |
| R082 (Phase 1) | Optional target narrowing on POST /collect/now | TC-SIG-069..073 | COVERED | BEHAVIORAL | Empty body unchanged; valid subset accepted; unknown / disabled / empty-array targets → 400 with rejected list; cycle not triggered on any rejection. |
| R082 (Phase 2) | request_id + reason + audit correlation | TC-SIG-074..080 | COVERED | BEHAVIORAL | Optional `request_id` (`^[A-Za-z0-9_-]{1,32}$`) + `reason` (`^[A-Za-z0-9_-]{1,64}$`); ULID generated when absent. New audit events `collect_now_requested` / `collect_now_rejected` / `collect_now_dropped`. `request_id` propagated through `collection_started` / `collection_completed`. `actor=local_operator` invariant — `control_plane` reserved for Phase 3. R078 denylist still in force; no secrets / SQL / payload bodies leak into audit attributes. |
| R082 (Phase 3) | Mode flag + control_plane token + entitlement protocol | TC-SIG-081..092 | COVERED | BEHAVIORAL | Realised by R083 (v0.3.1). Phase 4 (collector profiles, entitlement metadata, status callbacks) remains future work and is out of scope for R083. |
| R083 | Mode B authentication + configuration | TC-SIG-081..092 (`tests/signals_r083_managed_mode_test.go`) | COVERED | BEHAVIORAL | Implemented in v0.3.1. `signals.mode: standalone \| managed` config flag (`internal/config/config.go`); separate `control_plane_token_file`/`_env` with constant-time dual-token comparison and actor derivation in the auth middleware (`internal/api/server.go`). `control_plane` actor only valid in `mode=managed`. Startup validation hard-errors for missing / duplicate / short token, conflicting `_file`+`_env`. Audit-event actor decoration in `internal/safety/audit.go`. |
| R084 | Default export scope = latest run per collector per active target | TC-SIG-093, TC-SIG-121, SE-AC-10 (`TestScheduledExportRetarget`) | COVERED | BEHAVIORAL | Default `signalsctl export` (no flags) returns the latest run of each collector per active target — the row with the largest `collected_at` per `(target_id, query_id)` within the newest snapshot’s captured source and engine — plus the snapshots those runs belong to. Supersedes the interim latest-snapshot-per-target default, which dropped lower-cadence collectors after a high-cadence cycle (issue #5). Full history remains behind `--all`. |
| R085 | Explicit export selectors (`--all`, `--snapshot-id`, `--since`/`--until`, `--target-id`) | TC-SIG-094, TC-SIG-095, TC-SIG-096 | PLANNED | BEHAVIORAL | Operator-driven selectors widen or narrow the R084 default. `--all` and `--snapshot-id` are mutually exclusive (FC-08). Existing `--target-id` and time-range params plumb through unchanged; this rule formalises them in the CLI. |
| R086 | Export metadata extensions: `snapshot_count` + `run_scope` + `ingest_mode` | TC-SIG-097, TC-SIG-098, TC-SIG-122 | PLANNED | BEHAVIORAL | Required `metadata.json` fields: `snapshot_count` (integer ≥ 0, distinct snapshots in the ZIP), `run_scope` (`"latest-per-collector"` for the R084 default \| `"snapshot"` for selector scopes), and `ingest_mode` (`"analyze"` \| `"history_only"`). Operator-driven exports always emit `"analyze"`; `"history_only"` is reserved for R087 backlog replay. |
| R087 | Backlog replay shape (one ZIP per snapshot, ordered, mode-tagged) | TC-SIG-099 | PLANNED | BEHAVIORAL | DESIGN-ONLY in this PR slice. When implemented, a delivery-outage backlog of N pending snapshots replays as N independent ZIPs in `collected_at` ascending order; the first N−1 carry `ingest_mode="history_only"`, the last carries `ingest_mode="analyze"`. |
| R088 | Out of scope: delivery transport for backlog replay | n/a | PLANNED | n/a | Stakes the boundary. Transport (HTTP push, signed upload, mTLS), spool storage shape (column on `snapshots` table vs new `pending_deliveries` table), retry policy, and observability metrics are explicitly deferred to a future spec slice tied to the runtime portion of R082. |
| R089 | UpsertTarget idempotent — return real `targets.id` | TC-SIG-100, TC-SIG-101, TC-SIG-102, TC-SIG-107 | COVERED | BEHAVIORAL | Always SELECT the canonical `targets.id` after the UPSERT; never trust `LastInsertId()`. Closes the v0.3.x drift where AUTOINCREMENT reserved-but-wasted ids leaked into `snapshots.target_id`. |
| R090 | Default scope filters orphaned `target_id` via JOIN | TC-SIG-103, TC-SIG-104, TC-SIG-105, TC-SIG-106 | COVERED | BEHAVIORAL | `GetLatestRunsPerCollector` (the R084 default scope) JOINs `targets` to ignore orphans; the legacy `GetLatestSnapshotsPerTarget` / `GetLatestSnapshotForTarget` helpers carry the same JOIN for any path still using them. `--all` still surfaces orphans for forensics. |
| R091 | Min snapshot interval per logical target (default 60s) | TC-SIG-110..114, TC-SIG-116, TC-SIG-117, TestIntegration_CyclePermissionSkips_DeferredBaseline + integration smoke (`tests/signals_min_snapshot_integration_test.go`, `//go:build integration`) | COVERED | BEHAVIORAL | `min_snapshot_interval` enforced in `collectTarget` before any PG work. First cycle for a target always runs (no prior snapshot). Skip path emits `collection_skipped` audit + writes zero rows. Build-tagged integration smoke exercises the full `Run()` orchestration against a real PG (`SIGNALS_TEST_PG_DSN` gated) so orchestration-layer regressions surface beyond the unit-level decision tests. |
| R092 | Explicit `--force` / `force=true` override | TC-SIG-115 + integration smoke (`tests/signals_min_snapshot_integration_test.go`, `//go:build integration`) | COVERED | BEHAVIORAL | Per-request override bypasses R091 only; `forced=true` recorded in audit. Does not bypass overlap protection (R032), per-query cadence (R015), or safety validation (R013/R018-R020). Integration smoke verifies the forced cycle produces a second snapshot when within the R091 window. |
| R093 | `cluster_identity_v1` collector | TC-CLUSTERID-01..05 (`tests/signals_cluster_identity_test.go`) | COVERED | BEHAVIORAL | Collector registered in `internal/pgqueries/catalog_diagnostics.go`; emits one row per cycle with `inet_server_addr`, `inet_server_port`, `is_in_recovery`, `cluster_name` (NULLIF empty), `server_timezone`, `last_wal_receive_lsn`, `last_wal_replay_lsn`, `postmaster_start_time`. Composite key `(inet_server_addr, inet_server_port, postmaster_start_time)` disambiguates clusters in v1. `system_identifier` is out of scope — see spec § Out of scope. Cadence 6h, RetentionLong. |
| R094 | Export `metadata.json` carries `target_identity` block; per-snapshot identity in `snapshots.ndjson` | TC-SIG-118..123 (`tests/signals_export_target_identity_test.go`) | COVERED | BEHAVIORAL | Single-target exports embed `{host, port, dbname, username}` at the top level of `metadata.json` via `internal/db/db.go::GetTargetIdentity` and `internal/export/export.go::writeMetadata`. Multi-target exports additionally embed `target_identity` per row in `snapshots.ndjson` via `writeSnapshots` (per-target cache to avoid N+1 lookups). Unscoped exports omit the top-level metadata block. Orphan snapshots omit the per-row block when the `target_id` does not resolve (R090 case). Connection identity only — never password / secret-ref / sslmode (INV-SIGNALS-07). |
| R095 | `signalsctl doctor` pre-flight verification | TC-DOC-01..13 + TestCollectorPrerequisitesEngineScope (`internal/doctor/doctor_test.go`, `internal/doctor/export_dest_test.go`) + CLI wiring (`cmd/signalsctl/doctor.go`) | COVERED | BEHAVIORAL | CLI subcommand runs seven independent operator-facing checks (C1 config_valid, C2 store_writable, C3 target_reachable, C4 role_safe, C5 collector_prerequisites, C6 snapshot_freshness, C7 export_dest_writable). Reports union of findings; exit 0 = all OK, 1 = any FAIL, 2 = usage error. JSON output via `--json`; check filter via `--check`. Dependency rules: C4 auto-adds C3; C5 auto-adds C4+C3; C6 has no dependencies (reads daemon SQLite store independently); C7 is daemon-level (export_dest_writable) and independent — diagnoses the scheduled-export destination under the runtime identity (traverse/create/write/rename/remove) with actionable remediation (#882 install optimization). C5 reuses `pgqueries.GatedIDsByReason` to classify each registered collector as available / extension_missing / version_unsupported / config_disabled. C6 reads `db.GetLatestSnapshotTimeByTargetName` and compares against `signals.poll_interval`. Read-only and credential-safe per INV-DOC-01..03. Implementation: `internal/doctor/` + `cmd/signalsctl/doctor.go`. Spec: `specifications/doctor.md`. |
| R096 | `signalsctl connect test` classified connection diagnostic | TC-CONN-01..10 (`internal/conntest/conntest_test.go`) + CLI wiring (`cmd/signalsctl/connect.go`) | COVERED | BEHAVIORAL | Single-target / ad-hoc / multi-target connection diagnostic with classified failure categories (`ok`, `dns`, `tcp`, `tls`, `auth`, `startup`, `role`, `password_resolve`, `config`). Reuses `collector.BuildSafeDSN` (extracted from `internal/doctor` in this slice), `collector.ResolvePassword`, `collector.ValidateRoleSafety`, `collector.RedactError`, `collector.RedactDSN`. Exit 0 / 1 / 2 mirrors R095 semantics via shared `usageError` / `failError` types. INV-CONN-01..04 hold (read-only, no credential leakage, deterministic classification, config-declared output order). Implementation: `internal/conntest/` (classify + run aggregator), `cmd/signalsctl/connect.go` (thin CLI shell). Spec: `specifications/connect-test.md`. |
| R097 | Circuit breaker — per-target backoff + operator pause | TC-CIRC-01..08 + auto-transition tests (`internal/circuit/circuit_test.go`) | COVERED | BEHAVIORAL | Per-target in-memory state machine in `internal/circuit/` (`closed` / `open` / `paused`). Auto: `fail_threshold` consecutive `collectTarget` errors → `open`; `open_cooldown` → back to `closed`. Manual: `signalsctl collect pause/resume` + `POST /collect/pause`/`/collect/resume` set/clear `paused`. Manual priority over auto (INV-CIRC-02). State is held in memory AND persisted across restarts (#455, `RestoreCircuitState`): startup rehydrates persisted `open`/`paused` states, so a restart does NOT reset to `closed` — a paused target stays paused and must be resumed explicitly (INV-CIRC-01, see `specifications/circuit-breaker.md`); audit log also preserves the pause/resume trail. Gating runs in `collectTarget` ahead of R091, so skipped cycle writes zero rows (INV-CIRC-03) with `reason_category` `circuit_open` / `circuit_paused`. `/metrics` exposes `signals_circuit_state{target,state}` gauge with one row per (target, state). Daemon constructs `circuit.NewManager` from `signals.circuit` config + threads it via `collector.WithCircuitManager`. Spec: `specifications/circuit-breaker.md`. |
| R097-B | Circuit breaker — capped exponential open-cooldown backoff (never terminal) | TC-CIRC-09..16 (`internal/circuit/circuit_backoff_test.go`) | COVERED | BEHAVIORAL | The open→closed re-probe interval grows across consecutive open cycles: `effectiveCooldown(N) = min(open_cooldown * 2^(N-1), max_open_cooldown)`, N = consecutive-open epoch (#680). `openEpochs` increments on each `closed→open`; preserved across the cooldown boundary (next cycle is the probe, re-opens at the next level); overflow-guarded + clamped to ≥ base (cap<base misconfig → base). `RecordSuccess` and `Resume` reset `openEpochs → 0` (back to base); `Pause` leaves it (operator-orthogonal). Never terminal — always eventually re-probes (INV-CIRC-05); monotone + capped (INV-CIRC-06). Restored open circuit resumes at `openEpochs = 1` / base, anchored at persisted `since` (epoch not persisted — conservative re-probe-sooner choice). New config `signals.circuit.max_open_cooldown` (`MaxOpenCooldownS`, default 30m; 0 → default; negative rejected by `ValidateStrict`); `open_cooldown` is now the base. Daemon constructs via `circuit.NewManagerWithBackoff`. Spec: `specifications/circuit-breaker.md` (R097-B). |
| R098 | Per-target sensitivity profiles | TC-SENS-01..05 (`tests/signals_sensitivity_profiles_test.go`) | COVERED | BEHAVIORAL | `config.TargetConfig.Collectors` adds optional `profile: default \| restricted \| custom` with `include` / `exclude` lists. Layered AFTER R081 version/extension gates and R075 daemon-wide gate (INV-SENS-01: profiles never widen eligibility). `restricted` drops every `HighSensitivity=true` collector for this target only. `custom` honours `include` allowlist + `exclude` deny-list (ValidateStrict rejects same-ID overlap, FC-20). Filter logic in `pgqueries.FilterParams.{ProfileRestricted, IncludeOnly, Exclude}`; collector wiring in `collector.applyTargetProfile`. Per-target drops surface in `collector_status.json` under `reason=config_disabled` (EA-R001 channel). Spec: `specifications/sensitivity-profiles.md`. |
| SP-R010 (#709 / F02) | Engine-neutral per-target profile enforcement — every engine (PostgreSQL + MySQL/MariaDB/SingleStore wire + ClickHouse native) applies the profile BEFORE executing queries; dropped collectors recorded as skipped/config_disabled (INV-SENS-05) | TestProfileFilterCatalog, TestCollectTarget_WireRestrictedDropsHighSensitivity (mysql/mariadb/singlestore), TestCollectTarget_MySQLCustomIncludeOnlyRunsListed, TestCollectTarget_MySQLInvalidIncludeRunsNone, TestCollectTarget_MySQLCustomExcludeDropsListed, TestCollectTarget_ClickHouseRestrictedDropsQueryLog (`internal/collector/engine_profile_test.go`) | COVERED | BEHAVIORAL | Before SP-R010 only PostgreSQL applied the per-target profile; the MySQL-wire and ClickHouse sessions ran the ENTIRE engine catalog and consulted only the daemon-wide sensitivity flag, so a `restricted` target still ran high-sensitivity collectors (process-list / statement digests / `query_log`) and retained SQL text its profile forbade, and a `custom include` could not constrain cost (INV-SENS-01 breach for non-PG). Fix: engine-neutral `collector.profileFilterCatalog[T]` (`internal/collector/engine_profile.go`) splits each engine's catalog into admitted/dropped with the SAME gate semantics as `pgqueries.Filter`, applied in `collectMySQLWire` + `collectClickHouse` before `Collect`; dropped collectors persist as `skipped`/`config_disabled` via `profileSkippedRuns` (truthful inventory parity with the PG gated-run path). A `custom include` naming only non-existent IDs admits NONE — never a full-catalog fallback. Spec: `specifications/sensitivity-profiles.md` (SP-R010, INV-SENS-05). |
| R099 | Per-class retention | `tests/signals_retention_per_class_test.go` + existing snapshot/runs cleanup tests + `internal/db/retention_atomic_test.go` (FC-23 atomicity) | COVERED | BEHAVIORAL | `signals.retention` structured block adds per-class day counts (short/medium/long). `cleanup()` prunes `query_runs` per class via `db.DeleteQueryRunsOlderThanByClass` joining `query_catalog.retention_class`. Snapshot rows pruned by `max(class_days)` envelope so a snapshot stays alive while any class still needs it. Backward-compat: `signals.retention_days` (flat) and `signals.retention` (structured) are mutually exclusive (FC-21); flat alone behaves identically to today. **Atomic pruning (FC-23, #327):** both retention helpers (`DeleteQueryRunsOlderThan`, `DeleteQueryRunsOlderThanByClass`) wrap the `query_results` delete + `query_runs` delete in ONE SQLite transaction; a failure after the payload delete rolls both back, so retention is a safe producer of INV-SNAP-STATUS-PAYLOAD and cannot re-create the #312 orphaned-success failure. Spec section in `features/signals/specification.md` § Per-class retention (Atomic pruning). |
| R808 | Per-run result-payload cap (`result_too_large` skip) | `internal/collector/result_payload_cap_test.go` (`TestOverResultPayloadCap`) + `TestScheduledPayloadCap` (#1044, TC-SIG-808, all MySQL-wire engines and ClickHouse, SQLite and scheduled ZIP) + `internal/config/max_query_result_bytes_test.go` (default 32 MiB + FC-808 validation) | COVERED | BEHAVIORAL | `signals.max_query_result_bytes` (default 32 MiB; `0` disables) bounds a single run's encoded `query_results` payload. A run whose encoded payload exceeds the cap is recorded `skipped`/`reason=result_too_large` with NO payload (`internal/collector/collector.go`, gated by `overResultPayloadCap`), so one large OLAP result cannot emit a single NDJSON line over the Analyzer's per-line ingest ceiling and fail the whole snapshot (Elevarq/Analyzer#4215). Upholds INV-SNAP-STATUS-PAYLOAD / #312 (not a success without a payload). FC-808: negative value rejected by `ValidateStrict`. Wired via `collector.WithMaxQueryResultBytes` in `cmd/signals/main.go`. Spec: `features/signals/specification.md` § Per-run result-payload cap (R808). |
| R100 | Configuration reload (SIGHUP + POST /reload) | `tests/signals_config_reload_test.go` (5 tests + race) | COVERED | BEHAVIORAL | Daemon supports in-place reload of the runtime-mutable subset of config. Triggers: SIGHUP signal handler in `cmd/signals/main.go` + `POST /reload` endpoint (`internal/api/reload.go`). Both run `config.Load` + `config.ValidateStrict` BEFORE applying — rejected reloads emit `config_reload_rejected` audit and leave running state untouched. On success: `collector.Reload(newTargets)` swaps the target list under `runtimeMu`, closes pools for removed and connection-modified targets, emits per-target add/remove/modify audit events. v1 scope = targets list only; `poll_interval`, `retention`, circuit thresholds remain set-at-construction (documented as future scope in spec § Configuration reload). |
| R130 (#711/F05) | Effective security-policy validation on every config-install path (startup, POST /reload, SIGHUP, doctor C1) — strict + production TLS, under the running immutable env | `tests/signals_reload_tls_policy_test.go` (TestValidateEffective_StartupProdRejectsWeakTLS, _ProdEnvDowngradeAtReloadRejectsWeakTLS, _VerifyWithSystemTrustAccepted (CCF-R008, #1018: no-CA verify modes = system trust, accepted), _ValidProdPasses, _EnvRaiseHonoured, _PropagatesStrictErrors) + `internal/doctor/doctor_test.go` (TestCheckConfigValid_OKOnGoodConfig) | COVERED | BEHAVIORAL | Before R130 only startup ran `ValidateProdTLS`; `POST /reload` (`internal/api/reload.go`), the SIGHUP handler (`cmd/signals/main.go`) and doctor C1 (`internal/doctor/doctor.go`) ran `ValidateStrict` ONLY, so an `env: prod` + password-auth target edited to `sslmode: disable` passed strict validation and was installed as the next live target (HTTP 200 / SIGHUP), defeating the production TLS policy during an ordinary reload. Fix: single authoritative `config.ValidateEffective(runningEnv, cfg)` (`internal/config/config.go`) runs ValidateStrict then ValidateProdTLS under the STRICTEST of (running env captured at startup, edited env) via `strictestEnv`/`envRank` — a reload can raise the env but never lower it, so an insecure-TLS or unsafe-role edit cannot slip past the prod gate by downgrading `env`. All four install paths now call it; rejected reloads emit `config_reload_rejected` (reason `validate_failed`) and leave running state untouched (FC-25). INV-SIGNALS-07 holds across reloads, not only at startup. |
| R100.1 | Connection-identity pool invalidation on reload | `tests/signals_config_reload_test.go` (`TestReload_PoolInvalidatedPerConnectionField` table [Host, Port, DBName, User, SSLMode, SSLRootCertFile, SSLCert, SSLKey, SSLKeyPassphraseFile, AuthMethod, Region, AzureClientID, GCPImpersonateServiceAccount, SecretRef, SecretJSONKey, PasswordFile, PasswordEnv, PgpassFile, MaxCacheTTL], `TestReload_ProfileOnlyChangeKeepsPool`, `TestReload_NewConnectionResolvesWithNewConfig`, `TestConnIdentity_CoversEveryConnectionField`) | COVERED | BEHAVIORAL | Fixes #328. `sameConnection` compared only a subset (host/port/db/user/sslmode + 3 password-source fields) and silently omitted the TLS/credential/cache fields, so a reload that changed only `AuthMethod`, `SecretRef`, cloud-identity selectors, TLS CA/mTLS files, or `MaxCacheTTL` kept the stale pool — and the pool's `BeforeConnect` closure captured the OLD `TargetConfig`, so even future connections resolved the old credential. Fix: `sameConnection` now compares a derived `connIdentity` struct built from the exhaustive pool-affecting field set; `TestConnIdentity_CoversEveryConnectionField` reflects over `TargetConfig` so a new connection/credential field added to config forces a test-time update rather than a silent omission. Profile-only (`collectors`) and `Enabled`-only changes are excluded from the identity and do NOT drop the pool. `internal/collector/collector.go` (`connIdentity`, `sameConnection`, reload path). |
| R100.2 (#715 / F13) | Stale-cycle pool-install prevention: a pre-reload in-flight cycle cannot install or reuse an old-config pool for later current cycles | `internal/collector/pool_generation_test.go` (TestReload_StaleCycleCannotInstallOldConfigPool, TestGetPool_ReusesOnlyOnIdentityMatch) | COVERED | BEHAVIORAL | Distinct from R100.1/#328: a cycle captures its target at cycle start and acquires the pool later, so after reload closes the modified pool a stale cycle's `getPool` re-created the pool from its captured OLD config, which later current cycles reused by name (old host/credential forever). Fix: pools are tagged with their `connIdentity` (`pooledConn`); `getPool` reuses a stored pool ONLY on identity match, and refuses to install a pool for a target whose identity no longer matches the CURRENT config for that name (`currentTargetByName`), returning an error for that stale cycle. The pool a name resolves to always matches the current configuration. Deterministic (no live DB — pgxpool is lazy): install under old, reload to new, assert the stale `getPool(old)` is refused and the current `getPool(new)` installs a new-identity pool. `internal/collector/collector.go` (`pooledConn`, `getPool`, `currentTargetByName`). |
| R105 | Index bloat estimate (`index_bloat_estimate_v1`) | TC-IDXBLOAT-01..10 (`tests/signals_index_bloat_estimate_test.go`) | COVERED | BEHAVIORAL | Sibling of R104 for indexes. Registered in `internal/pgqueries/catalog_index_bloat.go`. One row per non-system `relkind IN ('i','I')` index. Formula: `expected ≈ CEIL(reltuples × (Σ key_avg_width + 8 + 4) / GREATEST(block_size - 24, 1)) × block_size`. Constants differ from R104 (index tuple header 8, item pointer 4, page header 24) to match the index-tuple layout. Width sum is bounded by `pg_index.indnkeyatts` so INCLUDE columns are excluded. Expression-key indexes emit `stats_missing = TRUE` (avg_width lookup via `pg_index.indkey → pg_attribute.attname → pg_stats` can't resolve expression columns). Partitioned-index parents (`relkind = 'I'`) surface with `actual_size_bytes = 0`. System schemas excluded (INV-SIGNALS-12). CTE structure: `page`, `idx_widths`, `base`, `estimated`. No extension dependency. `Cadence6h`, `RetentionMedium`, `Timeout=30s`. Spec: `specifications/collectors/index_bloat_estimate_v1.md`. |
| R104 | Table bloat estimate (`bloat_estimate_v1`) | TC-BLOAT-01..09 (`tests/signals_bloat_estimate_test.go`) | COVERED | BEHAVIORAL | Statistical bloat estimate registered in `internal/pgqueries/catalog_bloat.go`. One row per non-system `relkind IN ('r','m','p')` relation with actual vs expected size, floored `bloat_bytes`, and `bloat_ratio` ∈ [0.000, 1.000] (or NULL when `pg_stats` rows are missing). Formula: `expected ≈ CEIL(reltuples × (23 + 4 + Σ avg_width + 8) / GREATEST(block_size - 24, 1)) × block_size`, page size from `current_setting('block_size')` so non-default compile sizes (4K/16K) work. Adjacent columns surface `n_live_tup` / `n_dead_tup` / `last_autovacuum` from `pg_stat_user_tables` for cross-corroboration. System schemas excluded (INV-SIGNALS-12). CTE structure: `page`, `widths`, `base`, `estimated`. No extension dependency — runs on managed PG (RDS / Aurora / Cloud SQL / AlloyDB / Azure Flex) where `pgstattuple` is unavailable. `Cadence6h`, `RetentionMedium`, `Timeout=30s`. Index-bloat sibling intentionally deferred to a follow-up issue. Spec: `specifications/collectors/bloat_estimate_v1.md`. |
| R103 | Index hygiene summary (`index_health_summary_v1`) | TC-IDXHEALTH-01..08 (`tests/signals_index_health_summary_test.go`) | COVERED | BEHAVIORAL | Single collector registered in `internal/pgqueries/catalog_index_health.go`. One row per non-system index with derived `health_findings` text-array drawn from `{unused, large_unused, invalid, not_ready, redundant, duplicate}`. SQL uses CTEs (`idx_cols`, `idx_meta`) plus two LATERAL self-joins to compute `duplicate_of` (lower-OID twin with identical `column_set` on the same table) and `redundant_with` (strict left-prefix of a larger index on the same table). System schemas excluded (INV-SIGNALS-12). `column_set` ordering matches index definition (uses `pg_index.indkey` ordered by ordinality, bounded by `indnkeyatts` so INCLUDE columns are skipped). Expression indexes emit NULL `column_set` and never match duplicate/redundant. `Cadence6h`, `RetentionMedium`, `Timeout=30s`, `ResultRowset`, no `MinPGVersion`. Spec: `specifications/collectors/index_health_summary_v1.md`. |
| R102 | In-flight operation visibility (`pg_stat_progress_*` family) | TC-PROG-01..07 (`tests/signals_pg_stat_progress_test.go`) | COVERED | BEHAVIORAL | Six collectors registered in `internal/pgqueries/catalog_progress.go` (vacuum / analyze / create_index / cluster / basebackup / copy). Category `progress`, `Cadence5m`, `RetentionShort`, `ResultRowset`, `MinPGVersion: 14`, sensitivity `low`. Empty rowset on quiet clusters is the success state. Column drift handled via `RegisterOverride(17, ...)` and `RegisterOverride(18, ...)` for `pg_stat_progress_vacuum` (PG 17 byte-denominated dead-tuple columns + `num_dead_item_ids` + `indexes_total` + `indexes_processed`; PG 18 added `delay_time`) and `pg_stat_progress_copy` (PG 17 added `tuples_skipped`). Canonical SQL emits the union with NULL stubs; per-major overrides flip which columns are populated. Drift allowlist in `tests/signals_catalog_drift_test.go` covers the SQL-level NULL-stub flip with citation. Spec: `specifications/collectors/pg_stat_progress_family_v1.md`. |
| R101 | Logical replication slot health (`pg_stat_replication_slots_v1`) | TC-RSLOTS-01..05 (`tests/signals_pg_stat_replication_slots_test.go`) | COVERED | BEHAVIORAL | Collector registered in `internal/pgqueries/catalog_survival.go` against `pg_stat_replication_slots` (PG 14+). Emits one row per logical slot with explicit column projection (no `SELECT *`): `slot_name`, `spill_txns`, `spill_count`, `spill_bytes`, `stream_txns`, `stream_count`, `stream_bytes`, `total_txns`, `total_bytes`, `stats_reset`. Category `replication`, `Cadence5m`, `RetentionShort`, `MinPGVersion: 14`. Empty rowset on instances with no logical slots is the success state (INV). On PG < 14 the collector is excluded by R081 dispatch and surfaces in `collector_status.json` with `reason=version_unsupported` via EA-R001. Spec: `specifications/collectors/pg_stat_replication_slots_v1.md`. |
| EA-R001 | Canonical channel: gated collectors → `collector_status.json` | TC-EXTABS-01..05 | COVERED | BEHAVIORAL | Cross-cutter `specifications/extension-absent-emission.md` (status: ACTIVE). Gating implemented in `internal/pgqueries/registry.go::GatedIDsByReason` (extension_missing / version_unsupported / config_disabled); `internal/collector/collector.go` writes the `QueryRun` rows with `status=skipped`. `collector_status.json` schema: `internal/collector/status.go`. Existing tests: `tests/signals_collector_status_test.go`, `tests/signals_post_031_test.go` (H-002). No rows written to `query_results.ndjson` for gated collectors. |
| EA-R002 | `collector_status.json` present in every export ZIP | TC-SIG-009 (`TestExportZIPContainsRequiredFiles`) | COVERED | BEHAVIORAL | `internal/export/export.go::Builder.WriteTo` writes the file unconditionally (INV-SIGNALS-11). Export test asserts presence in the required-files list (`tests/signals_export_test.go`). |
| EA-R004 | Analyzer surfaces per-collector reason via `EvidenceCompleteness` | analyzer-side test | COVERED | BEHAVIORAL | Implemented in the Elevarq Analyzer repo (`~/Projects/Analyzer/internal/analyzer/evidence/completeness.go`). Detectors distinguish `ExtensionUnavailable` / `VersionUnsupported` / `ConfigDisabled` / `CollectorFailed` via the `reason` field exposed on the `Completeness` model. |
| R106 | pg_stat_statements self-filtering + fixed `application_name` | TC-SIG-118, TC-SIG-119, TC-SIG-120 (`tests/signals_conn_test.go`, `tests/signals_pg_stat_statements_filter_test.go`) | COVERED | BEHAVIORAL | Connection `application_name` sourced from `collector.AppName` (single constant); applied via `pgx.ConnConfig.RuntimeParams` in `BuildConnConfig`. `pg_stat_statements_v1` SQL in `internal/pgqueries/catalog.go` joins `pg_database` to scope rows to `current_database()` (`pg_stat_statements.dbid = (SELECT oid FROM pg_database WHERE datname = current_database())`) and applies a `NOT EXISTS` correlated subquery against `pg_stat_activity` to suppress rows attributable to sessions where `application_name = 'signals'` (matching on `userid` ↔ `usesysid` and `dbid` ↔ `datid`). `SELECT *` projection preserved for R037 dynamic-column capture; ID, category, retention class, and `RequiresExtension` unchanged. INV-SIGNALS-16/17/18. |
| R110 | Export consistency + per-call local scope concurrency safety | TC-SIG-138, TC-SIG-139 (`tests/signals_export_consistency_test.go`) | COVERED | BEHAVIORAL | Exports take a shared read lock serialised against destructive retention writes (existing). Request-specific scope (resolved snapshots, resolved run set, snapshot-ID membership map, run-scope label) is **local and immutable for one `WriteTo` call** — carried in a per-call value threaded through every writer, never on the shared `Builder` (issue #323). Two concurrent `WriteTo` calls on the production shared Builder with different selectors (`--snapshot-id`/`--target-id` vs `--all`/default) each contain only their own scope; holds under `go test -race`. The only remaining `Builder` mutable state is set-once construction-time config, read-only for the daemon lifetime. |
| R109 | Disabled/removed targets excluded from default export + `/status`; `targets.enabled` reconciled on startup/reload | TC-SIG-125 | PLANNED | BEHAVIORAL | `GetLatestRunsPerCollector` and the per-target snapshot helpers JOIN `targets` with `t.enabled = 1`; `/status` lists only enabled targets. `ReconcileEnabledTargets(enabledNames)` (called on startup + reload) soft-disables targets disabled-in-config or removed-from-config and re-enables present ones, without deleting snapshots (`--all` still surfaces them). Closes the drift where lazy `UpsertTarget` left a disabled/removed target at `enabled=1`. INV-SIGNALS-20, INV-SIGNALS-14. |
| R108 | Budget-exhaustion completeness: remaining due collectors recorded `skipped`/`budget_exhausted`; cycle `partial`; persistence + savepoint recovery survive elapsed budget | TC-SIG-124 (helpers: `internal/collector/budget_exhaustion_test.go`; live production loop: `internal/collector/budget_exhaustion_live_test.go`, `//go:build integration`, `SIGNALS_TEST_PG_DSN`-gated, runs under `-race`) | COVERED | BEHAVIORAL + INTEGRATION | On per-cycle budget exhaustion the collection loop records a `skipped` run with `reason=budget_exhausted` for every remaining due collector (both budget break points), so `query_runs` rows == due collectors (INV-SIGNALS-19). The read-tx commit + SQLite persistence use a fresh context so an over-budget cycle still persists its complete inventory. **Savepoint recovery (`ROLLBACK TO SAVEPOINT` / `RELEASE`) after a collector's own query fails on the exhausted budget also runs under a bounded fresh context, not the elapsed budget context — otherwise the recovery is rejected on the expired ctx, the cycle aborts before appending the remaining `budget_exhausted` runs, and the whole partial cycle is discarded (#329, the production-path regression lock).** Cycle status is `partial` when any `budget_exhausted` skip occurred. Pure helpers `remainingSkippedRuns` + `cycleStatus` unit-tested; the live integration test forces the target budget to expire during a collector query and asserts M due collectors → M persisted `query_runs` (the attempted one `failed`/`timeout`, the rest `skipped`/`budget_exhausted`), atomic snapshot + payloads, and a `partial` cycle. #329 closes the #8 completeness gap on the production path. |
| R128 | Per-query timeout isolates to one collector: server-side `statement_timeout` set per query to `min(query_timeout, collector.Timeout)`; client query context = that budget + `query_timeout_grace` (strictly greater), so a slow query is cancelled server-side (SQLSTATE 57014) on a LIVE connection and recovered via its savepoint — the target survives and the rest collects | TC-SIG-128 (`internal/collector/query_timeout_recovery_live_test.go`, `//go:build integration`, `SIGNALS_TEST_PG_DSN`-gated, runs under `-race`) | COVERED | BEHAVIORAL + INTEGRATION | Before #671 the server `statement_timeout` was set once per transaction to `query_timeout` and ignored each collector's own (smaller) `Timeout`, while the client per-query context honoured it — so for every collector with `Timeout < query_timeout` the client deadline was strictly shorter than the server timeout, the client cancelled the in-flight query, pgx closed the connection, the per-query `ROLLBACK TO SAVEPOINT` failed on the dead conn, `collectTarget` returned a hard error, and the WHOLE target snapshot was discarded (silently dropped all PostgreSQL data on a busy database — `signals_q_58` in the field). Fix: set the server `statement_timeout` per query to the per-query budget and set the client context to budget + `query_timeout_grace` (default 5s, user-settable), so the server's clean, savepoint-recoverable cancellation always wins; the client context is a backstop for a genuinely wedged connection only. The over-budget collector is recorded `failed`/`timeout` (R012); the target and every other collector persist. The live integration test forces `pg_role_capabilities_v1` (Timeout 5s) past its budget via a `pg_sleep` and asserts the target survives with the slow collector `failed`/`timeout` and other collectors `success` — RED on the pre-fix build (hard error, nothing persisted), GREEN after. |
| R129 (#705/#682/#643) | Mid-cycle connection loss degrades to a PARTIAL snapshot, never a whole-target discard: when a collector query closes the conn and the per-query `ROLLBACK TO SAVEPOINT` (R038) fails on the dead conn, the triggering collector is recorded `failed`, every remaining due collector `skipped`/`connection_lost` (R108-style completeness), the now-impossible tx commit is skipped (read-only preserved, nothing written), and the collected-so-far snapshot persists (`partial`, or `failed` if zero successes) | TC-SIG-143 (`internal/collector/conn_lost_partial_live_test.go`, `//go:build integration`, `SIGNALS_TEST_PG_DSN`-gated, runs under `-race`) | COVERED | BEHAVIORAL + INTEGRATION | GA port of poc #705/#706 to resolve the #682 P0 (healthy loaded PG yielded ZERO data, opaque `reason=internal` on 1.5.0); companion to R128, whose grace margin keeps the client-cancel-closes-conn path rare. Under extreme contention (saturated `db.t4g.small`, Elevarq/timeseries-demo#643) the conn still closes and the savepoint rollback fails on the dead conn; pre-fix (#705) `collectTarget` hard-returned and discarded the whole target every cycle — the RDS/Postgres target went dark after stand-up while healthy collectors' data was thrown away. Fix (`internal/collector/collector.go`): the dead-conn rollback/release sets a `connLost` flag instead of returning; the loop records the failed collector + `remainingSkippedRuns(connection_lost)` + breaks; the commit is skipped on `connLost`; `cycleStatus` counts `connection_lost` like `budget_exhausted`. Live test closes the conn mid-cycle via the `beforeQueryForTest` seam and asserts a partial snapshot persists (earlier `success`>=1, kill collector `failed`, remaining `skipped`/`connection_lost`) — RED pre-fix (hard error, nothing persisted), GREEN after (verified locally: 104 runs, success=39, connection_lost=42). |
| R107 | Collector freshness metadata (`collected_at` + `cadence` + `freshness`) | TestExportCollectorFreshness, TestScheduledMixedCadenceFreshness | COVERED | BEHAVIORAL | TC-SIG-123 (#1041). `collector_status.json` entries carry per-collector `collected_at`, expected `cadence`, and a `freshness` classification (`fresh` ≤ 2× cadence, `stale` > 2× cadence, `never_run` = eligible but no run in scope). Default export enumerates eligible-but-never-run collectors so consumers distinguish current / stale / missing coverage. Pairs with the latest-run-per-collector default scope (R084) and the Analyzer ingest side (Elevarq/Analyzer#907). |
| R111 | Diagnostic DSN values libpq-quoted — no parameter injection via password/field values | TC-SIG-126 (`internal/collector/secrets_test.go`) | COVERED | BEHAVIORAL | `collector.BuildSafeDSN` quotes every string-valued field (wrap in `'…'`, escape `\` and `'`); hostile values (embedded `sslmode=disable host=evil`, quotes, backslashes, whitespace) round-trip as exact literals through `pgx.ParseConfig` without re-targeting the connection or downgrading TLS posture. Production path `BuildConnConfig` unchanged (already `net/url`-escaped). INV-SIGNALS-21. Spec: `features/signals/specification.md` R111; issue #69. |
| R112 | Auth lockout never denies a valid bearer token — limiter gates only the invalid path | TC-SIG-127 (`internal/api/token_auth_lockout_test.go`) | COVERED | BEHAVIORAL | `tokenAuthMiddleware` validates the token (constant-time vs `api.token` / `control_plane_token`) before consulting the per-IP `tokenRateLimiter`; a valid token from a locked-out IP authenticates and clears the IP's failure counter, while invalid/missing tokens over the threshold still get `429` (brute-force throttle preserved). Fixes the shared-IP (NAT / proxy / co-located pod) operator-lockout DoS. INV-SIGNALS-22. Spec: `features/signals/specification.md` R112; issue #68. |
| R114 | TimescaleDB collector family (12 members, category `timescaledb`): detection + capability flags, hypertables, dimensions, chunks (≤5000) + summary, approximate sizes, compression settings/stats, continuous aggregates, jobs/job_stats/job_errors (≤1000) | TC-TSDB-01..11, TC-TSDB-13, TC-TSDB-15 (`tests/signals_timescaledb_test.go`); live scenarios in `tests/signals_timescaledb_integration_test.go` (`//go:build integration`, `SIGNALS_TEST_TSDB_DSN`-gated) | COVERED | BEHAVIORAL + INTEGRATION | Implemented in `internal/pgqueries/catalog_timescaledb.go` (#73). Documented PUBLIC-readable `timescaledb_information` views + `hypertable_approximate_detailed_size()` / `hypertable_compression_stats()` only; no internal catalogs, no exact size functions. Dynamic columns (R037) absorb cross-version view drift. Redact-path sensitivity on `view_definition` / `err_message` (R075). INV-SIGNALS-24. Spec (ACTIVE): `specifications/collectors/timescaledb_family_v1.md`; design: `docs/timescaledb-collectors-design.md`; permissions: `docs/postgres-role.md` § TimescaleDB targets. |
| R115 | Extension-version gating: discovery captures `extversion`; `QueryDef.RequiresExtensionMinVersion` gates under `version_unsupported` (extension_missing keeps precedence); SQLSTATE 42P01/42883 → structured `object_missing` reason; fail-open on unknown/unparsable versions | TC-TSDB-12, TC-TSDB-14 (`tests/signals_extension_version_gate_test.go`) | COVERED | BEHAVIORAL | Implemented in `internal/pgqueries/{discovery,types,registry}.go` + `internal/collector/status.go` classifier; wired through `collector.go` and doctor C5. First consumer: R114 (`RequiresExtensionMinVersion: "2.14"`, detection collector exempt). |
| R113 | Optional API TLS at the daemon (`api.tls_cert_file` / `tls_key_file`); all-or-nothing; min TLS 1.2 | TC-SIG-128 (`tests/signals_api_tls_config_test.go`), TC-SIG-129 (`internal/api/server_tls_test.go`) | COVERED | BEHAVIORAL | `APIConfig.TLSCertFile`/`TLSKeyFile` (+ `SIGNALS_API_TLS_CERT_FILE`/`_KEY_FILE` env overrides); validation hard-errors when exactly one is set (TC-SIG-128). `Server.Start` calls `ServeTLS` with `MinVersion: tls.VersionTLS12` when both are set, plain `Serve` otherwise; HTTPS smoke with a self-signed cert proves the listener negotiates TLS and serves `/health`, plain path unchanged (TC-SIG-129). Closes the cleartext-bearer-token exposure on the Helm `0.0.0.0` bind. Helm: NetworkPolicy `0.0.0.0/0` placeholder fails render when the policy is enabled; NOTES warns on exposed-without-TLS-or-NetworkPolicy. INV-SIGNALS-23. Spec: `features/signals/specification.md` R113; issue #67. |
| R127 | Scheduled per-database file export (#350): when `export_on_collect` + `export_dest` are set, the post-cycle hook writes the latest snapshot for EACH active target as its own export ZIP (`Options{TargetID}`) into `export_dest` — one file per database, never a combined multi-target archive (which a directory-sweeping consumer reads as a single database) | TC-SIG-130 (`TestScheduledExporter_ExportLatest_OneFilePerTarget`), TC-SIG-131 (`TestScheduledExporter_ExportLatest_SingleTargetIsScoped`), TC-SIG-132 (`TestScheduledExporter_ExportLatest_TargetListErrorWritesNothing`), TC-SIG-133 (`TestScheduledExporter_ExportLatest_WriteFailureLeavesNoFile`) + `TestScheduledExporter_exportFilename` (`internal/export/scheduled_test.go`) | COVERED | BEHAVIORAL | `ScheduledExporter.ExportLatest` enumerates targets via `Builder.LatestTargetIDs` (`GetLatestSnapshotsPerTarget`) and writes one target-scoped ZIP each; atomic temp+rename (INV-SIGNALS-R127-ATOMIC — no partial archive); flat unique filename `<instance>-t<targetID>-<ns-UTC>.zip` so same-cycle targets never collide (INV-SIGNALS-R127-UNIQUE); a per-target failure is returned to the collector post-cycle hook (`cmd/signals/main.go` `SetAfterCycle`), which logs and continues so collection is never disrupted. Fixes the multi-database demo collapsing to one database in the Analyzer (Elevarq/Signals#368; timeseries-demo#322). Spec: `features/signals/specification.md` R127. |

## Credential providers — `aws_rds_iam` (#94)

Spec: `features/signals/credential-provider-aws-rds-iam.md` (ACTIVE), deriving from `credential-providers.md` (keystone, #93). Provider dispatch + token cache in `internal/collector/credprovider.go`; AWS minter/region/guidance in `internal/collector/credprovider_aws.go`; `auth_method`/`region` config + validation in `internal/config/config.go`. Unit tests `internal/collector/credprovider_test.go` + `internal/config/authmethod_test.go`; env-gated live smoke `internal/collector/credprovider_live_test.go` (`//go:build integration`, `SIGNALS_INTEGRATION_LIVE=1`).

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| SIGNALS-AUTH-AWS-AC-001 | Token minted, applied as password, `ExpiresAt` ~15m; minter inputs (endpoint/region/db_user) correct | `TestResolveAWSMintsTokenAsPassword` | COVERED | BEHAVIORAL | Fake minter; no real AWS call (NFR003). |
| SIGNALS-AUTH-AWS-AC-002 | Cache reuse within 3m skew; re-mint past ~12m; per-target isolation (distinct cache key) | `TestResolveAWSCacheRefreshAndIsolation` | COVERED | BEHAVIORAL | Fake clock + fake minter; cache key = `ConnIdentity()` + method. |
| SIGNALS-AUTH-AWS-AC-003 | `aws_rds_iam` + any password source → hard startup error naming the target | `TestValidateRejectsAWSWithPasswordSource` | COVERED | BEHAVIORAL | FC-AWS-003; covers `password_file`/`password_env`/`pgpass_file`. |
| SIGNALS-AUTH-AWS-AC-004 | `aws_rds_iam` requires `verify-full` in every env; rejects weaker; accepts verify-full | `TestValidateRejectsAWSWithoutVerifyFull`, `TestValidateAcceptsAWSVerifyFull` | COVERED | BEHAVIORAL | FC-AWS-004 / INV003. |
| SIGNALS-AUTH-AWS-AC-005 | Mint failure → redacted, method-attributable error; no token returned/logged | `TestResolveAWSMintFailure` | COVERED | BEHAVIORAL | FC-AWS-001 + INV002. |
| SIGNALS-AUTH-AWS-AC-006 | Region unresolved → connect-time target-scoped error, minter never called; missing region at startup → warning only (fail-soft) | `TestResolveAWSRegionUnresolved`, `TestValidateWarnsButDoesNotFailOnMissingAWSRegion` | COVERED | BEHAVIORAL | FC-AWS-005; startup warning vs connect-time failure split. |
| SIGNALS-AUTH-AWS-AC-007 | Successful resolution logs metadata (auth_method/region/db_user/expires_at), never the token | `TestResolveAWSLogsMetadataNotToken` | COVERED | BEHAVIORAL | INV002/INV007; log-capture asserts token absent. |
| SIGNALS-AUTH-AWS-AC-008 | Live passwordless connect + read-only snapshot; token re-minted across reconnect crossing the skew | `TestLive_AWSRDSIAMPasswordlessConnectAndRemint` | COVERED | INTEGRATION | `//go:build integration` + `SIGNALS_INTEGRATION_LIVE=1`; real minter, injectable clock forces real re-mint. Not in default CI. |
| SIGNALS-AUTH-AWS-AC-009 | Grant/policy guidance names `GRANT rds_iam TO "<user>"` + `rds-db:connect`, no secret material | `TestAWSGrantGuidance` | COVERED | BEHAVIORAL | `AWSGrantGuidance`. |
| keystone FC001 / NFR003 | Unimplemented `auth_method` → hard error naming bad method + supported set; empty defaults to `password` | `TestValidateRejectsUnsupportedAuthMethod`, `TestEffectiveAuthMethodDefaultsToPassword` | COVERED | BEHAVIORAL | `SupportedAuthMethods` gate; back-compat default. |
| keystone NFR003 (back-compat) | Empty `auth_method` resolves via existing password source, no expiry, minter never called | `TestResolvePasswordPathUnchanged` | COVERED | BEHAVIORAL | Password path unchanged. |

## Credential providers — `azure_entra` (#95)

Spec: `features/signals/credential-provider-azure-entra.md` (ACTIVE), deriving from `credential-providers.md` (keystone, #93). Reuses the shared dispatch + token cache in `internal/collector/credprovider.go`; Azure minter/client-id/guidance in `internal/collector/credprovider_azure.go`; `auth_method`/`azure_client_id` config + validation in `internal/config/config.go`. Unit tests `internal/collector/credprovider_azure_test.go` + `internal/config/authmethod_azure_test.go`; env-gated live smoke `internal/collector/credprovider_azure_live_test.go` (`//go:build integration`, `SIGNALS_INTEGRATION_LIVE=1`).

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| SIGNALS-AUTH-AZURE-AC-001 | Token acquired, applied as password, `ExpiresAt` = token expiry; minter called for the fixed scope | `TestResolveAzureMintsTokenAsPassword` | COVERED | BEHAVIORAL | Fake minter; no real Azure call (NFR003). Scope hard-pinned (INV004). |
| SIGNALS-AUTH-AZURE-AC-002 | Cache reuse within 5m skew; re-acquire past ~70m of a 75m token; per-target isolation (distinct cache key) | `TestResolveAzureCacheRefreshAndIsolation` | COVERED | BEHAVIORAL | Fake clock + fake minter; cache key = `ConnIdentity()` + method (INV003/NFR001). |
| SIGNALS-AUTH-AZURE-AC-003 | `azure_entra` + any password source → hard startup error naming the target | `TestValidateRejectsAzureWithPasswordSource` | COVERED | BEHAVIORAL | FC-AZURE-003; covers `password_file`/`password_env`/`pgpass_file`. |
| SIGNALS-AUTH-AZURE-AC-004 | `azure_entra` requires `verify-full` in every env; rejects weaker; accepts verify-full; missing `azure_client_id` does not warn | `TestValidateRejectsAzureWithoutVerifyFull`, `TestValidateAcceptsAzureVerifyFull`, `TestValidateAcceptsAzureWithClientID` | COVERED | BEHAVIORAL | FC-AZURE-004 / INV003. |
| SIGNALS-AUTH-AZURE-AC-005 | Mint failure → redacted, method-attributable error; no token returned/logged | `TestResolveAzureMintFailure` | COVERED | BEHAVIORAL | FC-AZURE-001 + INV002. |
| SIGNALS-AUTH-AZURE-AC-006 | Identity failure → actionable error naming `azure_client_id` disambiguation; leaves no cached entry; other targets keep resolving | `TestResolveAzureIdentityErrorIsActionableAndIsolated` | COVERED | BEHAVIORAL | FC-AZURE-005; target-scoped, non-fatal to siblings. |
| SIGNALS-AUTH-AZURE-AC-007 | Successful resolution logs metadata (auth_method/scope/db_user), never the token | `TestResolveAzureLogsMetadataNotToken` | COVERED | BEHAVIORAL | INV002/INV007; log-capture asserts token absent. |
| SIGNALS-AUTH-AZURE-AC-008 | Live passwordless connect + read-only snapshot; token re-acquired across reconnect crossing the skew | `TestLive_AzureEntraPasswordlessConnectAndReacquire` | COVERED | INTEGRATION | `//go:build integration` + `SIGNALS_INTEGRATION_LIVE=1`; real minter, injectable clock forces real re-acquire. Not in default CI. |
| SIGNALS-AUTH-AZURE-AC-009 | Guidance names `pgaadauth_create_principal('<user>', ...)` + display-name match note, no secret material | `TestAzureEntraGuidance` | COVERED | BEHAVIORAL | `AzureEntraGuidance`. |
| (design) client-id resolution | `azure_client_id` config wins; else `AZURE_CLIENT_ID` env; else empty (chain default) | `TestResolveAzureClientIDResolution` | COVERED | BEHAVIORAL | Confirmed user-assigned MI disambiguation. |

## Credential providers — `gcp_cloudsql_iam` (#96)

Spec: `features/signals/credential-provider-gcp-cloudsql-iam.md` (ACTIVE), deriving from `credential-providers.md` (keystone, #93). Reuses the shared dispatch + token cache in `internal/collector/credprovider.go`; GCP minter/impersonation/guidance in `internal/collector/credprovider_gcp.go`; `auth_method`/`gcp_impersonate_service_account` config + validation in `internal/config/config.go`. Connection path: direct libpq + `verify-full` (token-as-password), reusing the existing `BeforeConnect` seam — not the Cloud SQL Go Connector. Unit tests `internal/collector/credprovider_gcp_test.go` + `internal/config/authmethod_gcp_test.go`; env-gated live smoke `internal/collector/credprovider_gcp_live_test.go` (`//go:build integration`, `SIGNALS_INTEGRATION_LIVE=1`).

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| SIGNALS-AUTH-GCP-AC-001 | Token acquired, applied as password, `ExpiresAt` = token expiry; minter called for the fixed scope | `TestResolveGCPMintsTokenAsPassword`, `TestEffectiveAuthMethodGCPCloudSQLIAM` | COVERED | BEHAVIORAL | Fake minter; no real GCP call (NFR003). Scope `…/auth/sqlservice.login` hard-pinned (INV004). |
| SIGNALS-AUTH-GCP-AC-002 | Cache reuse within 5m skew; re-acquire past ~55m of a 60m token; per-target isolation (distinct cache key) | `TestResolveGCPCacheRefreshAndIsolation` | COVERED | BEHAVIORAL | Fake clock + fake minter; cache key = `ConnIdentity()` + method (INV003/NFR001). |
| SIGNALS-AUTH-GCP-AC-003 | `gcp_cloudsql_iam` + any password source → hard startup error naming the target | `TestValidateRejectsGCPWithPasswordSource` | COVERED | BEHAVIORAL | FC-GCP-003; covers `password_file`/`password_env`/`pgpass_file`. |
| SIGNALS-AUTH-GCP-AC-004 | `gcp_cloudsql_iam` requires `verify-full` in every env; rejects weaker; accepts verify-full; missing impersonation SA does not warn | `TestValidateRejectsGCPWithoutVerifyFull`, `TestValidateAcceptsGCPVerifyFull`, `TestValidateAcceptsGCPWithImpersonation` | COVERED | BEHAVIORAL | FC-GCP-004 / INV003; direct-libpq path. |
| SIGNALS-AUTH-GCP-AC-005 | Mint failure → redacted, method-attributable error; no token returned/logged | `TestResolveGCPMintFailure` | COVERED | BEHAVIORAL | FC-GCP-001 + INV002. |
| SIGNALS-AUTH-GCP-AC-006 | Identity failure → actionable error naming `gcp_impersonate_service_account`/ADC remediation; leaves no cached entry; other targets keep resolving | `TestResolveGCPIdentityErrorIsActionableAndIsolated` | COVERED | BEHAVIORAL | FC-GCP-005; target-scoped, non-fatal to siblings. |
| SIGNALS-AUTH-GCP-AC-007 | Successful resolution logs metadata (auth_method/scope/db_user), never the token | `TestResolveGCPLogsMetadataNotToken` | COVERED | BEHAVIORAL | INV002/INV007; log-capture asserts token absent. |
| SIGNALS-AUTH-GCP-AC-008 | Live passwordless connect + read-only snapshot; token re-acquired across reconnect crossing the skew | `TestLive_GCPCloudSQLIAMPasswordlessConnectAndReacquire` | COVERED | INTEGRATION | `//go:build integration` + `SIGNALS_INTEGRATION_LIVE=1`; real minter, injectable clock forces real re-acquire. Not in default CI. |
| SIGNALS-AUTH-GCP-AC-009 | Guidance names `gcloud sql users create` + the target role, no secret material | `TestGCPCloudSQLGuidance` | COVERED | BEHAVIORAL | `GCPCloudSQLGuidance`. |
| (design) impersonation resolution | `gcp_impersonate_service_account` handed to the minter when set; else empty (ambient ADC) | `TestResolveGCPImpersonationResolution` | COVERED | BEHAVIORAL | Confirmed per-target service-account impersonation. |

## Credential providers — `secret_store` (#97, #108)

Spec: `features/signals/credential-provider-secret-store.md` (ACTIVE), deriving from `credential-providers.md` (keystone, #93). Backend inference (`SecretBackend`, `ParsedSecretRef`, `InferSecretBackend`, AWS region-from-ARN) in `internal/config/secretref.go`; `auth_method`/`secret_ref`/`secret_json_key`/`max_cache_ttl` config + validation in `internal/config/config.go`. Shared dispatch + per-target cache in `internal/collector/credprovider.go`; the `secretFetcher` seam, fetch/extract/cache/redaction/guidance logic in `internal/collector/credprovider_secret.go`; the production fetchers in `internal/collector/credprovider_secret_aws.go` (AWS Secrets Manager, `GetSecretValue`), `internal/collector/credprovider_secret_ssm.go` (AWS Systems Manager Parameter Store, `GetParameter` with `WithDecryption=true`), `internal/collector/credprovider_secret_azure.go` (Azure Key Vault, `azsecrets.GetSecret` via the default Azure credential chain), and `internal/collector/credprovider_secret_gcp.go` (GCP Secret Manager, `AccessSecretVersion` via ADC). Connection path: direct libpq + `verify-full` (fetched secret applied as password), reusing the existing `BeforeConnect` seam. **All four backends — AWS Secrets Manager (#97), AWS Systems Manager Parameter Store (#157), Azure Key Vault and GCP Secret Manager (#108) — are production-wired**; each `secret_ref` is routed to exactly its backend's SDK and no other (INV005). Each backend supplies no lease/TTL, so reuse between reconnects is governed entirely by the operator's `max_cache_ttl` (INV003). Unit tests `internal/collector/credprovider_secret_test.go` + `internal/config/secretref_test.go` + `internal/config/authmethod_secret_test.go`; env-gated live smoke `internal/collector/credprovider_secret_live_test.go` (`//go:build integration`, `SIGNALS_INTEGRATION_LIVE=1`).

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| SIGNALS-AUTH-SECRET-AC-001 | `secret_store` + `verify-full` + valid `secret_ref` fetches the secret, applies it as the password; no inline password required | `TestResolveSecretStoreFetchesAsPassword`, `TestEffectiveAuthMethodSecretStore`, `TestValidateAcceptsSecretStore` | COVERED | BEHAVIORAL | Fake fetcher; no real cloud call (NFR003). Asserts backend + region `eu-west-1` parsed from ARN. |
| SIGNALS-AUTH-SECRET-AC-002 | Each reference shape selects the right backend (incl. `secretsmanager` vs `ssm` ARN split); an unrecognised shape aborts startup with an actionable error naming the four accepted forms | `TestInferSecretBackendShapes`, `TestInferSecretBackendRejectsUnrecognised`, `TestProductionSecretFetcherRouting` | COVERED | BEHAVIORAL | FC-SECRET-007. Both AWS ARN regions parsed authoritatively (empty-region / non-`parameter` `ssm` ARN rejected). |
| SIGNALS-AUTH-SECRET-AC-002a | Parameter Store fetcher calls `GetParameter` with `WithDecryption=true`; SecureString decrypted & String passthrough applied; ttl is zero; no-value parameter fails | `TestAWSParameterStoreFetcherDecryptsAndAppliesValue`, `TestAWSParameterStoreFetcherNoValueFails`, `TestAWSParameterStoreFetcherPropagatesError` | COVERED | BEHAVIORAL | #157. Fake SSM client; asserts WithDecryption + ARN as `Name`; no real AWS call (NFR003). |
| SIGNALS-AUTH-SECRET-AC-003 | With `secret_json_key` set, the named key's string value is the password; a non-JSON / missing-key / non-string / empty value fails without leaking the raw value | `TestResolveSecretStoreJSONKeyExtraction`, `TestResolveSecretStoreJSONKeyFailuresDoNotLeak`, `TestValidateAcceptsSecretStoreWithJSONKey` | COVERED | BEHAVIORAL | FC-SECRET-003 + INV002; raw value/marker asserted absent from every error path. |
| SIGNALS-AUTH-SECRET-AC-004 | Cache bound = min(vault TTL if present, `max_cache_ttl` if set); neither set → re-fetch every reconnect (rotation pickup); per-target isolation | `TestResolveSecretStoreCacheTTLAndRotation` | COVERED | BEHAVIORAL | INV003/NFR001. 5 subtests: no-bound re-fetch+rotation, vault TTL, `max_cache_ttl`, min-bound, per-target cache-key isolation. Fake clock + fake fetcher. |
| SIGNALS-AUTH-SECRET-AC-005 | `secret_store` + any inline password source → hard startup error naming the target | `TestValidateRejectsSecretStoreWithPasswordSource` | COVERED | BEHAVIORAL | FC-SECRET-005 / INV001; covers `password_file`/`password_env`/`pgpass_file`. |
| SIGNALS-AUTH-SECRET-AC-006 | `secret_store` requires `verify-full` in every env; rejects weaker modes | `TestValidateRejectsSecretStoreWithoutVerifyFull` | COVERED | BEHAVIORAL | FC-SECRET-006 / INV004 (verify-full floor). |
| SIGNALS-AUTH-SECRET-AC-007 | `secret_store` without `secret_ref`, or with an unrecognised one, aborts startup with an actionable error | `TestValidateRejectsSecretStoreWithoutRef`, `TestValidateRejectsSecretStoreWithBadRef` | COVERED | BEHAVIORAL | FC-SECRET-007. |
| SIGNALS-AUTH-SECRET-AC-008 | Fetch error/timeout → redacted, method+backend-attributable error with an actionable IAM hint; no secret returned/logged; other targets keep collecting | `TestResolveSecretStoreFetchErrorIsActionableAndIsolated` | COVERED | BEHAVIORAL | FC-SECRET-001 + INV002; target-scoped, non-fatal to siblings. |
| SIGNALS-AUTH-SECRET-AC-009 | Identity/permission failure → actionable error naming the required grant; no secret leaks | `TestResolveSecretStoreIdentityErrorIsActionable` | COVERED | BEHAVIORAL | FC-SECRET-002 + INV002. |
| SIGNALS-AUTH-SECRET-AC-010 | Successful resolution logs metadata only (auth_method/backend/secret_ref/db_user/ttl_present/json_key_extracted), never the secret | `TestResolveSecretStoreLogsMetadataNotSecret` | COVERED | BEHAVIORAL | INV002/INV007; log-capture asserts secret value absent. |
| SIGNALS-AUTH-SECRET-AC-011 | Live passwordless connect + read-only snapshot using a real vault fetch (required live content) | `TestLive_SecretStorePasswordlessConnect` | COVERED | INTEGRATION | `//go:build integration` + `SIGNALS_INTEGRATION_LIVE=1`; all four production fetchers wired, the `SIGNALS_TEST_SECRET_REF` shape selects which one runs (incl. an `ssm` Parameter Store ARN). Not in default CI. |
| SIGNALS-AUTH-SECRET-AC-012 | Fetch-failure guidance names the exact IAM grant for the inferred backend + workload-identity note, no secret material | `TestSecretStoreGuidanceAWS`, `TestSecretStoreGuidanceParameterStore` | COVERED | BEHAVIORAL | `SecretStoreGuidance`; Secrets Manager path names `secretsmanager:GetSecretValue`, Parameter Store path names `ssm:GetParameter` + `kms:Decrypt`; both name the ARN region. |
| SIGNALS-AUTH-SECRET-AC-013 | Live rotation validation (optional, opt-in): rotate the stored secret, force a re-fetch, reconnect with the new value | `TestLive_SecretStorePasswordlessConnect` | COVERED | INTEGRATION | Opt-in via `SIGNALS_TEST_SECRET_ROTATE=1`; rotation-on-reconnect fully covered in default CI by AC-004's unit cache test. |
| SIGNALS-AUTH-SECRET-INV004 (empty secret) | Empty fetched value (or extracted key) is a hard failure, not an empty password | `TestResolveSecretStoreEmptySecretFails` | COVERED | BEHAVIORAL | FC-SECRET-004. |
| SIGNALS-AUTH-SECRET-INV005 (backend isolation) | Only the inferred backend's SDK is invoked for a target; an unwired backend reports `errSecretBackendUnavailable` (not redacted, carries no secret) | `TestProductionSecretFetcherRouting` | COVERED | BEHAVIORAL | `productionSecretFetcher` routes on `ref.Backend`; AWS Secrets Manager / AWS Parameter Store / Azure / GCP all wired, each ref reaches only its own fetcher; nil guard still returns unavailable. |
| (design) Azure Key Vault URI parse | Key Vault secret URI splits into vault URL + name + optional version; malformed URIs fail without leaking a parsed name | `TestParseAzureKeyVaultRef` | COVERED | BEHAVIORAL | `parseAzureKeyVaultRef`; pure helper feeding `azsecrets.GetSecret`. |

## Credential providers — `mtls` (#98)

Spec: `features/signals/credential-provider-mtls.md` (ACTIVE), deriving from `credential-providers.md` (keystone, #93). The only certificate-kind credential: `Credential.ClientCert` applied to `cfg.TLSConfig.Certificates` in the `BeforeConnect` hook (`internal/collector/collector.go`). Provider + cert loader in `internal/collector/credprovider_mtls.go`; `sslcert`/`sslkey` config + validation in `internal/config/config.go` (encrypted keys unsupported, #654). Unit tests `internal/collector/credprovider_mtls_test.go` + `internal/config/authmethod_mtls_test.go`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| SIGNALS-AUTH-MTLS-AC-001 | Valid cert/key pair loads, applied as certificate kind, `ExpiresAt` = cert `NotAfter`; no password | `TestFileCertLoaderLoadsValidPair`, `TestResolveMTLSCertKindAndExpiry` | COVERED | BEHAVIORAL | In-test self-signed cert; no operator material (NFR003). |
| SIGNALS-AUTH-MTLS-AC-002 | Encrypted key (legacy RFC-1423 + PKCS#8) rejected with a clear "unsupported" message, detected from PEM headers (no decrypt), no key leak | `TestFileCertLoaderEncryptedKeyRejected` | COVERED | BEHAVIORAL | FC-MTLS-003; encrypted keys unsupported (#654) — deprecated stdlib legacy-PEM API removed (SA1019). |
| SIGNALS-AUTH-MTLS-AC-003 | Loader re-reads files each call; rotated cert/key picked up without restart (no cache) | `TestFileCertLoaderRotation` | COVERED | BEHAVIORAL | INV-MTLS-003. |
| SIGNALS-AUTH-MTLS-AC-004 | `mtls` without `sslcert`/`sslkey` → hard startup error naming both fields | `TestValidateRejectsMTLSWithoutCertOrKey` | COVERED | BEHAVIORAL | FC-MTLS-001. |
| SIGNALS-AUTH-MTLS-AC-005 | `mtls` requires `verify-full` in every env; rejects weaker; accepts verify-full | `TestValidateRejectsMTLSWithoutVerifyFull`, `TestValidateAcceptsMTLS` | COVERED | BEHAVIORAL | FC-MTLS-004 / INV-MTLS-004. |
| SIGNALS-AUTH-MTLS-AC-006 | `mtls` + any inline password source → hard startup error (auth is by certificate) | `TestValidateRejectsMTLSWithPasswordSource` | COVERED | BEHAVIORAL | FC-MTLS-005. |
| SIGNALS-AUTH-MTLS-AC-007 | Mismatched pair / non-PEM key → redacted error; key material never in the error | `TestFileCertLoaderMismatchedPair`, `TestFileCertLoaderNonPEMKey` | COVERED | BEHAVIORAL | FC-MTLS-002 + INV-MTLS-001. |

## Guided connect — `signalsctl connect --auto` (#99)

Spec: `features/signals/guided-connect.md` (ACTIVE). Orchestrates the six stages (detect → resolve → diagnose → role-safety → guidance → emit) over the existing credential providers, `conntest`, and `ValidateRoleSafety` (INV003 — reuse, not reimplement). Detection (env-only, no network per NFR001) in `internal/guidedconnect/detect.go`; the injectable-seam orchestrator (`Run`, `GuidanceFor`, `renderTargetBlock`, `appendTarget`) in `internal/guidedconnect/orchestrator.go`. The credential-aware diagnostic is additive: `collector.BuildConnConfigWithCredential` + the exported `collector.CredentialResolver`/`NewCredentialResolver` seam + `conntest.TestConnectionWithResolver` (shared `diagnosePool` tail with the production password-only `TestConnection`, preserving the collector path). `MTLSGuidance` completes the five-method guidance set. CLI wiring in `cmd/signalsctl/connect.go` (`connectAutoCmd`); password fallback prompts only on a TTY, else reports FC006. Unit tests: `internal/guidedconnect/detect_test.go`, `internal/guidedconnect/orchestrator_test.go`, `internal/collector/connbuild_test.go`, `internal/conntest/conntest_test.go` (resolver path), `cmd/signalsctl/connect_auto_test.go`. No cloud/network/DB needed in default CI — all seams are faked.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| SIGNALS-CONNECT-AC001 | A correctly-configured passwordless target connects, passes the read-only safety check, and emits a secret-free `targets:` block | `TestRun_HappyPath_SecretFreeBlock`, `TestBuildConnConfigWithCredential_Password`, `TestBuildConnConfigWithCredential_Certificate` | COVERED | BEHAVIORAL | INV001/INV002; emitted block carries `auth_method` + `sslmode: verify-full`, never a credential. |
| SIGNALS-CONNECT-AC002 | Each documented environment (ambient identity + matching host) proposes the documented `auth_method`; identity-without-host and host-without-identity fall back to password | `TestDetect_Table`, `TestDetect_HostDisambiguatesMultipleIdentities` | COVERED | BEHAVIORAL | Detection threshold = ambient cloud identity AND matching host pattern (NFR001 env-only). |
| SIGNALS-CONNECT-AC003 | More than one cloud identity with a host matching none is reported ambiguous (with notes), never guessed | `TestDetect_Ambiguous`, `TestRun_AmbiguousReported` | COVERED | BEHAVIORAL | FC001; carries disambiguation notes naming `--auth-method`. |
| SIGNALS-CONNECT-AC004 | No secret value is ever printed on any path — success, failure, or guidance | `TestRun_NoSecretEverPrinted`, `TestTestConnectionWithResolver_ResolveFailure`, `TestMTLSGuidance` | COVERED | BEHAVIORAL | INV001; resolver/diagnose detail is redacted; guidance carries no key material. |
| SIGNALS-CONNECT-AC005 | A connect that succeeds but is rejected for a missing grant returns the exact `GRANT`/role guidance for the detected method | `TestRun_MissingGrantGuidance` | COVERED | BEHAVIORAL | FC004; table-driven across all six methods via `GuidanceFor`. |
| SIGNALS-CONNECT-AC006 | An over-privileged role fails the read-only safety check and is reported without emitting a config block | `TestRun_OverPrivilegedRole` | COVERED | BEHAVIORAL | FC005; reuses `ValidateRoleSafety` (INV003); no block on failure. |
| SIGNALS-CONNECT-AC007 | `--write` is dry-run by default; when set it appends a secret-free block to `targets:` (creating the key if absent) and refuses a duplicate `name` | `TestRun_DryRunWritesNothing`, `TestRun_WriteAppendsBlockAndRefusesDuplicate`, `TestRun_WriteCreatesTargetsKey` | COVERED | BEHAVIORAL | Atomic temp+verify+rename; duplicate-name refusal. |
| SIGNALS-CONNECT-AC008 | Every supported `auth_method` has a detection path, a connection path, and method-specific guidance | `TestRun_CoversAllMethods`, `TestMTLSGuidance` | COVERED | BEHAVIORAL | `GuidanceFor` dispatches to the five provider guidance funcs + password fallback. |
| SIGNALS-CONNECT-AC009 | A self-hosted non-TLS + password target onboards non-interactively with `--sslmode=disable` `--password-env`: the password is read from the env var, the diagnostic runs over the chosen sslmode, and the block echoes it — no credential printed | `TestRun_SelfHostedNonTLS_PasswordEnv` | COVERED | BEHAVIORAL | #881; INV005 relaxed for password only; INV001 preserved. |
| SIGNALS-CONNECT-AC010 | With neither `--sslmode` nor `--password-env` set, the diagnostic + emitted block use `verify-full` and the TTY prompt still applies (no regression) | `TestRun_DefaultSSLModeVerifyFull`, `TestRun_PasswordEnvUnsetFallsThrough` | COVERED | BEHAVIORAL | #881; secure default unchanged; unset `--password-env` falls through to FC006, no crash. |
| SIGNALS-CONNECT-AC011 | An invalid `--sslmode` is a usage error naming the valid libpq modes; no connection is attempted | `TestRun_InvalidSSLMode` | COVERED | BEHAVIORAL | #881; validated against the single canonical `config.ValidSSLMode`. |
| SIGNALS-CONNECT-INV004 (single method) | Exactly one auth method per run; an explicit `--auth-method` overrides detection | `TestRun_AuthMethodOverridesDetection` | COVERED | BEHAVIORAL | Override wins over the detector. |
| SIGNALS-CONNECT-FC002 (resolve failure) | An unresolvable credential short-circuits to `password_resolve` with a redacted detail and no dial | `TestTestConnectionWithResolver_ResolveFailure` | COVERED | BEHAVIORAL | INV001; returns before opening a socket. |
| SIGNALS-CONNECT-FC006 (no password source) | Password method with no TTY and no supplied password is reported, never blocks waiting for input | `TestRun_PasswordFallbackNoSource` | COVERED | BEHAVIORAL | Non-interactive by default; prompt only on a TTY. |
| SIGNALS-CONNECT-usage | Missing `--user`/`--host` or an unknown `--auth-method` is a usage error before any detection or dial | `TestRun_RequiresUserAndHost`, `TestConnectAutoCmd_RequiresUser` | COVERED | BEHAVIORAL | Validated up front; CLI maps to `usageError`. |
| R116 (owner-only degrade) | An `OwnerOnlyDegrade` collector that hits 42501 is recorded `skipped/privilege_owner_only` (not failed); the same error on other collectors stays failed; cycle not partial | `TestClassifyQueryFailureOwnerOnlyPermissionDeniedDegradesToSkipped`, `TestClassifyQueryFailureOwnerOnlyNonPermissionStaysFailed`, `TestClassifyQueryFailureNonOwnerPermissionDeniedStaysFailed`, `TestPrivilegeOwnerOnlyIsNotBudgetExhausted`, `TestExtStatDataCollectorsAreOwnerOnlyDegrade`, `TestOrdinaryCollectorIsNotOwnerOnlyDegrade`, `TestOnlyExtStatDataCollectorsAreOwnerOnlyDegrade` | COVERED | BEHAVIORAL | specifications/owner_only_privilege_degradation.md (#200); pg_statistic_ext_data has PUBLIC SELECT revoked. |
| R003 (`pg_hba_file_rules_v1`, #305) | Host-based authentication rules collected one row per `pg_hba.conf` entry from `pg_hba_file_rules`; stable column set across majors (`rule_number`/`file_name` PG16+); config metadata only, not high-sensitivity | `TestPgHbaFileRulesRegistered`, `TestPgHbaFileRulesVersionColumns`, `TestOnlyPgHbaFileRulesIsPrivilegedViewDegrade`, `TestIntegration_CollectorOutputContractAgainstRealPG` | COVERED | BEHAVIORAL + INTEGRATION | specifications/collectors/pg_hba_file_rules_v1.md; transport-security GUCs remain in `pg_settings_v1` (no duplication). |
| #305 (privileged-view degrade) | A `PrivilegedViewDegrade` collector that hits 42501 (view SELECT + function EXECUTE needed; `pg_monitor`/`pg_read_all_settings` insufficient) is recorded `skipped/privilege_restricted` (not failed); non-permission errors stay failed; flag confined to `pg_hba_file_rules_v1`; cycle not partial | `TestClassifyQueryFailurePrivilegedViewPermissionDeniedDegradesToSkipped`, `TestClassifyQueryFailurePrivilegedViewNonPermissionStaysFailed`, `TestClassifyQueryFailureNonPrivilegedViewPermissionDeniedStaysFailed`, `TestPrivilegeRestrictedIsNotBudgetExhausted`, `TestOnlyPgHbaFileRulesIsPrivilegedViewDegrade` | COVERED | BEHAVIORAL | specifications/collectors/pg_hba_file_rules_v1.md (FC-01); distinct from R116 owner-only degrade. |
| R117 (advisory dedup) | A persistent per-cycle advisory is logged once per `(target, collector, kind)` per daemon run, not every poll | `TestWarnOnceDeduplicatesPerTargetQueryKind` | COVERED | BEHAVIORAL | specifications/owner_only_privilege_degradation.md (#200). |
| R118 (export run classification) | Every `query_runs.ndjson` row carries `status`/`reason` verbatim from the persisted columns, so the R116 classification survives the snapshot boundary | `TestExportQueryRunsCarryStatusAndReason`, `TestExportQueryRunsOwnerOnlySkipDistinguishable`, `TestExportQueryRunsUnknownStatusVerbatim` | COVERED | BEHAVIORAL | specifications/export-query-run-status.md (#250); TC-EQRS-01..04. |

## Canonical collector inventory (#252)

Spec: `specifications/collector-inventory.md` (ACTIVE). A committed, machine-readable inventory of registered collector IDs (`specifications/collectors/collector-inventory.json`), generated from the query registry by `cmd/gen-collector-inventory` and held in sync by a CI gate. Gives out-of-module consumers (Workbench catalogue generator, Analyzer WPS-R008 freshness checks) a mechanical view of the wire-name enum — spec filenames diverged from registered IDs (family specs, spec-less IDs), which is how the downstream bundled catalogue went stale at 64 of 99 names (Elevarq/Analyzer#1378, Elevarq/Workbench#765). Implementation: `internal/pgqueries/inventory.go`; tests: `internal/pgqueries/inventory_test.go`; acceptance: `specifications/collector-inventory.acceptance.md`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| R119 (inventory = registry) | Committed inventory lists exactly the registered IDs with their registered categories, no additions or omissions | `TestCollectorInventoryFileInSync`, `TestCollectorInventoryMatchesRegistry` | COVERED | BEHAVIORAL | TC-CINV-01/03; INV-CINV-01. |
| R120 (canonical encoding) | Byte-stable canonical JSON: sorted by name, sorted keys, two-space indent, single trailing newline, no volatile fields | `TestCollectorInventoryCanonicalEncoding`, `TestCollectorInventoryFileInSync` | COVERED | BEHAVIORAL | TC-CINV-02; regeneration of an unchanged registry is a byte-identical no-op. |
| R121 (CI sync gate) | Registry↔inventory drift fails CI naming the missing/extra IDs; malformed committed bytes fail with a parse error | `TestCollectorInventoryDriftIsNamed`, `TestCollectorInventoryMalformedFile`, `TestCollectorInventoryFileInSync` | COVERED | BEHAVIORAL | TC-CINV-04/05. |
| R122 (contract version) | `contract_version` = 1 gates the document schema; changes are deliberate spec amendments | `TestCollectorInventoryCanonicalEncoding` | COVERED | BEHAVIORAL | TC-CINV-02. |
| R123 (#293) | Decision-grade index health (`index_health_summary_v2`) | TC-IHV2-01..14 (`tests/signals_index_health_summary_v2_test.go`) | COVERED | BEHAVIORAL | Additive collector in `internal/pgqueries/catalog_index_health.go`; v1 (R103) unchanged. One row per non-system index with explicit safety/constraint/build state and a versioned semantic structure fingerprint. Usage counters (`idx_scan`/`idx_tup_read`/`idx_tup_fetch`) and state booleans emitted raw — never `COALESCE`d to 0/false (R-IHV2-01). Constraint backing from `pg_constraint.conindid` -> controlled `primary`/`unique`/`exclusion`/`other`; `build_state` from `pg_stat_progress_create_index` (reindex vs build via `left(command,2)='RE'`, avoiding the `CREATE`/`REINDEX` linter keywords) distinguishing active build from `invalid_residue`/`not_ready_residue`. `structure_fingerprint` = `md5` over a name/table-independent normalization of `pg_get_indexdef` plus uniqueness/exclusion facts; `exact_duplicate_of` set only on full fingerprint equality (R-IHV2-05), `prefix_candidate_of` a labelled review candidate, never a drop verdict (R-IHV2-06). System schemas excluded (INV-SIGNALS-12); deterministic order; passes the linter; PG14-18 (live-validated on 14 and 18). Unblocks Elevarq/Analyzer#1596. Spec: `specifications/collectors/index_health_summary_v2.md`. |
| R124 (#294) | Concurrent-DDL capability evidence in `index_health_summary_v2` | TC-IHV2-15 + TC-IHV2-04 (`tests/signals_index_health_summary_v2_test.go`) | COVERED | BEHAVIORAL | Extends R123: `index_health_summary_v2` emits `relation_kind` (controlled `index`/`partitioned_index`/`other`) and a strict `is_partitioned` boolean from `pg_class.relkind` (`'I'` -> partitioned parent index -> `is_partitioned = true`; `'i'` -> ordinary / partition-local -> false). `relkind` is NOT NULL so the fact is always known, never synthesized as false (R-IHV2-08). The analyzer requires `is_partitioned = false` before `DROP INDEX CONCURRENTLY` (unsupported on partitioned indexes; https://www.postgresql.org/docs/current/sql-dropindex.html). Partition-local indexes are distinguished from the partitioned parent. Live-validated on PG18 with a partitioned table + parent index + partition-local indexes + an ordinary index. Required by Elevarq/Analyzer#1596. Spec: `specifications/collectors/index_health_summary_v2.md`. |
| R125 (#340) | No-false-clean export: default scope with no successful data is refused (HTTP 422), never a clean empty ZIP; distinguishes `no_collection_yet` vs `last_collection_failed`; `--all` permissive but marks `collection_status` | `TestExportRefusesDefaultNoData`, `TestExportRefusesDefaultFailedCycle`, `TestExportDefaultWithDataUnchanged`, `TestExportAllScopeMarksCollectionStatus` (`tests/signals_export_falseclean_test.go`) | COVERED | BEHAVIORAL | FC-05/INV-SIGNALS-25. Default no-data export returns 422 + `export_rejected` audit; every emitted `metadata.json` carries `collection_status` (`ok`/`no_collection_yet`/`last_collection_failed`). Composes with Analyzer#1885/#1887 consumer-side guards. TC-SIG-024/127/128/129. |
| R126 (#340) | Persisted last-cycle outcome: a fully-failed cycle (`cycleStatus=failed`) durably records target + failure category + timestamp (no secrets); a later success clears it | `TestFailedCyclePersistsOutcome`, `TestSuccessfulCycleClearsFailedOutcome`, `TestCycleOutcomeCarriesNoSecrets` (`tests/signals_cycle_outcome_test.go`) | COVERED | BEHAVIORAL | INV-SIGNALS-07/25. Migration `005_target_cycle_outcomes.sql`; feeds R125's `last_collection_failed` distinction. TC-SIG-126. |
| R128 (#681) | Operator-visible per-target last error: a fully-failed cycle maps the real error to a specific `FailureReasonCode` (auth 28P01/28000, role 42501, unreachable, TLS, query-timeout; `unknown` last-resort only) and surfaces `/status.targets[].last_error{category,message,at}` with the REDACTED real error text; even on `unknown` the message still carries the redacted error (never invisible); a later success clears it | `TestClassifyFailureReason_MapsRecognizableErrors`, `TestClassifyFailureReason_UnknownIsLastResort`, `TestRedactFailureMessage_ScrubsEmbeddedDSNButKeepsDetail`, `TestUnknownBucketStillCarriesRedactedMessage`, `TestRedactFailureMessage_Caps` (`internal/collector/failure_reason_test.go`); `TestStatusSurfacesAndClearsLastError`, `TestStatusNoLastErrorWhenNeverFailed` (`tests/signals_status_last_error_test.go`) | COVERED | BEHAVIORAL | INV-SIGNALS-07. Migration `008_cycle_outcome_last_error.sql` (additive `reason_code`+`message`); message redacted via `collector.RedactDSN` + embedded-URL scrub, length-capped; metric `reason` label cardinality unchanged (R079). TC-SIG-140/141/142. |

## Collector output-contract verification (#314)

Spec: `specifications/collector-output-contract.md` (ACTIVE), with the
supporting invariants in `features/signals/appendix-a-api-contract.md`
§"Collector output-contract verification (#314)" (INV-OUTPUT-CONTRACT,
INV-CHAR-TEXT-VERIFIED, INV-STATUS-PAYLOAD-VERIFIED). The missing STDD
`tests → artifact` link: a live-PG integration harness that runs the
full collection against a real PostgreSQL carrying representative schema
(parent + child with an unindexed FK), exports a snapshot ZIP via the
production `export.Builder.WriteTo` path, reads it back, and asserts the
per-collector output contract for the catalog/schema collectors. This
locks the #312 internal-`"char"` class permanently — the `contype == "f"`
assertion is RED on pre-#313 uncast SQL and GREEN after. Test:
`tests/signals_collector_output_contract_integration_test.go`
(`//go:build integration`, `SIGNALS_TEST_PG_DSN`-gated); runs in the CI
PG-version matrix 14/15/16/17/18. Acceptance:
`specifications/collector-output-contract.acceptance.md`.

#326 extends the harness to the remaining internal-`"char"` schema
collectors #314 left unexercised: it seeds a partitioned table, a
trigger, and a SQL function and asserts `pg_partitions_v1.partition_strategy`,
`pg_triggers_v1`/`pg_triggers_definitions_v1.tg_enabled`, and
`pg_functions_v1`/`pg_functions_definitions_v1.volatility` decode as
single-char strings (OC-R006). When a superuser DSN
(`SIGNALS_TEST_PG_SUPERUSER_DSN`) provisions the FDW capability it also
seeds a foreign table and asserts `fdw_foreign_tables_v1.relkind == "f"`;
without the capability that leg is a documented skip (OC-R007). This is
test-only — the production normalization already landed in #319/#321.

#316 closes the #314 fast-follow (NFR-02): the per-collector
declared-column assertion (OC-R002) now spans the whole registry, not
only the schema collectors. The declared columns are derived from each
collector's spec `## Output columns` table at test time (a spec parser
+ a family-source map for the definition-mode / MCV variants), so the
assertion can never drift from the spec (INV-07). New cheap fixtures (a
view, materialized view, enum + composite type, RLS policy, extended
statistics, a SET-config function, a user rule) lift the schema
collectors that were previously zero-row into the asserted set. Every
collector that still emits no rows in the test environment is
enumerated in an explicit **zero-row allowlist** with a per-collector
reason — contention (`blocking_locks_v1`, `pg_locks_summary_v1`, …),
in-flight operations (`pg_stat_progress_*`), replication
(`replication_status_v1`, …), uninstalled extensions
(`pg_stat_statements_v1`, `pg_vector_columns_v1`, the `timescaledb_*`
family), privilege the `pg_monitor` role lacks
(`pg_statistic_ext_data_v1` / `_mcv_v1`), a non-default GUC
(`pg_prepared_xacts_v1`), or rare user-only catalog objects
(`pg_operators_v1`, `pg_aggregates_v1`, `pg_casts_v1`,
`pg_collations_v1`, `pg_text_search_v1`, `fdw_user_mappings_v1`) — and a
collector emitting no rows that is NOT allowlisted fails the harness
(OC-R008), so coverage is honest and a newly-added collector cannot
slip through unclassified. The assertions are proven real by a mutation
spot-check: renaming `pg_indexes_v1.indexname`'s SQL alias turns the
sweep RED. No production output-contract violation was found — the
`missing column` hits during development were all spec-parsing artifacts
(definition-mode columns wrongly attributed to inventory collectors, and
the version-variant/scalar collectors), resolved by the family-source
map and the column-dynamic classification, not by weakening any
assertion. Test helper:
`tests/signals_collector_output_contract_columns.go`.

#320 completes the type family the internal-`"char"` bug (#312) belonged
to. `"char"` (OID 18) was one member of a class: pgx maps each
PostgreSQL type to a Go type, `queryToMaps` stores it, and
`encoding/json` serializes it — so a type whose exported JSON form the
Analyzer misreads is a silent contract violation exactly like `char`.
`char` was fixed centrally (#319); #320 **audits and locks the remaining
classes** by exported JSON shape, cross-checked against the live
Analyzer consumer, in a new sibling harness
`TestIntegration_CollectorTypeContractAgainstRealPG`
(`tests/signals_collector_type_contract_integration_test.go`) sharing the
#314/#316/#326 fixture. It was **measured, not guessed** on a live PG
14–18: `numeric`→JSON number (pgx `pgtype.Numeric`; a `NaN` is the
string `"NaN"`), `jsonb`→object (`map[string]any`), arrays→array
(`[]any`), timestamps→RFC3339 string (`time.Time`), `oid`→number
(`uint32`), `bool`→`true`/`false`. **No real mismatch was found** — the
`char` class was uniquely broken (pgx's default `QCharCodec` returns an
integer) whereas every other class has a correct pgx codec, so #320 adds
**no production SQL change**; it is a regression lock (OC-R009) plus an
explicit type-class coverage map (OC-R010). Two nuances measurement
caught that guessing would have missed: (a) the redacted FDW option
columns (`fdw_options`, `server_options`, `foreign_table_options`) are
deliberately rendered `text[]`→`map[string]string` **object** by the
redaction post-processor (a contract the Analyzer ingestion test pins),
so they are asserted as objects; (b) `pg_policies_v1.permissive` is a PG
`text` column ("PERMISSIVE"/"RESTRICTIVE"), correctly a string, not a
bool. `bytea` has no collector column and is recorded not-exercised. The
assertions are proven real by mutation spot-checks (asserting a `bool` as
a number, and a column that emits no non-null value, both go RED). Test
file: `tests/signals_collector_type_contract_integration_test.go`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| OC-R001 (collect against live PG) | Full collection runs against a real PostgreSQL target and exports a snapshot ZIP via the production export path | `TestIntegration_CollectorOutputContractAgainstRealPG` | COVERED | INTEGRATION | `//go:build integration` + `SIGNALS_TEST_PG_DSN`; CI matrix PG 14-18. Not in default unit CI. |
| OC-R002 (declared columns present) | **Every registered collector** (#316 — not only catalog/schema) with a non-empty payload has its spec-derived declared columns (parsed from `specifications/collectors/<id>.md` `## Output columns`, never hand-copied) present in each `query_results` payload object; column-dynamic collectors (`SELECT *`/version-variant/scalar) are row-presence-only | `TestIntegration_CollectorOutputContractAgainstRealPG` | COVERED | INTEGRATION | TC-OC-03; INV-OUTPUT-CONTRACT/INV-07; #316. Mutation-verified RED on a renamed `pg_indexes_v1.indexname` alias. |
| OC-R003 (char-type is text) | Internal-`"char"` columns (`contype`/`relkind`/`relpersistence`/`provolatile`/`prokind`) decode as single-char strings; seeded FK yields `contype == "f"` | `TestIntegration_CollectorOutputContractAgainstRealPG` | COVERED | INTEGRATION | TC-OC-01/02; INV-CHAR-TEXT-VERIFIED; the #312 regression lock. Also caught + fixed an uncast `pg_class_storage_v1.relpersistence` residual. |
| OC-R004 (status↔payload joinable) | Every exported `status=success`/`row_count=N` run has exactly one joinable payload with N objects | `TestIntegration_CollectorOutputContractAgainstRealPG` | COVERED | INTEGRATION | TC-OC-04; INV-STATUS-PAYLOAD-VERIFIED; end-to-end proof of INV-SNAP-STATUS-PAYLOAD (#312). |
| INV-SNAP-STATUS-PAYLOAD (retention producer, #327) | Retention cleanup deletes a run's payload + its run row atomically; a failure after the payload delete leaves BOTH tables intact, so no `success` run is ever stripped of its joinable payload | `internal/db/retention_atomic_test.go` (`TestDeleteQueryRunsOlderThan_AtomicOnSecondStepFailure`, `TestDeleteQueryRunsOlderThanByClass_AtomicOnSecondStepFailure`, `TestDeleteQueryRuns*_InvariantHoldsAfterCleanup`) | COVERED | BEHAVIORAL | FC-23; failure-injection proving the transaction rolls back both deletes on a second-step failure; post-cleanup asserts every remaining `success` run has exactly one joinable payload with `row_count` rows. Covers both the legacy flat helper and the per-class production helper. |
| OC-R005 (char-type normalized at connection boundary) | OID 18 decodes as text for ALL collectors via a pooled-connection type registration; the columns #313 missed — `relkind` (`catalog_bloat_v1`/`catalog_index_bloat_v1`/`fdw_*_v1`), `provolatile`/`volatility` (functions), `attidentity` (identity, `""` when non-set) — decode as strings, never JSON numbers | `TestIntegration_CollectorOutputContractAgainstRealPG` | COVERED | INTEGRATION | TC-OC-06; INV-04; the #319 central-fix regression lock (root cause of Elevarq/Analyzer#1871). |
| OC-R006 (char sweep covers remaining schema collectors) | The char whitelist includes the aliases `partition_strategy` (`pg_partitions_v1`), `tg_enabled` (`pg_triggers_v1`/`pg_triggers_definitions_v1`), `volatility` (the **output alias** of `provolatile` in `pg_functions_v1`/`pg_functions_definitions_v1`), and `attidentity`; a seeded partitioned table, trigger, and function make each collector emit a single-char string for its aliased char column, never a JSON number | `TestIntegration_CollectorOutputContractAgainstRealPG` | COVERED | INTEGRATION | TC-OC-07; INV-05; regression-locks #319 across the schema collectors #314 missed (#326). |
| OC-R007 (FDW char capability-gated) | When a superuser DSN provisions `postgres_fdw` + a foreign server + `GRANT USAGE`, a seeded foreign table makes `fdw_foreign_tables_v1` emit `relkind == "f"` (single-char string, never a number); absent the capability the FDW fixture + assertion are skipped with a documented reason and every other assertion still runs | `TestIntegration_CollectorOutputContractAgainstRealPG` | COVERED | INTEGRATION | TC-OC-08; INV-05/INV-06; capability-gated FDW leg of #326. |
| OC-R008 (no silent coverage gap) | Every registered collector is accounted for: rows-asserted (OC-R002), column-dynamic row-presence, or zero-row allowlisted with a documented reason; a collector emitting no rows that is NOT allowlisted fails the harness naming it; a coverage report enumerates the asserted count + the not-exercised allowlist | `TestIntegration_CollectorOutputContractAgainstRealPG` | COVERED | INTEGRATION | TC-OC-09; INV-07; #316. Local PG-17 run: 55/100 declared-column-asserted + 2 column-dynamic row-presence; 43 not-exercised (allowlisted with reasons). |
| OC-R009 (type classes land in Analyzer-expected JSON form) | Each audited PostgreSQL type class beyond internal-`"char"` (numeric→number, jsonb→object, array→array, FDW-option→object, timestamp→RFC3339 string, oid→number, bool→`true`/`false`) is asserted against the exported ZIP read back through `encoding/json`, exercised by a seeded non-null value; a NaN numeric is the string `"NaN"` (documented exception); a wrong shape or a vacuous (no non-null) assertion fails the harness | `TestIntegration_CollectorTypeContractAgainstRealPG` | COVERED | INTEGRATION | TC-OC-10; INV-08; a separate monitor observes all three seeded ANALYZE timestamps before one collection, including on PG14 with a pre-ANALYZE statistics snapshot (#1057); the #320 type-fidelity regression lock (general case of the #312 `contype` bug). Cross-checked vs the live Analyzer consumer (`toFloat64`/`relidToInt64`, `map[string]any` jsonb parsing, `[]any` array coercion, RFC3339 time.Parse, `asBool`). Mutation-verified RED on a `bool`-as-number assertion and a no-such-column vacuous assertion. FDW-option-object leg is capability-gated (superuser DSN). |
| OC-R010 (no silent type-class gap) | Every audited type class is accounted for: ≥1 seeded asserted combination, or a recorded not-exercised reason (`bytea` — no collector column; `regclass-text` — only on capability-gated collectors); a class with zero asserted combinations and no reason fails the harness; a per-class coverage report is logged | `TestIntegration_CollectorTypeContractAgainstRealPG` | COVERED | INTEGRATION | TC-OC-11; INV-08; #320. Local PG-18 run (FDW capability present): numeric/oid/timestamp/bool/array 5 each, jsonb 3, fdw-option-object 3 asserted; bytea + regclass-text not-exercised. PG-15 run (no FDW): fdw-option-object not-exercised (capability gate), rest asserted. |

## Built-Image Smoke (`specifications/built-image-smoke.md`, #421)

Post-build smoke that runs the **built container image** against a real
PostgreSQL through the actual collect → export path (Release Protocol
Gate A step 4; umbrella elevarq-website#529). Harness:
`scripts/smoke-built-image.sh`; wired into `.github/workflows/ci.yml`
(`built-image-smoke`, every PR) and `.github/workflows/release.yml`
(`built-image-smoke`, a gate the `publish` job `needs`). Acceptance:
`specifications/built-image-smoke.acceptance.md`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| BIS-R001 (smoke the built image) | The smoke exercises the built container image (entrypoint, baked `signals`/`signalsctl`, non-root user, `/data` volume), never a source-built binary | TC-BIS-01, TC-BIS-03 | COVERED | INTEGRATION | `scripts/smoke-built-image.sh` runs `SIGNALS_SMOKE_IMAGE`; caller builds the image so the smoke tests exactly the artifact under test. |
| BIS-R002 (real dependency) | The target is a real PostgreSQL instance; no mocks stand in for the DB | TC-BIS-01 | COVERED | INTEGRATION | Ephemeral `postgres:16-alpine` seeded from `examples/init.sql`. |
| BIS-R003 (real collect → export path) | The smoke drives `signalsctl collect now --force` then `signalsctl export`, not a synthetic subset | TC-BIS-01 | COVERED | INTEGRATION | Same commands as the operator-gated AWS live smoke. |
| BIS-R004 (well-formed snapshot) | The exported ZIP is non-empty and (where `unzip` is available) contains `metadata.json` and a `collector_status.json` payload | TC-BIS-01, TC-BIS-02 | COVERED | INTEGRATION | Guards against a false-clean export (R006/R125). |
| BIS-R005 (runs on every PR) | The smoke runs on every pull request so a regression fails on the introducing PR | TC-BIS-04 | COVERED | INTEGRATION | `built-image-smoke` job in `ci.yml`. |
| BIS-R006 (release gate) | The release `publish` job depends on the smoke; a failing smoke blocks publish | TC-BIS-04 | COVERED | INTEGRATION | `publish: needs: [..., built-image-smoke]` in `release.yml`. |
| BIS-R007 (self-contained + cleanup) | The smoke needs no cloud/AWS and tears down every container, network, and temp file on exit | TC-BIS-05 | COVERED | INTEGRATION | `trap cleanup EXIT` removes both containers, the network, and the temp dir. |
| BIS-R008 (release-identity surfaces) | The built image reports its injected version identically across the CLI, OCI label, snapshot `metadata.json` and the signed `manifest.json` — never the `dev`/`unknown` fallback (#951) | TC-BIS-06, TC-BIS-07 | COVERED | INTEGRATION | `scripts/smoke-built-image.sh` asserts `signalsctl version`, the `org.opencontainers.image.version` label, and `signals_version` in metadata + the signed manifest; `ci.yml` BIS build sets `SIGNALS_SMOKE_EXPECT_VERSION`. |

## Store Schema Version (`specifications/store-schema-version.md`, #502)

Explicit store schema identity + forward-only / no-downgrade /
fail-closed-on-newer-store policy for `/data/signals.db`. The binary's
schema ceiling is derived from its embedded migration set
(`internal/db/migrations.go`); a guard in `Migrate`
(`internal/db/schema_version.go`, `checkNotNewer`) reads the
`schema_migrations` ledger and refuses — with a typed `*SchemaNewerError`
(`errors.Is(err, ErrSchemaNewer)`) — if the store records a migration the
binary does not ship. Acceptance:
`specifications/store-schema-version.acceptance.md`. Tests:
`internal/db/schema_version_test.go` (package `db`, normal `go test -race`).

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| R-SCHEMA-01 (explicit max known schema identity) | The binary's schema ceiling is the sorted-max of its embedded migration filenames (`MaxKnownMigration`); no hand-maintained version constant that can drift | TC-SCHEMA-01, TC-SCHEMA-05 | COVERED | BEHAVIORAL | `internal/db/schema_version.go`; derived from `MigrationFilenames`. |
| R-SCHEMA-02 (guard before apply/use) | Before applying any migration or using the store, `Migrate` reads the ledger inside the startup-time entry point, after ensuring the ledger table exists | TC-SCHEMA-03, TC-SCHEMA-05 | COVERED | BEHAVIORAL | `checkNotNewer` called in `Migrate` before the forward-apply loop. |
| R-SCHEMA-03 (typed fail-closed error) | If any recorded ledger filename is not in the embedded set, `Migrate` returns `*SchemaNewerError` (`errors.Is` = `ErrSchemaNewer`) naming stored-max, binary-max, and recovery guidance | TC-SCHEMA-05, TC-SCHEMA-08 | COVERED | BEHAVIORAL | RED→GREEN pin; mutation-verified RED (`Migrate accepted a newer store`). |
| R-SCHEMA-04 (refusal is non-destructive) | On refusal no migration is applied, nothing mutated/recreated/truncated/discarded; the store is left exactly as found | TC-SCHEMA-05, TC-SCHEMA-08 | COVERED | BEHAVIORAL | Ledger byte-compared before/after; future row still present. |
| R-SCHEMA-05 (legacy adopted, not refused) | A store with no `schema_migrations` table (or an empty ledger), and an empty DB, is adopted by the forward path, never treated as newer | TC-SCHEMA-01, TC-SCHEMA-02 | COVERED | BEHAVIORAL | Both legacy variants + fresh store. |
| R-SCHEMA-06 (forward-only chain preserved) | Migrations stay embedded, sorted, each in its own transaction advancing the ledger only after DDL commits; migration errors propagate; no downgrade migrations | TC-SCHEMA-04, TC-SCHEMA-06, TC-SCHEMA-07 | COVERED | BEHAVIORAL | Existing atomic `applyMigration` unchanged; older store migrates forward. |
| R-SCHEMA-07 (policy documented) | Forward-only / no-downgrade / fail-closed / backup-before-upgrade recovery documented | — | COVERED | DOC | `specifications/store-schema-version.md` (Purpose, Rules, Rollback/recovery); `SchemaNewerError` message carries operator guidance. |
| R-SCHEMA-08 (#710 / F03 — cross-branch ledger equivalence) | A production store (ledger ends at `007_cycle_outcome_last_error.sql`) is ADOPTED by the POC/2.0 binary (embedded `008` = same DDL), not refused as newer; the new `007_snapshot_engine.sql` applies, `008` is recorded ledger-only (no duplicate `ADD COLUMN`); genuinely-newer migrations still refused | TestSchemaVersion_ProductionLedgerReconciles, TestSchemaVersion_ReconcileIdempotent, TestSchemaVersion_EquivalenceDoesNotAcceptGenuinelyNewer (`internal/db/migration_reconcile_test.go`) | COVERED | BEHAVIORAL | Explicit append-only `migrationEquivalents` map (`internal/db/migration_equivalents.go`) `{008_cycle_outcome_last_error.sql: [007_cycle_outcome_last_error.sql]}`. `checkNotNewer` consults `recognizedLedgerFilenames` (embedded ∪ equivalents) so the legacy name is not unknown; `Migrate` loads the ledger once and, before applying a migration a recorded equivalent already applied, calls `recordMigrationReconciled` (idempotent `INSERT OR IGNORE`, no DDL). Fixture built from the REAL released DDL (001..006 + prod-007 == embedded-008 DDL), not a self-prefix. Non-destructive: the historical ledger row is preserved (INV-SCHEMA-02/06). |
| INV-SCHEMA-01 (no older-on-newer) | No code path lets an older binary read or write a newer store | TC-SCHEMA-05, TC-SCHEMA-08 | COVERED | BEHAVIORAL | Guard runs before the forward-apply loop and before any store use. |
| INV-SCHEMA-02 (refusal non-destructive) | A refused store is byte-for-byte as opened | TC-SCHEMA-05, TC-SCHEMA-08 | COVERED | BEHAVIORAL | Ledger equality assertion across refusal (incl. repeated calls). |
| INV-SCHEMA-03 (forward-only) | Store never downgrades; no reverse migrations; only missing migrations applied | TC-SCHEMA-04, TC-SCHEMA-07 | COVERED | BEHAVIORAL | Forward-apply only; no downgrade path exists. |
| INV-SCHEMA-04 (atomic per-migration ledger advance) | A migration's ledger row advances only after its DDL commits; crash mid-upgrade is resumable | TC-SCHEMA-06, TC-SCHEMA-07 | COVERED | BEHAVIORAL | Failure rolls back DDL + ledger insert together; prefix-ledger resume. |
| INV-SCHEMA-05 (no credential in store) | The schema-version work introduces no credential value into `signals.db` (reaffirms INV-SIGNALS-07 / INV-DUR-04) | — | COVERED | DOC | Reaffirmation of the tested INV-SIGNALS-07 / INV-DUR-04; the guard is ledger-read only and writes no meta/credential (no dedicated test). |

## Populated vPREV→vNEXT Upgrade Gate (Elevarq/Signals#504)

Spec: `specifications/populated-upgrade-gate.md`.
Acceptance: `specifications/populated-upgrade-gate.acceptance.md`.

A populated vPREV → vNEXT upgrade regression gate — NOT a fresh-install test
and NOT a same-version restart. A representative store is built at an EARLIER
embedded migration state (a strict prefix of `MigrationFilenames()`) with real
instance identity + collection history + cadence watermarks + cycle outcomes +
by-reference config, then upgraded through the REAL mechanism (`db.Open` →
`store.Migrate()` forward). The deep lifecycle proof lives in
`tests/signals_populated_upgrade_test.go`
(`TestPopulatedUpgrade_StateSurvivesVPrevToVNext`, package `tests`, normal
`go test -race` job — no live PostgreSQL / cloud). State semantics are
deployment-independent, so a single deep test is the primary proof for every
deploy mode; the per-mode mapping is structural
(`TestPopulatedUpgrade_ContainerDataPathDurable` here + the retained #501
guards in `tests/data_durability_test.go` for Helm PVC + cloud volume retain).
Additive — fresh-install coverage is retained.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| R-UPG-01 (genuine strict-prefix vPREV) | The vPREV store is built by applying a strict prefix of the embedded set via the real atomic path, never hand-written full schema | TC-UPG-01 | COVERED | BEHAVIORAL | `buildVPrevStore` applies `MigrationFilenames()[:len-1]` via `ApplyMigrationSQL`; pre-upgrade ledger asserted a strict subset with no unknown filename. |
| R-UPG-02 (representative populated fixture) | Fixture carries identity, ≥2 snapshots + runs + a results payload, watermarks, a cycle outcome, and a by-reference secret | TC-UPG-01..07 | COVERED | BEHAVIORAL | `upgradeFixture`: `instance_id`, two cycles, `query_results`, `aws-rds-iam`/ARN ref. |
| R-UPG-03 (real upgrade mechanism) | Upgrade is `db.Open` + `store.Migrate()` forward, not hand-run migration SQL in the assertion path | TC-UPG-02..06 | COVERED | BEHAVIORAL | The deep test opens the vPREV file with the current binary and calls `Migrate()`. |
| R-UPG-04 (before/after assertions) | Asserts same identity; preserved history counts + payload; preserved watermark + continue; ledger advanced; post-upgrade insert + suffix capability; no credential; no empty-init | TC-UPG-02..07 | COVERED | BEHAVIORAL | RED-verified: injected state-wipe → B2/B3/B7 fail; injected ledger no-op → B5 fails. |
| R-UPG-05 (structural deploy-mode mapping, no per-cloud re-run) | Deploy-mode mapping reuses/extends the #501 guards; the deep proof is not re-run per cloud | TC-UPG-08 | COVERED | STRUCTURAL | `TestPopulatedUpgrade_ContainerDataPathDurable` (container/Compose named volume) + retained `TestDataDurability_*` (Helm PVC, cloud volume retain). |
| R-UPG-06 (fresh-install retained) | The gate is additive; fresh-install / schema-version / durability-continuity tests are unmodified | TC-UPG-09 | COVERED | REGRESSION | No existing test file touched; full `go test -race ./...` stays green. |
| R-UPG-07 (CI gate, no external deps) | Runs under the existing `test` gate (`go test -count=1 -race ./...`); no credential / PostgreSQL / cloud | TC-UPG-02..07 | COVERED | STRUCTURAL | Store-level test collected by the `test` gate; `scripts/preflight.sh test` runs it. |
| R-UPG-08 (built-image check documented as not cheaply feasible) | A populated-upgrade built-image check is not cheaply feasible; deep Go test + structural guards are the equivalent proof, documented | — | COVERED | DOC | `specifications/populated-upgrade-gate.md` "Test pyramid rationale"; built-image smoke (fresh install) retained unchanged. |
| INV-UPG-01 (state survives + continues) | Identity, history, watermarks survive the upgrade; next collection continues incrementally | TC-UPG-02, TC-UPG-03, TC-UPG-04 | COVERED | BEHAVIORAL | Upgrade-time form of #501 INV-DUR-02; next cycle strictly after the watermark. |
| INV-UPG-02 (forward-only ledger advance, no empty-init) | Ledger advances forward-only by exactly the missing migrations; prefix rows unchanged; no empty-init over populated data | TC-UPG-05, TC-UPG-07 | COVERED | BEHAVIORAL | Post-upgrade ledger == embedded set; prefix `applied_at` unchanged; counts non-zero. |
| INV-UPG-03 (no credential in store) | Upgrade introduces no credential value; targets persist only by-reference secret identifiers | TC-UPG-07 | COVERED | BEHAVIORAL | No credential-like meta key; `secret_ref` is an ARN, no password/token substring. |
| INV-UPG-04 (additive) | Upgrade gate is additive; fresh-install coverage retained and unmodified | TC-UPG-09 | COVERED | REGRESSION | Full suite green with pre-existing tests untouched. |

## #491 — Cron-scheduled collection anchor

Spec: `specifications/scheduled-collection-anchor.md` (ACTIVE). Tests in
`internal/schedule/schedule_test.go`, `internal/config/schedule_config_test.go`,
`internal/collector/scheduled_run_test.go`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| R-SCHED-01 | Parse standard 5-field cron; invalid fails validation | TestSchedule_NewRejectsInvalid, TestScheduleConfig_RejectsBadCron | COVERED | BEHAVIORAL | `cron.ParseStandard`; bad expr is a hard config error. |
| R-SCHED-02 | Timezone resolves via IANA db; empty = UTC | TestSchedule_NextDailyUTC, TestSchedule_NextWithTimezone, TestScheduleConfig_RejectsBadTimezone | COVERED | BEHAVIORAL | UTC default; `Europe/Amsterdam` DST-aware; unknown tz rejected. |
| R-SCHED-03 | Jitter parses as duration and must be >= 0 | TestScheduleConfig_RejectsNegativeJitter, TestScheduleConfig_JitterStringParsed | COVERED | BEHAVIORAL | `parseFlexDuration` (#490 grammar); negative rejected. |
| R-SCHED-04 | Scheduled mode does no baseline, arms no ticker | TestRunScheduled_NoBaselineButOnDemandRuns | COVERED | BEHAVIORAL | No cycle before first cron match. |
| R-SCHED-05 | Next fire strictly after now; no catch-up | TestSchedule_NextIsStrictlyAfterNow | COVERED | BEHAVIORAL | Current match not re-run; missed slots never back-filled. |
| R-SCHED-06 | Each fire delayed by uniform [0, jitter); 0 = exact | TestSchedule_JitterWithinBound, TestSchedule_ZeroJitterExact | COVERED | BEHAVIORAL | Deterministic rand; rand not consulted when jitter 0. |
| R-SCHED-07 | No schedule ⇒ interval mode unchanged (additive) | TestScheduleConfig_EmptyIsIntervalMode, TestRunInterval_RunsBaseline | COVERED | BEHAVIORAL | poll_interval still required; baseline still runs. |
| R-SCHED-08 | On-demand collection immediate in both modes | TestRunScheduled_NoBaselineButOnDemandRuns | COVERED | BEHAVIORAL | CollectNow fires a cycle under a schedule. |
| INV-SCHED-01 | No schedule ⇒ no behaviour change | TestRunInterval_RunsBaseline, TestScheduleConfig_EmptyIsIntervalMode | COVERED | BEHAVIORAL | Interval path untouched. |
| INV-SCHED-02 | Never start with invalid schedule/tz/jitter | TestScheduleConfig_RejectsBadCron/BadTimezone/NegativeJitter | COVERED | BEHAVIORAL | Fail-closed at config load. |
| INV-SCHED-03 | Fire time always in the future; no back-fill | TestSchedule_NextIsStrictlyAfterNow | COVERED | BEHAVIORAL | `Next` strictly after the passed instant. |
| INV-SCHED-04 | No new credential/egress surface | — | COVERED | DOC | Local wall-clock logic only; no network, no secrets. |

## #451 — STDD CSI gate enforcement

Spec: `specifications/stdd-gate-enforcement.md` (ACTIVE). Gates:
`scripts/check-traceability.sh`, `scripts/check-spec-status.sh`,
`scripts/fingerprint.sh`; regression test `tests/signals_stdd_gates_test.go`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| R-GATE-01 | Traceability gate fails on orphan / duplicate / empty Rule ID | TestSTDDGates_TraceabilityRejectsOrphan, TestSTDDGates_TraceabilityAllowsPlannedAndDoc | COVERED | BEHAVIORAL | PLANNED / DOC rows may omit a Test ID. |
| R-GATE-02 | Spec-lifecycle gate: every root spec ACTIVE (or reviewed allow-list) | TestSTDDGates_SpecStatusRejectsDraft | COVERED | BEHAVIORAL | Acceptance files exempt; DRAFT shipped spec rejected. |
| R-GATE-03 | Fingerprint gate: deterministic SHA-256 of the knowledge layer | TestSTDDGates_FingerprintDetectsDrift | COVERED | BEHAVIORAL | Drift after `--write` fails `--check`. |
| R-GATE-04 | All three gates run in preflight all + discrete CI steps | TestSTDDGates_PassOnCommittedTree | COVERED | STRUCTURAL | Green on the committed tree via preflight/CI wiring. |
| INV-GATE-01 | A COVERED matrix rule always has a test or an explicit no-test marker | TestSTDDGates_TraceabilityRejectsOrphan | COVERED | BEHAVIORAL | Orphan COVERED/non-DOC row fails. |
| INV-GATE-02 | Every shipped root spec has an explicit ACTIVE lifecycle state | TestSTDDGates_SpecStatusRejectsDraft | COVERED | BEHAVIORAL | Undeclared/DRAFT shipped spec cannot pass. |
| INV-GATE-03 | Spec/test change and `.fingerprint` are committed together | TestSTDDGates_FingerprintDetectsDrift | COVERED | BEHAVIORAL | Cryptographic atomic-commit enforcement. |

## #595 — Engine-keyed reporting seam (M3)

Spec: `specifications/engine-keyed-reporting.md` (ACTIVE). Acceptance:
`specifications/engine-keyed-reporting.acceptance.md`. The export and the
SingleStore session are engine-keyed through a single `catalogFor(engine)` seam;
no foreign engine's catalog leaks into an export; PostgreSQL output stays
byte-identical. Tests: `internal/export/engine_keyed_reporting_test.go`,
`internal/export/catalog_for_test.go`, `internal/collector/singlestore_mapping_test.go`,
`internal/collector/budget_exhaustion_test.go`, `internal/singlestore/duration_test.go`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| MKR-R001 | collector_status.json freshness + never_run enumerate the export engine's catalog via `catalogFor`, never pgqueries unconditionally | TestSingleStoreExportCollectorStatusHasNoPostgreSQLLeak, TestPostgreSQLExportCollectorStatusUnchanged | COVERED | BEHAVIORAL | #534, #578. SingleStore export has zero PostgreSQL never_run; PostgreSQL still enumerates every pgqueries collector. |
| MKR-R002 | query_catalog.json contains only the export engine's collectors; PostgreSQL rows retained whole | TestSingleStoreExportQueryCatalogExcludesPostgreSQL, TestPostgreSQLExportQueryCatalogRetained | COVERED | BEHAVIORAL | #534. Mixed store filtered to SingleStore; PostgreSQL filter is a no-op (byte-identical). |
| MKR-R003 | SingleStore session logs each failed collector by identity | TestSSFailedCollectorsCarryIdentity | COVERED | BEHAVIORAL | #581. ssFailedCollectors names id+error; skipped not reported as failed. |
| MKR-R004 | "snapshot collected" reports success/failed/skipped counts, not len(results) | TestSSOutcomeCounts | COVERED | BEHAVIORAL | #582. Per-outcome tally sums to run count. |
| MKR-R005 | A cycle that attempted collectors but recorded zero successes is failed; nothing-due stays success | TestCycleStatus, TestCyclePermissionSkips, TestIntegration_CyclePermissionSkips, TestInstallerRejectsSkippedCollection | COVERED | BEHAVIORAL | #580, #1042. PostgreSQL and ClickHouse coverage distinguishes attempted skips from eligibility gates and verifies durable outcomes, metrics, recovery and installer evidence. |
| MKR-R006 | Each SingleStore collector run carries a measured duration, not a fake 0 | TestMapSingleStoreCollectionPropagatesDuration, TestCollectMeasuresDuration, TestCollectPopulatesDuration | COVERED | BEHAVIORAL | #579. Injected step clock proves a real measurement deterministically. |
| MKR-R007 | An elevated collector's permission-denied error is skipped (reason permission_denied), not failed | TestMapSingleStoreCollectionElevatedPermissionDeniedIsSkipped, TestIsPermissionDenied, TestCollectCarriesElevatedPrivilege | COVERED | BEHAVIORAL | cluster_status needs CLUSTER; non-elevated permission error stays failed. |
| MKR-R008 | metadata.json carries engine_version for non-PostgreSQL engines; PostgreSQL unchanged | TestMetadataEngineVersionOnlyForNonPostgreSQL | COVERED | BEHAVIORAL | #531 testable slice; pg_version carrier not rewritten (deferred). |
| INV-MKR-01 | No export's collector_status.json / query_catalog.json contains a foreign-engine collector | TestSingleStoreExportCollectorStatusHasNoPostgreSQLLeak, TestSingleStoreExportQueryCatalogExcludesPostgreSQL | COVERED | BEHAVIORAL | The reporting-seam invariant. |
| INV-MKR-02 | PostgreSQL export output is byte-identical to pre-change for the same store state | TestPostgreSQLExportCollectorStatusUnchanged, TestPostgreSQLExportQueryCatalogRetained, TestMetadataEngineVersionOnlyForNonPostgreSQL | COVERED | BEHAVIORAL | Plus the M0 PostgreSQL CI matrix (integration-pg 14-18). |
| INV-MKR-03 | catalogFor is total: unknown engine yields empty catalog, never a PostgreSQL fallback | TestCatalogForIsTotal | COVERED | BEHAVIORAL | postgresql/"" -> pgqueries; singlestore -> SingleStore; mysql/unknown -> empty. |

## #530 — Multi-engine report contract (producer side)

Spec: `specifications/multi-engine-report-contract.md` (ACTIVE). Acceptance:
`specifications/multi-engine-report-contract.acceptance.md`. The umbrella
producer contract over `signals-snapshot.v1` across all five engines; producer
rules are CI-gated by a deterministic cross-engine conformance test over the real
`export.Builder.WriteTo` path. MERC-R008 + the consumer obligations are the OPEN
Analyzer sign-off (issue stays open; implementation != verification).

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| MERC-R001 | Every engine's export ZIP contains all seven members | TestMultiEngineReportContract | COVERED | BEHAVIORAL | metadata/collector_status/snapshots/query_catalog/query_runs/query_results/manifest, all 5 engines. |
| MERC-R002 | schema_version == signals-snapshot.v1 for every engine (additive only) | TestMultiEngineReportContract | COVERED | BEHAVIORAL | Unchanged across engines. |
| MERC-R003 | engine always present + engine-correct; engine_version non-PostgreSQL-only; PostgreSQL byte-compat | TestMultiEngineReportContract, TestMetadataEngineVersionOnlyForNonPostgreSQL | COVERED | BEHAVIORAL | empty/legacy -> postgresql (EID-R004); PG gains no engine_version. |
| MERC-R004 | collector_status + query_catalog contain only the engine's catalog (no cross-engine leak) | TestMultiEngineReportContract, TestSingleStoreExportCollectorStatusHasNoPostgreSQLLeak | COVERED | BEHAVIORAL | Reuses the MKR reporting seam; asserted per engine. |
| MERC-R005 | query_runs status within {success,failed,skipped}; success carries row_count + joinable payload | TestMultiEngineReportContract | COVERED | BEHAVIORAL | Status enum + success->query_results join. |
| MERC-R006 | manifest.json (algorithm sha256) covers every member with a non-empty sha; no absent member | TestMultiEngineReportContract | COVERED | BEHAVIORAL | Member<->manifest cross-check per engine. |
| MERC-R007 | Default exports carry no secret payload (query text / locked-key data / secret config redacted) | TestSensitiveColumnsAreHighSensitivity, TestMySQLCatalogNoUnredactedSensitiveColumn, TestMariaDBCatalogNoUnredactedSensitiveColumn, TestVerifyExportReconciliation_RedactionBreachFails | COVERED | BEHAVIORAL | Per-engine redaction contracts (collector specs) + live-qual redaction legs. |
| MERC-R008 | Consumer forward-ignores unknown engine/field; historical PostgreSQL ingests identically | — | PLANNED | DOC | OPEN Analyzer sign-off (#530 acceptance); conformance corpus provided. Not closable on the Signals side. |
| MERC-R009 | Unscoped export spanning >1 engine is rejected (ErrHeterogeneousScope); scoped/homogeneous exports pass | TestUnscopedHeterogeneousExportRejected, TestScopedExportFromHeterogeneousStoreIsSingleEngine, TestUnscopedHomogeneousExportSucceeds | COVERED | BEHAVIORAL | #622. Real persistence API + real exporter; API maps to HTTP 400. Signals-side invariant, independent of Analyzer. |
| INV-MERC-01 | schema_version stable; PostgreSQL export gains no new metadata field; pg_version stays its carrier | TestMultiEngineReportContract, TestMetadataEngineVersionOnlyForNonPostgreSQL | COVERED | BEHAVIORAL | Byte-compat for PostgreSQL. |
| INV-MERC-04 | No exported archive contains evidence from >1 engine | TestUnscopedHeterogeneousExportRejected, TestScopedExportFromHeterogeneousStoreIsSingleEngine | COVERED | BEHAVIORAL | #622. The archive's declared engine describes ALL evidence. |
| INV-MERC-02 | No export leaks a foreign-engine collector | TestMultiEngineReportContract, TestSingleStoreExportQueryCatalogExcludesPostgreSQL | COVERED | BEHAVIORAL | Catalog-pure per engine. |
| INV-MERC-03 | No default export contains raw credentials, secret config, or query/sample text | TestPipelinesConfigRedacted, TestMySQLCatalogNoUnredactedSensitiveColumn, TestMariaDBCatalogNoUnredactedSensitiveColumn | COVERED | BEHAVIORAL | CONFIG_JSON / query-text / locked-key redaction. |

## #533 — Workload measurement & provenance model

Spec: `specifications/workload-measurement-model.md` (ACTIVE). Acceptance:
`specifications/workload-measurement-model.acceptance.md`. Enforced producer layer
(typed identity + sample-SQL redaction) is CI-gated; the normalized envelope
(WMM-R004) + consumer never-equate (WMM-R002) are model/consumer items tracked
with #530 (issue stays open). #533 added ClickHouse `normalized_query_hash` as its
typed identity.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| WMM-R001 | Every engine's workload collector carries its native typed identity (queryid / DIGEST / DIGEST / PLAN_ID / normalized_query_hash) | TestWorkloadIdentityAndRedaction, TestWorkloadIdentityPostgreSQL | COVERED | BEHAVIORAL | PG via s.* + ORDER BY queryid; wire + CH via select-list token. |
| WMM-R002 | Identity is {kind,value,scope}; never equated across engines (same kind MySQL/MariaDB distinguished by scope) | TestWorkloadIdentityScopedPerEngine | COVERED | BEHAVIORAL | Producer: per-engine catalog purity; consumer never-equate is the Analyzer obligation (#530). |
| WMM-R003 | Sample/normalized SQL redacted by default; non-sensitive identity retained | TestWorkloadIdentityAndRedaction, TestMySQLStatementDigestsRedaction, TestPipelinesConfigRedacted | COVERED | BEHAVIORAL | DIGEST_TEXT / QUERY_TEXT / ClickHouse query redacted; identity (hash/id) kept. PG via RedactStatementSecrets (REDACT-R002/R003). |
| WMM-R004 | Additive normalized envelope (source/units/scope/observed window/reset markers) accompanies native payload without loss | — | PLANNED | DOC | Deferred; gated on the #530 Analyzer contract. Native evidence carried today. |
| INV-WMM-01 | A workload identity value is never equatable across engines (distinct scope) | TestWorkloadIdentityScopedPerEngine | COVERED | BEHAVIORAL | Per-engine scoped identity. |
| INV-WMM-02 | No raw/sample SQL leaves the instance by default; only the non-sensitive identity is retained | TestWorkloadIdentityAndRedaction | COVERED | BEHAVIORAL | Redaction + identity-survives assertion. |
| INV-WMM-03 | Native engine payload always accompanies (never replaced by) any normalized representation | — | PLANNED | DOC | Envelope deferred; native-only today. |

## #583/#584 — SingleStore live qualification (M4)

Spec: `specifications/singlestore-live-qualification.md` (ACTIVE). Acceptance:
`specifications/singlestore-live-qualification.acceptance.md`. The normal
`cmd/signals` daemon collects a real pinned SingleStore and exports through the
production exporter; success is asserted as `status='success'` with reconciled
result evidence, never an attempt/row count. Coverage receipt: live producer
evidence is the `//go:build singlestore_live` test driven by
`scripts/singlestore-live-qual.sh`; deterministic CI coverage is
`internal/collector/singlestore_qual_test.go` +
`tests/singlestore_export_serialization_test.go` (serialization/verifier, NOT
producer evidence). Verifier + readers: `internal/collector/singlestore_qual.go`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| SLQ-R001 | Producer is the normal cmd/signals daemon; never direct Collect() nor the standalone ZIP writer | TestSingleStoreLiveCadenceQualification, TestSingleStoreLiveExportReconciliation | COVERED | INTEGRATION | `//go:build singlestore_live`; driven by `scripts/singlestore-live-qual.sh` against the pinned Dev Image. Runs in CI (`integration-singlestore`, EXTERNAL mode) and locally (#577/#555). |
| SLQ-R002 | Per snapshot: engine/version, exactly the expected collector set, every collector status='success', snapshot_id matches | TestVerifyCadenceSnapshot_GoodPasses, TestVerifyCadenceSnapshot_IdentityViolationsFail, TestSingleStoreLiveCadenceQualification | COVERED | BEHAVIORAL | Live leg asserts against real daemon output; logic leg is deterministic (CI). |
| SLQ-R003 | Each success reconciled to a persisted result whose decoded row count == row_count (incl. legitimate 0==0) | TestVerifyCadenceSnapshot_ZeroRowSuccessPasses, TestVerifyCadenceSnapshot_MissingOrMismatchedResultFails | COVERED | BEHAVIORAL | Zero-row success passes; missing/mismatched result fails. |
| SLQ-R004 | An injected non-success collector fails the qualification loudly (never passes on distinct query ids) | TestVerifyCadenceSnapshot_InjectedNonSuccessFailsLoudly | COVERED | BEHAVIORAL | failed AND skipped both rejected; error names the collector. |
| SLQ-R005 | >=2 independent snapshots, unique ULIDs, restart appends without overwrite; real-cadence expected count derived + recorded before run | TestSingleStoreLiveCadenceQualification | COVERED | INTEGRATION | Short-poll multi-cycle + restart; live only. |
| SLQ-R006 | metadata engine/version truthful; no foreign PostgreSQL collector in collector_status/query_catalog | TestVerifyExportReconciliation_GoodPasses, TestVerifyExportReconciliation_ViolationsFail, TestSingleStoreExportSerializationReconciles, TestSingleStoreLiveExportReconciliation | COVERED | BEHAVIORAL | Reuses the M3 engine-keyed seam; deterministic + live legs. |
| SLQ-R007 | For every successful collector collected==persisted==exported; failed/skipped never emitted as successful payload | TestVerifyExportReconciliation_ViolationsFail, TestSingleStoreExportSerializationReconciles, TestSingleStoreLiveExportReconciliation | COVERED | BEHAVIORAL | The live leg caught a real orchestration mismatch (default vs exact-snapshot scope) before passing. |
| SLQ-R008 | Default redaction held in exported payloads (no QUERY_TEXT / INFO) | TestVerifyExportReconciliation_RedactionBreachFails, TestSingleStoreLiveExportReconciliation | COVERED | BEHAVIORAL | Breach of either column fails. |
| SLQ-R009 | Manifest covers every ZIP member (non-empty sha) and lists no absent member | TestVerifyExportReconciliation_ManifestCoverageFails, TestSingleStoreExportSerializationReconciles, TestSingleStoreLiveExportReconciliation | COVERED | BEHAVIORAL | Member<->manifest cross-check. |
| SLQ-R010 | The SingleStore live qualification runs in CI as integration-singlestore (Dev Image service container, EXTERNAL mode) and is a dependency of ci-gate | TestCIGateRequiresPostgreSQL | COVERED | STRUCTURAL | M0 guard asserts every integration-* job is in ci-gate.needs; mirrors MLQ-R005. |
| SLQ-R011 | Bounded MV_* system-view readiness gate (as signals_ro) before the first collection cycle; SELECT 1 is insufficient; exhaustion fails loudly before any daemon run | scripts/singlestore-ready-probe-test.sh (TC-SLQ-12/13/14 + wiring) | COVERED | BEHAVIORAL | Stub-driven attempt/exit/diagnostic assertions + structural harness-wiring checks; runs in CI as the integration-singlestore readiness-probe selftest step (#981). |
| INV-SLQ-01 | Collection is read-only; only the one-time deterministic seed writes to SingleStore | TestSingleStoreLiveCadenceQualification | COVERED | INTEGRATION | Collectors are SELECT-only (SSC-R001); seed applied once by the fixture. |
| INV-SLQ-02 | Dedicated container + isolated temp stores; never touches a developer's own container/store | TestSingleStoreLiveExportReconciliation | COVERED | INTEGRATION | `ss-dev-fixture` container + mktemp stores (local); the CI service container in EXTERNAL mode. Torn down on exit. |
| INV-SLQ-03 | status='success' is the success signal; a row/snapshot existing or a distinct-query_id count is never sufficient | TestVerifyCadenceSnapshot_InjectedNonSuccessFailsLoudly | COVERED | BEHAVIORAL | The anti-pattern the superseded cadence script embodied. |

## #585/#586/#587 — SingleStore connection hardening + MariaDB identity (M5)

Specs: `specifications/singlestore-connection-hardening.md` (ACTIVE, SCH-R001..R007,
INV-SCH-01..03) and the MariaDB-distinct extension of
`specifications/singlestore-engine-identity.md` (SS-ID-R003 → mariadb, SS-ID-R005
→ mysql). TLS CA (#585), per-collector query timeout (#586), env engine selection
(#587). PostgreSQL TLS/timeout behavior unchanged.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| SCH-R001 | verify-full verifies chain against the configured CA AND the hostname | TestBuildTLSConfig_VerifyFullTrustedCASucceeds, TestBuildTLSConfig_VerifyFullRejectsUntrustedAndHostname, TestSingleStoreConnConfig_TLSAndTimeoutMapping | COVERED | BEHAVIORAL | Hermetic: temp CA + local TLS listener. Trusted+matching succeeds; untrusted CA / hostname mismatch fail. |
| SCH-R002 | verify-ca verifies the chain against the CA but not the hostname | TestBuildTLSConfig_VerifyCAIgnoresHostnameButChecksChain, TestSingleStoreConnConfig_TLSAndTimeoutMapping | COVERED | BEHAVIORAL | Hostname mismatch accepted under a trusted CA; untrusted CA still rejected. |
| SCH-R003 | TLS fails closed on bad CA; a verified connection never falls back to plaintext | TestBuildTLSConfig_BadCAFailsClosed, TestResolveTLS_FailsClosedOnBadCA | COVERED | BEHAVIORAL | Non-existent + unparseable CA both error; Open resolves TLS before dialing. |
| SCH-R004 | Each collector bounded by min(query_timeout, remaining target budget); timed-out collector fails with reason timeout; later collectors run | TestBoundedSingleStoreRunner_CancelsAtQueryTimeout, TestBoundedSingleStoreRunner_LaterCollectorsRun, TestBoundedSingleStoreRunner_DeadlineErrorType | COVERED | BEHAVIORAL | #586. Deterministic via a blocking fake runner + a 10ms bound. |
| SCH-R005 | The per-target timeout remains the outer bound; query timeout never silently replaces it | TestBoundedSingleStoreRunner_LaterCollectorsRun | COVERED | BEHAVIORAL | min() logic derives from the ctx deadline; cycle not aborted by one timeout. |
| SCH-R006 | Env SIGNALS_TARGET_ENGINE sets the engine; omission defaults to PostgreSQL; engine-aware default port | TestEnvTargetEngineParity | COVERED | BEHAVIORAL | #587. Engine-aware port now generalized to all engines by engine-connection-defaults.md (ECONN, #623). |
| SCH-R007 | A failed SingleStore run carries a canonical reason (timeout/permission_denied/object_missing/execution_error), never empty; elevated degrade stays skipped | TestMapSingleStoreCollection_CanonicalReasons | COVERED | BEHAVIORAL | Reuses classifyRunError; MKR-R007 elevated degrade preserved. |
| INV-SCH-01 | No credential/private key/certificate private material logged or persisted | — | COVERED | DOC | Redacted DSN blanks the password (INV-WIRE-02); the CA file path is non-secret. |
| INV-SCH-02 | PostgreSQL TLS + query-timeout behavior unchanged | — | COVERED | DOC | Changes are MySQL-wire-only + the previously-PostgreSQL-only env engine field; existing PostgreSQL timeout/TLS tests remain green. |
| INV-SCH-03 | Collection stays read-only; no engine is written | — | COVERED | DOC | Collectors are SELECT-only (SSC-R001 / INV-WIRE-01); no new statements added. |
| SS-ID-R003 (mariadb distinct) | A MariaDB server resolves to the distinct `mariadb` engine, never folding into `mysql` | TestResolve | COVERED | BEHAVIORAL | TC-SSID-07; engineid_test.go. Checked before the mysql branch. |

## #623 — Engine-aware connection defaults

Spec: `specifications/engine-connection-defaults.md` (ACTIVE). Acceptance:
`specifications/engine-connection-defaults.acceptance.md`. Generalizes SCH-R006's
SingleStore-only default port to all five engines + fixes the env database leak
and the dbname-required rule. POC blocker F4.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| ECONN-R001 | Unset port defaults to DefaultPortForEngine (PG 5432, MySQL/MariaDB/SingleStore 3306, ClickHouse 9000); explicit port wins; applied to env + YAML | TestEnvDefaultPortAllEngines, TestYAMLEnvPortParity, TestEnvExplicitPortAndDBWin, TestEnvTargetEngineParity | COVERED | BEHAVIORAL | #623. Resolved target carries the truthful port. |
| ECONN-R002 | Env database defaults to `postgres` only for PostgreSQL; non-PostgreSQL never silently receives it | TestEnvDatabaseDefaultOnlyPostgreSQL | COVERED | BEHAVIORAL | #623. Non-PG resolves empty dbname (server-wide monitoring). |
| ECONN-R003 | dbname required (hard error) only for PostgreSQL; non-PostgreSQL may omit it; explicit always honored | TestDBNameRequiredOnlyForPostgreSQL, TestEnvExplicitPortAndDBWin | COVERED | BEHAVIORAL | #623. ValidateStrict made engine-aware. |
| ECONN-R004 | Engine never inferred from port/host/db; unsupported explicit engine rejected, never downgraded | TestUnsupportedEngineRejected | COVERED | BEHAVIORAL | #623. Reuses EID-R002 fail-closed. |
| INV-ECONN-01 | A non-PostgreSQL target never silently receives port 5432 or database `postgres` | TestEnvDefaultPortAllEngines, TestEnvDatabaseDefaultOnlyPostgreSQL | COVERED | BEHAVIORAL | #623. |
| INV-ECONN-02 | Explicit user config (port/database/engine) always overrides a default | TestEnvExplicitPortAndDBWin | COVERED | BEHAVIORAL | #623. |
| INV-ECONN-03 | Omitted engine resolves to PostgreSQL / 5432 / `postgres` (legacy backward compat) | TestEnvDefaultPortAllEngines, TestEnvDatabaseDefaultOnlyPostgreSQL | COVERED | BEHAVIORAL | #623. |
| SS-ID-R005 (mysql only) | A MySQL (non-MariaDB) server resolves to `mysql` | TestResolve | COVERED | BEHAVIORAL | TC-SSID-02; renumbered from the old combined mysql/mariadb rule. |

## MySQL collection (PR1: seam generalization + catalog)

Specs: `specifications/mysql-collectors.md` (ACTIVE, MYC-R001..R015, INV-MYC-01..03),
`specifications/mysql-grants.md` (ACTIVE, DOC), and the backend-driven dispatch +
`CatalogFor` generalization in `specifications/engine-collection-dispatch.md`
(ECD-R002/R004/R006/R008). The MySQL-wire session, dispatch, identity, and
reporting are engine-generic; MySQL is added as a catalog + registry entry +
`SupportedEngines` membership, not a new code path. Live qualification runs in CI
(`integration-mysql`).

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| MYC-R001 | Every MySQL catalog statement is a read-only SELECT | TestMySQLCatalogReadOnly | COVERED | BEHAVIORAL | HasWrite false for every registered MySQL collector. |
| MYC-R002 | A collector error does not abort the others (partial capture) | TestCollectPartialFailureDoesNotAbort | COVERED | BEHAVIORAL | Shared Collect runtime (singlestore pkg), engine-agnostic. |
| MYC-R003 | redactSensitive nils each SensitiveColumns value | TestMySQLProcesslistRedaction | COVERED | BEHAVIORAL | INFO redacted to nil. |
| MYC-R004 | A query-text column collector (INFO/DIGEST_TEXT/trx_query) is HighSensitivity with it in SensitiveColumns (exact result-row case) | TestMySQLProcesslistRedaction, TestMySQLInnodbTransactionsRedaction, TestMySQLCatalogNoUnredactedSensitiveColumn | COVERED | BEHAVIORAL | processlist INFO, digests DIGEST_TEXT, trx_query (#543). |
| MYC-R005 | CatalogFor routes by engine (mysql/singlestore), nil otherwise; no cross-engine leak, no PostgreSQL fallback | TestCatalogForRegistry, TestMySQLCatalogExpectedSet | COVERED | BEHAVIORAL | The expected set includes the shared server_identity_v1 collector. |
| MYC-R006 | Activity collectors (transactions/locks/waits/MDL) are bounded point-in-time session evidence; idle = legitimate zero-row success | TestMySQLCatalogExpectedSet, TestMySQLInnodbTransactionsRedaction, TestMySQLLiveExportReconciliation | COVERED | BEHAVIORAL | #543; LIMIT 200/500, oldest/WAITING/PENDING first; live leg exercises idle empty-success. |
| MYC-R007 | Replication collectors return legitimate zero-row success when standalone / replication-disabled / GR-not-enabled (distinct from error/denial); native fields preserved | TestMySQLCatalogExpectedSet, TestMySQLLiveExportReconciliation | COVERED | BEHAVIORAL | #543; replication_status + replica_applier_status + group_replication_members; live leg runs standalone (zero-row). |
| MYC-R008 | Locked-key data (LOCK_DATA) is redacted like query text; native lock descriptors preserved | TestMySQLDataLocksRedaction, TestMySQLCatalogNoUnredactedSensitiveColumn | COVERED | BEHAVIORAL | #543; data_locks HighSensitivity, LOCK_DATA nil, object/mode/status kept. |
| MYC-R009 | mysql_columns_v1 + mysql_index_inventory_v1 provide Replay Tier-1 evidence (columns name/type/nullability/ordinal; index name/ordered-columns/uniqueness; PRIMARY=PK identity); ordinal + composite ordering preserved; COLUMN_TYPE engine-native; not HighSensitivity | TestMySQLCatalogExpectedSet, TestMySQLLiveReplayTier1Evidence, TestVerifyReplayTier1Evidence_Pass, TestVerifyReplayTier1Evidence_CompositeOrderEnforced | COVERED | INTEGRATION | #538; live semantic qual across 8.0/8.4/9.7 legs + deterministic verifier tests; serves Analyzer replay-evidence-contract.md. |
| MYC-R021 | mysql_index_inventory_v1 collects per-index CARDINALITY (Replay Tier-2 per-index selectivity); read-only from information_schema.STATISTICS, never computed; NULL carried as absent; not HighSensitivity | TestMySQLIndexInventoryCardinality | COVERED | BEHAVIORAL | #640; engine-precomputed stat, consumed by Analyzer#4142. |
| MYC-R022 | mysql_innodb_index_stats_v1 collects per-index-prefix cardinality (n_diff_pfxNN) from InnoDB persistent stats (Replay Tier-2); read-only mysql.innodb_index_stats, filtered to n_diff_pfx, never computed; not HighSensitivity | TestMySQLInnodbIndexStats | COVERED | BEHAVIORAL | #640; engine-precomputed stat, consumed by Analyzer#4142. |
| MYC-R023 | mysql_partitions_v1 collects the per-partition inventory (method, expression, boundaries, ordinal, per-partition TABLE_ROWS estimate) from information_schema.PARTITIONS, bounded to actually-partitioned tables (PARTITION_NAME IS NOT NULL) (Replay Tier-3); read-only DDL schema (boundaries are SHOW CREATE TABLE DDL, not sampled data); not HighSensitivity | TestMySQLPartitions | COVERED | BEHAVIORAL | #640; partition-pruning fidelity, consumed by Analyzer#4142. |
| MYC-R024 | mysql_column_histograms_v1 collects per-column histogram SHAPE metadata (histogram-type, bucket count via JSON_LENGTH, sampling-rate, null-values, data-type) from information_schema.COLUMN_STATISTICS (Replay Tier-3); MySQL-only; read-only; SAFETY extracts only scalar shape fields + bucket COUNT, never an indexed bucket boundary VALUE; not HighSensitivity | TestMySQLColumnHistograms | COVERED | BEHAVIORAL | #640; selectivity-confidence signal, consumed by Analyzer#4142; raw bucket contents deferred behind redaction design. |
| MYC-R025 | mysql_foreign_keys_v1 collects the FK column graph (FK column -> referenced schema/table/column, constraint name, ordinal) from information_schema.KEY_COLUMN_USAGE, bounded to FK rows (REFERENCED_TABLE_NAME IS NOT NULL) (Replay Tier-3); read-only schema identifiers only (no data values); not HighSensitivity | TestMySQLForeignKeys | COVERED | BEHAVIORAL | #640; join-cardinality / FK-pruning signal, consumed by Analyzer#4142. |
| MYC-R010 | mysql_global_status_v1 carries Innodb_buffer_pool_reads + Innodb_buffer_pool_read_requests (cumulative counters; no producer-side delta) for Analyzer's buffer-pool-read-pressure rate rule | TestMySQLGlobalStatusBufferPoolReads | COVERED | BEHAVIORAL | #656 / Analyzer #3918; both counters present live across MySQL 8.0/8.4/9.7. |
| MYC-R011 | mysql_innodb_deadlocks_v1 selects lock_deadlocks from INNODB_METRICS unconditionally (no STATUS='enabled' filter), returning NAME/COUNT/STATUS so the deadlock signal is reliable regardless of the lock-module default (NOT_ASSESSED when disabled); cumulative COUNT; bounded 1 row; not HighSensitivity | TestMySQLInnodbDeadlocksCollector, TestMySQLCatalogExpectedSet | COVERED | BEHAVIORAL | #656 / Analyzer #3918; STATUS='enabled' is the default across MySQL 8.0/8.4/9.7 (confirmed live). |
| MYC-R012 | mysql_table_statistics_v1 selects AUTO_INCREMENT (the current counter value) alongside the TABLE_ROWS/DATA_LENGTH/INDEX_LENGTH sizing columns; NULL (no AI column) carried as absent (nil), never an error or fabricated zero; read-only; not HighSensitivity | TestMySQLTableStatisticsAutoIncrement | COVERED | BEHAVIORAL | #677 / Analyzer #4004; evidence for the AUTO_INCREMENT-exhaustion-risk rule (headroom = type max vs current counter; type from mysql_columns_v1). information_schema.TABLES metadata only. |
| MYC-R013 | mysql_table_statistics_v1 selects TABLE_COLLATION; mysql_columns_v1 selects CHARACTER_SET_NAME/COLLATION_NAME; NULL (non-string column) carried as absent (nil), never an error; read-only; not HighSensitivity | TestMySQLTableStatisticsTableCollation, TestMySQLColumnsCharsetCollation | COVERED | BEHAVIORAL | #684 / Analyzer #4001; per-table + per-column charset/collation evidence for the utf8mb4-readiness / charset-collation-mismatch rule (vs the database default from mysql_schemata_v1). information_schema metadata only; no new privilege. |
| MYC-R014 | mysql_global_variables_v1 extends its IN-list with the batch-2 observability (slow_query_log/long_query_time/log_output/performance_schema), replication/HA (super_read_only/gtid_mode/enforce_gtid_consistency/binlog retention/semi-sync source+replica+master+slave/log_replica+slave_updates), InnoDB-internals (adaptive_hash/flush_neighbors/change_buffering/read+write_io_threads) and server charset/collation (character_set_server/collation_server) variables; curated allowlist, no credentials, version-tolerant (absent name returns no row) | TestMySQLGlobalVariablesBatch2, TestGlobalVariablesNoCredentialNames | COVERED | BEHAVIORAL | #679 / Analyzer #4004; global complement of MYC-R013 charset evidence; unblocks the observability/replication-config/InnoDB-internals rule tranches. |
| MYC-R015 | mysql_global_status_v1 extends its IN-list with the workload counters (Created_tmp_disk_tables/Created_tmp_tables/Select_scan/Select_full_join/Sort_merge_passes/Handler_read_rnd_next/Threads_created/Table_open_cache_hits+misses) and InnoDB-internals counters (buffer_pool_pages_dirty+total/buffer_pool_wait_free/log_waits/row_lock_waits+time/deadlocks); cumulative counters, no producer-side delta; curated allowlist, no credentials, version-tolerant (absent counter returns no row) | TestMySQLGlobalStatusWorkloadInnodbCounters, TestGlobalStatusNoCredentialNames | COVERED | BEHAVIORAL | #678 / Analyzer #4004; global_status analog of the MYC-R014 batch-2 expansion; unblocks the workload-counter + InnoDB-internals rule tranches (incl. the deadlock-rate rule, cf. deadlock-observability #4009). |
| MYC-R016 | mysql_user_accounts_v1 reads mysql.user with SELECT list exactly User/Host/plugin + computed boolean (authentication_string='' OR IS NULL) AS has_empty_password; the hash column is never selected, in the evidence, logs, or any error; plugin reliably carries the real auth plugin (MySQL 8 ignores empty-plugin rows); metadata only, not HighSensitivity | TestMySQLUserAccountsSecretFree, TestMySQLCatalogNoPasswordColumn | COVERED | BEHAVIORAL | #693 / Analyzer #4004; user-account inventory for the security/grants rule tranche (remote-root/anonymous/passwordless/weak-plugin); empty-password carried as the derived flag only. |
| MYC-R017 | mysql_user_privileges_v1 = SELECT GRANTEE/PRIVILEGE_TYPE/IS_GRANTABLE FROM information_schema.USER_PRIVILEGES (global-privilege inventory for *.* sprawl + WITH GRANT OPTION); no hash column; baseline global SELECT sees all grantees, narrower grant degrades to own rows; a permission denial is a non-fatal Err skip (MYC-R002); metadata only, not HighSensitivity | TestMySQLUserPrivilegesCollector | COVERED | BEHAVIORAL | #693 / Analyzer #4004; secret-free by construction; no grant beyond baseline SELECT,PROCESS. |
| MYC-R018 | mysql_global_variables_v1 additionally carries sql_mode (the comma-separated server SQL-mode flag string) on the same curated, version-tolerant IN-list; no credential variable; absent on a build returns no row (never an error); no data content; read-only, not HighSensitivity | TestMySQLGlobalVariablesSQLMode, TestGlobalVariablesNoCredentialNames | COVERED | BEHAVIORAL | #686 / Analyzer #4010; feeds the Analyzer sql_mode advisory rule; same posture as MYC-R014/MYC-R016. |
| MYC-R019 | mysql_replica_lag_v1 derives a per-channel replica_lag_seconds (TIMESTAMPDIFF over the applier transaction-commit timestamps) from performance_schema.replication_applier_status_by_worker — the perf_schema analogue of Seconds_Behind_Source, chosen over SHOW REPLICA/SLAVE STATUS (non-SELECT, needs REPLICATION CLIENT) so INV-MYC-01 + the baseline SELECT, PROCESS role hold; on a source/standalone the worker table is empty -> zero-row success, no lag value (absent), never an error | TestMySQLReplicaLagCollector, TestMySQLReplicaLagNotAReplicaAbsent | COVERED | BEHAVIORAL | #676 / Analyzer #4007 (under #4004); read-only SELECT; baseline SELECT, PROCESS only; not HighSensitivity. MariaDB deferred (no perf_schema replication views; no SELECT-able Seconds_Behind). |
| MYC-R020 | server_identity_v1 (neutral identity collector) carries the connected database_name via SELECT DATABASE() AS database_name, VERSION(); DATABASE() resolves to the target DSN dbname (internal/mysqlwire sets it). The Analyzer keys a database identity on server_identity_v1.database_name (not the engine-specific mysql_identity_v1), so two targets on one MySQL server (tpcc OLTP + tpch OLAP) are distinct cards instead of collapsing; perf_schema digests are server-wide (shared across the cards) but per-database schema/identity is distinct, matching the PostgreSQL current_database() path; NULL DATABASE() carried as absent, never an error | TestMySQLServerIdentityDatabaseName | COVERED | BEHAVIORAL | #699; read-only SELECT; baseline SELECT, PROCESS only; not HighSensitivity; fixes MySQL/MariaDB OLAP databases collapsing into one Workbench card. |
| INV-MYC-01 | Collection never issues a non-SELECT | TestMySQLCatalogReadOnly | COVERED | BEHAVIORAL | HasWrite over the whole catalog. |
| INV-MYC-02 | mysql_processlist_v1 is HighSensitivity with INFO in SensitiveColumns | TestMySQLProcesslistRedaction | COVERED | BEHAVIORAL | — |
| INV-MYC-03 | No query-text column (INFO/DIGEST_TEXT/trx_query) or locked-key data (LOCK_DATA) escapes the redaction contract | TestMySQLCatalogNoUnredactedSensitiveColumn | COVERED | BEHAVIORAL | Catalog-wide, case-insensitive scan; exact-case SensitiveColumns membership. |
| INV-MYC-04 | No MySQL collector selects a password/hash column (authentication_string/Password/any hash) and no security-collector evidence key is such a column; the empty-password signal is the derived boolean only | TestMySQLCatalogNoPasswordColumn, TestMySQLUserAccountsSecretFree | COVERED | BEHAVIORAL | #693; structural guard independent of redaction — the hash is never fetched. |
| ECD-R002 (backend-driven dispatch) | collectTarget dispatches by SelectBackend; a BackendMySQLWire target (singlestore, mysql) is collected via the one shared wire session; adding a wire engine adds no branch | TestCollectTarget_MySQLProductionBoundary, TestCollectTarget_SingleStoreProductionBoundary, TestCollectTarget_UnsupportedEngineSkipped | COVERED | BEHAVIORAL | mysql persists engine=mysql; mariadb (unsupported) skipped, never pgx. |
| ECD-R004 (identity vs configured engine) | The wire session requires the server to identify as the target's configured engine; a mismatch is a target-scoped failure, not a fallback | TestCollectTarget_MySQLIdentityMismatchFails | COVERED | BEHAVIORAL | mysql target + singlestore server → refusing to collect. |
| ECD-R008 (CatalogFor seam) | The wire session selects the catalog by engine via CatalogFor; never a foreign catalog; a new engine is a CatalogFor + SupportedEngines entry only | TestCollectTarget_MySQLProductionBoundary, TestCatalogForRegistry, TestMySQLExportSerializationReconciles | COVERED | BEHAVIORAL | Reporting (export catalogFor) delegates to the same registry. |

## MySQL collection (PR2: live qualification + CI integration job)

Spec: `specifications/mysql-live-qualification.md` (ACTIVE, MLQ-R001..R006,
INV-MLQ-01..03). The normal cmd/signals daemon collects a real MySQL (CI matrix
`integration-mysql` + local Dev Image) and exports through the
production exporter; success asserted as status='success' with reconciled
evidence. Verifier shared with SingleStore (engine-generic). Harness:
`scripts/mysql-dev-fixture.sh`, `scripts/mysql-live-qual.sh`,
`internal/collector/mysql_live_test.go` (//go:build mysql_live),
`examples/mysql-init.sql`, `examples/mysql-daemon.yaml`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| MLQ-R001 | Producer is the normal cmd/signals daemon; never direct Collect/CatalogFor or a standalone ZIP writer | TestMySQLLiveCadenceQualification, TestMySQLLiveExportReconciliation | COVERED | INTEGRATION | `//go:build mysql_live`; driven by scripts/mysql-live-qual.sh against the pinned MySQL (CI and local fixture). |
| MLQ-R002 | Each MySQL snapshot passes VerifyCadenceSnapshot (engine=mysql, every collector status='success', reconciled evidence, ids unique, restart appends) | TestMySQLLiveCadenceQualification | COVERED | INTEGRATION | 11 snapshots, all success, local run; same shared verifier as SingleStore. |
| MLQ-R003 | A legitimate zero-row success (mysql_replication_status_v1 on a standalone server) passes, never a failure | TestMySQLLiveCadenceQualification | COVERED | INTEGRATION | replication returns 0 rows; reconciled as success. |
| MLQ-R004 | One exact snapshot passes VerifyExportReconciliation: metadata engine/version, no foreign PG collector, collected==persisted==exported, INFO redacted, manifest complete | TestMySQLLiveExportReconciliation, TestMySQLExportSerializationReconciles | COVERED | INTEGRATION | Live leg + deterministic serialization leg. |
| MLQ-R005 | The MySQL live qualification runs in CI as integration-mysql and is a dependency of ci-gate | TestCIGateRequiresPostgreSQL | COVERED | STRUCTURAL | M0 guard asserts every integration-* job is in ci-gate.needs. |
| MLQ-R006 | Wait for authenticated loopback TCP and seed once on the final server | TestMySQLFixtureColdStart | COVERED | BEHAVIORAL | Offline boot race, invalid readiness, seed failure and credential handling. |
| INV-MLQ-01 | Collection is read-only; no writes beyond the one-time seed | TestMySQLLiveCadenceQualification | COVERED | INTEGRATION | Collectors are SELECT-only (MYC-R001). |
| INV-MLQ-02 | Dedicated container/service + isolated temp store; never touches a developer's own MySQL | TestMySQLLiveExportReconciliation | COVERED | INTEGRATION | mysql-dev-fixture container name + mktemp stores; EXTERNAL mode for the CI service. |
| INV-MLQ-03 | status='success' is the success signal; a row/snapshot count is never sufficient | TestMySQLLiveCadenceQualification | COVERED | INTEGRATION | Shared verifier asserts status, not counts. |

## MariaDB collection (PR1: catalog + seam wire-up)

Specs: `specifications/mariadb-collectors.md` (ACTIVE, MDC-R001..R017,
INV-MDC-01..03) + `specifications/mariadb-grants.md` (ACTIVE, DOC). MariaDB added
as a catalog + `CatalogFor` registry entry + `SupportedEngines` membership +
`SelectBackend` wire mapping — no per-engine dispatch/session/identity/reporting
edits (identity already distinct in M5). Live qualification runs in CI
(`integration-mariadb`). #616 brought the catalog to MySQL parity; #538 added the
Replay Tier-1 columns + index-inventory collectors (17 collectors).

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| MDC-R001 | Every MariaDB catalog statement is a read-only SELECT | TestMariaDBCatalogReadOnly | COVERED | BEHAVIORAL | HasWrite false across the MariaDB catalog. |
| MDC-R002 | A collector error does not abort the others | TestCollectPartialFailureDoesNotAbort | COVERED | BEHAVIORAL | Shared Collect runtime, engine-agnostic. |
| MDC-R003 | redactSensitive nils each SensitiveColumns value | TestMariaDBProcesslistRedaction | COVERED | BEHAVIORAL | INFO redacted to nil. |
| MDC-R004 | A query-text column collector (INFO/trx_query/DIGEST_TEXT) is HighSensitivity with it in SensitiveColumns (exact result-row case) | TestMariaDBProcesslistRedaction, TestMariaDBInnodbTransactionsRedaction, TestMariaDBCatalogNoUnredactedSensitiveColumn | COVERED | BEHAVIORAL | processlist INFO, trx_query, digests DIGEST_TEXT (#616). |
| MDC-R005 | CatalogFor(mariadb) returns the MariaDB catalog; no cross-engine leak, no PG fallback | TestCatalogForMariaDB, TestMariaDBCatalogExpectedSet | COVERED | BEHAVIORAL | Registry is the single per-engine seam; expected set is 18 collectors (#538 columns/index_inventory + #656 innodb_deadlocks). |
| MDC-R006 | Activity collectors (transactions/locks/waits/MDL) are bounded point-in-time session evidence; idle = legitimate zero-row success | TestMariaDBCatalogExpectedSet, TestMariaDBInnodbTransactionsRedaction, TestMariaDBLiveExportReconciliation | COVERED | BEHAVIORAL | #616; LIMIT 200/500; live leg exercises idle empty-success. |
| MDC-R007 | Topology / perf_schema-gated collectors return legitimate zero-row success when standalone / Galera-not-connected / perf_schema-off (distinct from error/denial); native fields preserved. Exception: statement_digests degrades per MDC-R010 | TestMariaDBCatalogExpectedSet, TestMariaDBLiveExportReconciliation | COVERED | BEHAVIORAL | #616; replication_status (GTID), galera_status (wsrep), metadata_locks perf_schema-gated; live leg runs standalone/perf_schema-off. digests now NOT_ASSESSED when off (#665, MDC-R010). |
| MDC-R008 | Locked-key data (lock_data) is redacted like query text; native lock descriptors preserved | TestMariaDBInnodbLocksRedaction, TestMariaDBCatalogNoUnredactedSensitiveColumn | COVERED | BEHAVIORAL | #616; INNODB_LOCKS HighSensitivity, lock_data nil, mode/table kept. |
| MDC-R009 | mariadb_columns_v1 + mariadb_index_inventory_v1 provide Replay Tier-1 evidence (columns name/type/nullability/ordinal; index name/ordered-columns/uniqueness; PRIMARY=PK identity); ordinal + composite ordering preserved; COLUMN_TYPE engine-native (bigint(20)); identical SQL to MySQL but distinct identity; not HighSensitivity | TestMariaDBCatalogExpectedSet, TestMariaDBLiveReplayTier1Evidence, TestVerifyReplayTier1Evidence_MariaDBNativeType, TestVerifyReplayTier1Evidence_CompositeOrderEnforced | COVERED | INTEGRATION | #538; live semantic qual across 10.11/11.4/11.8/12.3 legs + deterministic verifier tests; serves Analyzer replay-evidence-contract.md. |
| MDC-R022 | mariadb_index_inventory_v1 collects per-index CARDINALITY (Replay Tier-2 per-index selectivity); read-only from information_schema.STATISTICS, never computed; NULL carried as absent; distinct MariaDB identity; not HighSensitivity | TestMariaDBIndexInventoryCardinality | COVERED | BEHAVIORAL | #640; engine-precomputed stat, consumed by Analyzer#4142. |
| MDC-R023 | mariadb_innodb_index_stats_v1 collects per-index-prefix cardinality (n_diff_pfxNN) from InnoDB persistent stats (Replay Tier-2); read-only, distinct MariaDB identity; not HighSensitivity | TestMariaDBInnodbIndexStats | COVERED | BEHAVIORAL | #640; engine-precomputed stat, consumed by Analyzer#4142. |
| MDC-R024 | mariadb_column_stats_v1 collects per-column selectivity scalars (nulls_ratio, avg_length, avg_frequency) from MariaDB EITS mysql.column_stats (Replay Tier-2); MariaDB-only; read-only; SAFETY projects only distribution scalars — never min_value/max_value data values or the histogram blob; not HighSensitivity | TestMariaDBColumnStats | COVERED | BEHAVIORAL | #640; engine-precomputed stat, consumed by Analyzer#4142. |
| MDC-R025 | mariadb_partitions_v1 collects the per-partition inventory (method, expression, boundaries, ordinal, per-partition TABLE_ROWS estimate) from information_schema.PARTITIONS, bounded to actually-partitioned tables (PARTITION_NAME IS NOT NULL) (Replay Tier-3); distinct MariaDB identity; read-only DDL schema (boundaries are SHOW CREATE TABLE DDL, not sampled data); not HighSensitivity | TestMariaDBPartitions | COVERED | BEHAVIORAL | #640; partition-pruning fidelity, consumed by Analyzer#4142. |
| MDC-R026 | mariadb_column_histograms_v1 collects per-column histogram SHAPE metadata (hist_type, hist_size) from MariaDB EITS mysql.column_stats where hist_size > 0 (Replay Tier-3); MariaDB-only; read-only; SAFETY selects only type+size scalars — never the encoded histogram blob or the min/max data values it is interpreted against; not HighSensitivity | TestMariaDBColumnHistograms | COVERED | BEHAVIORAL | #640; selectivity-confidence signal, consumed by Analyzer#4142; raw histogram contents deferred behind redaction design. |
| MDC-R027 | mariadb_foreign_keys_v1 collects the FK column graph (FK column -> referenced schema/table/column, constraint name, ordinal) from information_schema.KEY_COLUMN_USAGE, bounded to FK rows (REFERENCED_TABLE_NAME IS NOT NULL) (Replay Tier-3); distinct MariaDB identity; read-only schema identifiers only (no data values); not HighSensitivity | TestMariaDBForeignKeys | COVERED | BEHAVIORAL | #640; join-cardinality / FK-pruning signal, consumed by Analyzer#4142. |
| MDC-R010 | statement_digests_v1 is PerfSchemaGated: a 0-row no-error result probes SELECT @@performance_schema; OFF -> skipped/perf_schema_disabled (NOT_ASSESSED), ON -> legitimate empty success; rows present -> never probed; probe is read-only, at most once | TestMariaDBStatementDigestsPerfSchemaOffDegrades, TestMariaDBStatementDigestsPerfSchemaOnEmptyIsSuccess, TestMariaDBStatementDigestsRowsPresentNotProbed, TestMapWireCollectionPerfSchemaDegradeSkipped | COVERED | BEHAVIORAL | #665; disambiguates perf_schema-off from no-slow-queries. Enabling perf_schema is a deploy concern (Elevarq/timeseries-demo). |
| MDC-R011 | perf_schema_disabled is canonical, pinned to metrics.CollectorSkippedReasons; a probe error does not downgrade the 0-row success to failed/skipped | TestPerfSchemaDisabledReasonIsCanonical, TestMariaDBStatementDigestsProbeErrorStaysSuccess | COVERED | BEHAVIORAL | #665; probe is diagnostic enrichment, not a correctness gate. |
| MDC-R012 | mariadb_global_status_v1 carries Innodb_buffer_pool_reads + Innodb_buffer_pool_read_requests (cumulative counters; no producer-side delta) for Analyzer's buffer-pool-read-pressure rate rule | TestMariaDBGlobalStatusBufferPoolReads | COVERED | BEHAVIORAL | #656 / Analyzer #3918; both counters present live across MariaDB 10.11/11.4/12.3 (names returned uppercased, IN-list matches case-insensitively). |
| MDC-R013 | mariadb_innodb_deadlocks_v1 selects lock_deadlocks from INNODB_METRICS unconditionally (no ENABLED=1 filter), returning NAME/COUNT/ENABLED so the deadlock signal is reliable regardless of the lock-module default (NOT_ASSESSED when disabled); cumulative COUNT; bounded 1 row; not HighSensitivity | TestMariaDBInnodbDeadlocksCollector, TestMariaDBCatalogExpectedSet | COVERED | BEHAVIORAL | #656 / Analyzer #3918; ENABLED=1 is the default across MariaDB 10.11/11.4/12.3 (confirmed live). |
| MDC-R014 | mariadb_table_statistics_v1 selects AUTO_INCREMENT (the current counter value) alongside the TABLE_ROWS/DATA_LENGTH/INDEX_LENGTH sizing columns; NULL (no AI column) carried as absent (nil), never an error or fabricated zero; read-only; not HighSensitivity | TestMariaDBTableStatisticsAutoIncrement | COVERED | BEHAVIORAL | #677 / Analyzer #4004; evidence for the AUTO_INCREMENT-exhaustion-risk rule (headroom = type max vs current counter; type from mariadb_columns_v1). information_schema.TABLES metadata only. |
| MDC-R015 | mariadb_table_statistics_v1 selects TABLE_COLLATION; mariadb_columns_v1 selects CHARACTER_SET_NAME/COLLATION_NAME; NULL (non-string column) carried as absent (nil), never an error; read-only; not HighSensitivity | TestMariaDBTableStatisticsTableCollation, TestMariaDBColumnsCharsetCollation | COVERED | BEHAVIORAL | #684 / Analyzer #4001; per-table + per-column charset/collation evidence for the utf8mb4-readiness / charset-collation-mismatch rule (vs the database default from mariadb_schemata_v1). information_schema metadata only; no new privilege. |
| MDC-R016 | mariadb_global_variables_v1 extends its IN-list with the batch-2 observability (slow_query_log/long_query_time/log_output/performance_schema), replication/HA (gtid_strict_mode/gtid_domain_id/expire_logs_days/semi-sync master+slave/log_slave_updates), InnoDB-internals (adaptive_hash/flush_neighbors/change_buffering/read+write_io_threads) and server charset/collation (character_set_server/collation_server) variables; curated allowlist, no credentials, version-tolerant; MySQL-only names (super_read_only/gtid_mode/enforce_gtid_consistency/source+replica semi-sync/log_replica_updates) excluded | TestMariaDBGlobalVariablesBatch2, TestGlobalVariablesNoCredentialNames | COVERED | BEHAVIORAL | #679 / Analyzer #4004; global complement of MDC-R015 charset evidence; unblocks the observability/replication-config/InnoDB-internals rule tranches (MariaDB GTID/semi-sync naming). |
| MDC-R017 | mariadb_global_status_v1 extends its IN-list with the workload counters (Created_tmp_disk_tables/Created_tmp_tables/Select_scan/Select_full_join/Sort_merge_passes/Handler_read_rnd_next/Threads_created/Table_open_cache_hits+misses) and InnoDB-internals counters (buffer_pool_pages_dirty+total/buffer_pool_wait_free/log_waits/row_lock_waits+time/deadlocks); same counter set as MySQL (MYC-R015), present on both engines; cumulative counters; curated allowlist, no credentials, version-tolerant; names matched case-insensitively (MariaDB GLOBAL_STATUS uppercases them) | TestMariaDBGlobalStatusWorkloadInnodbCounters, TestGlobalStatusNoCredentialNames | COVERED | BEHAVIORAL | #678 / Analyzer #4004; GLOBAL_STATUS analog of the MDC-R016 batch-2 expansion; unblocks the workload-counter + InnoDB-internals rule tranches (incl. the deadlock-rate rule, cf. deadlock-observability #4009). |
| MDC-R018 | mariadb_user_accounts_v1 reads the read-only mysql.user VIEW with SELECT list exactly User/Host/plugin + computed boolean ((Password='' OR IS NULL) AND (authentication_string='' OR IS NULL)) AS has_empty_password; the hash columns are never selected, in the evidence, logs, or any error; lowest-exposure source chosen (NOT mysql.global_priv, whose JSON embeds the hash); documented owner-decision flag — the view does not show alternative auth plugins so plugin can be imprecise for ed25519/unix_socket/multi-auth accounts; metadata only, not HighSensitivity | TestMariaDBUserAccountsSecretFree, TestMariaDBUserAccountsReadsViewNotGlobalPriv, TestMariaDBCatalogNoPasswordColumn | COVERED | BEHAVIORAL | #693 / Analyzer #4004; MariaDB has no reliable hash-free single source — flagged for owner review; empty-password carried as the derived flag only. |
| MDC-R019 | mariadb_user_privileges_v1 = SELECT GRANTEE/PRIVILEGE_TYPE/IS_GRANTABLE FROM information_schema.USER_PRIVILEGES (global-privilege inventory for *.* sprawl + WITH GRANT OPTION); no hash column; baseline global SELECT sees all grantees; a permission denial is a non-fatal Err skip (MDC-R002); metadata only, not HighSensitivity | TestMariaDBUserPrivilegesCollector | COVERED | BEHAVIORAL | #693 / Analyzer #4004; secret-free by construction; no grant beyond baseline SELECT,PROCESS. |
| MDC-R020 | mariadb_global_variables_v1 additionally carries sql_mode (the comma-separated server SQL-mode flag string; shared MySQL/MariaDB server variable) on the same curated, version-tolerant IN-list; no credential variable; absent on a build returns no row (never an error); no data content; read-only, not HighSensitivity | TestMariaDBGlobalVariablesSQLMode, TestGlobalVariablesNoCredentialNames | COVERED | BEHAVIORAL | #686 / Analyzer #4010; feeds the Analyzer sql_mode advisory rule; same posture as MDC-R016/MDC-R018. |
| MDC-R021 | server_identity_v1 (neutral identity collector) carries the connected database_name via SELECT DATABASE() AS database_name, VERSION(); DATABASE() resolves to the target DSN dbname (internal/mysqlwire sets it). The Analyzer keys a database identity on server_identity_v1.database_name (not the engine-specific mariadb_identity_v1), so two targets on one MariaDB server (tpcc OLTP + tpch OLAP) are distinct cards instead of collapsing; perf_schema digests are server-wide (shared across the cards) but per-database schema/identity is distinct, matching the PostgreSQL current_database() path; NULL DATABASE() carried as absent, never an error | TestMariaDBServerIdentityDatabaseName | COVERED | BEHAVIORAL | #699; read-only SELECT; baseline SELECT, PROCESS only; not HighSensitivity; fixes MySQL/MariaDB OLAP databases collapsing into one Workbench card. |
| INV-MDC-01 | Collection never issues a non-SELECT | TestMariaDBCatalogReadOnly | COVERED | BEHAVIORAL | HasWrite over the whole catalog. |
| INV-MDC-02 | mariadb_processlist_v1 is HighSensitivity with INFO in SensitiveColumns | TestMariaDBProcesslistRedaction | COVERED | BEHAVIORAL | — |
| INV-MDC-03 | No query-text column (INFO/trx_query/DIGEST_TEXT) or locked-key data (lock_data) escapes the redaction contract | TestMariaDBCatalogNoUnredactedSensitiveColumn | COVERED | BEHAVIORAL | Catalog-wide, case-insensitive scan; exact-case SensitiveColumns membership. |
| INV-MDC-04 | No MariaDB collector selects a password/hash column (Password/authentication_string/any hash), no collector reads mysql.global_priv, and no security-collector evidence key is such a column; the empty-password signal is the derived boolean only | TestMariaDBCatalogNoPasswordColumn, TestMariaDBUserAccountsSecretFree, TestMariaDBUserAccountsReadsViewNotGlobalPriv | COVERED | BEHAVIORAL | #693; structural guard independent of redaction — the hash is never fetched. |
| MDC-dispatch (engine=mariadb routed via wire session + CatalogFor) | Backend-driven dispatch routes a mariadb target through the shared wire session with the MariaDB catalog; identity validated as mariadb (distinct from mysql); one engine=mariadb snapshot persisted | TestCollectTarget_MariaDBProductionBoundary, TestCollectTarget_MariaDBIdentityMismatchFails, TestMariaDBExportSerializationReconciles | COVERED | BEHAVIORAL | No per-engine dispatch/session edit; export catalogFor delegates to the same registry. |

## MariaDB collection (PR2: live qualification + CI integration job)

Spec: `specifications/mariadb-live-qualification.md` (ACTIVE, MDLQ-R001..R006,
INV-MDLQ-01..03). The normal cmd/signals daemon collects a real MariaDB (CI
service container `integration-mariadb`, a six-leg matrix (4 LTS + 2 rolling), + local Dev
Image) and exports through the production exporter; success asserted as
status='success' with reconciled evidence. Verifier shared with
SingleStore/MySQL (engine-generic). Harness:
`scripts/mariadb-dev-fixture.sh`, `scripts/mariadb-live-qual.sh`,
`internal/collector/mariadb_live_test.go` (//go:build mariadb_live),
`examples/mariadb-init.sql`, `examples/mariadb-daemon.yaml`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| MDLQ-R001 | Producer is the normal cmd/signals daemon; never direct Collect/CatalogFor or a standalone ZIP writer | TestMariaDBLiveCadenceQualification, TestMariaDBLiveExportReconciliation | COVERED | INTEGRATION | `//go:build mariadb_live`; driven by scripts/mariadb-live-qual.sh against the pinned MariaDB (CI and local fixture). |
| MDLQ-R002 | Each MariaDB snapshot passes VerifyCadenceSnapshot (engine=mariadb, every collector status='success', reconciled evidence, ids unique, restart appends) | TestMariaDBLiveCadenceQualification | COVERED | INTEGRATION | #638/#832. All registered collectors must succeed on all six lines (10.6/10.11/11.4/11.8/12.3 LTS + 13.1 rolling), with a per-leg version prefix via MARIADB_QUAL_VERSION_PREFIX. |
| MDLQ-R003 | Legitimate empty results are successes, never failures | TestMariaDBLiveCadenceQualification | COVERED | INTEGRATION | MariaDB catalog is all-green under SELECT,PROCESS across all six lines (Performance Schema enabled, standalone replication or Galera may be empty). |
| MDLQ-R004 | One exact snapshot passes VerifyExportReconciliation: metadata engine/version, no foreign PG collector, collected==persisted==exported, INFO redacted, manifest complete | TestMariaDBLiveExportReconciliation, TestMariaDBExportSerializationReconciles | COVERED | INTEGRATION | Live + deterministic serialization legs. |
| MDLQ-R005 | The MariaDB live qualification runs in CI as integration-mariadb and is a dependency of ci-gate | TestCIGateRequiresPostgreSQL | COVERED | STRUCTURAL | M0 guard asserts every integration-* job is in ci-gate.needs. |
| MDLQ-R006 | integration-mariadb is a six-leg matrix (10.6/10.11/11.4/11.8/12.3 LTS + 13.1 rolling), each pinned by digest with its own version prefix; dropping a required leg goes red | TestMariaDBVersionMatrixQualifiesLTS | COVERED | STRUCTURAL | #638/#832. Parses ci.yml integration-mariadb matrix; mirrors the MySQL matrix guard. |
| INV-MDLQ-01 | Collection is read-only; no writes beyond the one-time seed | TestMariaDBLiveCadenceQualification | COVERED | INTEGRATION | Collectors are SELECT-only (MDC-R001). |
| INV-MDLQ-02 | Dedicated container/service + isolated temp store; never touches a developer's own MariaDB | TestMariaDBLiveExportReconciliation | COVERED | INTEGRATION | mariadb-dev-fixture fail-closed, refuses existing container (#588); EXTERNAL mode for CI. |
| INV-MDLQ-03 | status='success' is the success signal; a row/snapshot count is never sufficient | TestMariaDBLiveCadenceQualification | COVERED | INTEGRATION | Shared verifier asserts status, not counts. |

## ClickHouse backend (CH-1 foundation, #558)

Spec: `specifications/clickhouse-backend.md` (ACTIVE, CHB-R001..R006,
INV-CHB-01..03). ClickHouse is a THIRD backend (native protocol via
clickhouse-go), not a MySQL-wire catalog add. CH-1 ships the backend foundation
+ a minimal identity catalog; the full system.* catalog is CH-2, live qual + CI
are CH-3. Package `internal/clickhouse`; session `internal/collector/clickhouse_session.go`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| CHB-R001 | SelectBackend(clickhouse)=BackendClickHouse; clickhouse in SupportedEngines | TestSelectBackend, TestValidateAcceptsClickHouseEngine | COVERED | BEHAVIORAL | Third backend value. |
| CHB-R002 | Session opens a native clickhouse-go connection from the normal TargetConfig + resolver; never pgx/MySQL-wire | TestCollectTarget_ClickHouseProductionBoundary | COVERED | BEHAVIORAL | Production boundary faked only at the DB/network seam; real clickhouse-go Open validated live against ClickHouse 24.8. |
| CHB-R003 | Session validates ClickHouse identity (non-empty version) before collecting; failure is target-scoped | TestIdentify, TestCollectTarget_ClickHouseProductionBoundary | COVERED | BEHAVIORAL | — |
| CHB-R004 | Persist via common InsertCollectionAtomic; permission-denied (497/ACCESS_DENIED) degrades to skipped | TestMapClickHouseCollection, TestCollectTarget_ClickHouseProductionBoundary | COVERED | BEHAVIORAL | — |
| CHB-R005 | Failed runs carry a canonical reason, never empty | TestMapClickHouseCollection | COVERED | BEHAVIORAL | classifyRunError → timeout/execution_error. |
| CHB-R006 | export.catalogFor(clickhouse) returns the ClickHouse catalog; reporting files contain only ClickHouse collectors | TestClickHouseExportSerializationReconciles | COVERED | BEHAVIORAL | The one reporting touch-point. |
| INV-CHB-01 | Collection never issues a non-SELECT | TestCatalogReadOnly | COVERED | BEHAVIORAL | HasWrite over the catalog. |
| INV-CHB-02 | pgx/MySQL-wire never used for a ClickHouse target | TestSelectBackend, TestCollectTarget_ClickHouseProductionBoundary | COVERED | BEHAVIORAL | Dedicated BackendClickHouse dispatch. |
| INV-CHB-03 | Other engines unchanged; ClickHouse purely additive | TestSelectBackend | COVERED | BEHAVIORAL | PG/SingleStore/MySQL/MariaDB untouched; new backend + dep. |

## ClickHouse collectors (CH-2, #559-#565)

Spec: `specifications/clickhouse-collectors.md` (ACTIVE, CHC-R001..R006,
INV-CHC-01..03). The full ClickHouse system.* diagnostic catalog (14 collectors)
replacing the CH-1 identity-only foundation; validated live against ClickHouse
24.8 (14/14 clean under GRANT SELECT ON system.*, query redacted).

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| CHC-R001 | Every catalog statement is a read-only SELECT over system.* | TestCatalogReadOnly | COVERED | BEHAVIORAL | HasWrite false for all 14. |
| CHC-R002 | A collector error does not abort the others | TestCollectPartialFailure | COVERED | BEHAVIORAL | Shared Collect runtime. |
| CHC-R003 | Empty system.* result (idle/single-node) is a successful zero-row collection, not a failure | TestCatalogExpectedSet | COVERED | BEHAVIORAL | Live-validated: replicas/merges/mutations/query_thread_log 0-row success on single node. |
| CHC-R004 | query_log + query_thread_log are HighSensitivity with query redacted | TestQueryLogRedaction | COVERED | BEHAVIORAL | query nilled under redactSensitive. |
| CHC-R005 | Catalog() is the 14-collector set, identity first; query-log bounded (recent + LIMIT) | TestCatalogExpectedSet | COVERED | BEHAVIORAL | — |
| CHC-R006 | clickhouse_parts_v1 bounded+aggregated per (db,table,partition): count()/sum(), GROUP BY, ORDER BY parts DESC, LIMIT; no per-part part_type | TestPartsCollectorBoundedAggregated | COVERED | BEHAVIORAL | #562. Payload-shape change → Analyzer consumer coordination (companion issue). Live boundary: multi-partition fixture. |
| INV-CHC-01 | Collection never issues a non-SELECT | TestCatalogReadOnly | COVERED | BEHAVIORAL | — |
| INV-CHC-02 | No query-text column escapes the redaction contract | TestQueryLogRedaction | COVERED | BEHAVIORAL | query_log + query_thread_log. |
| INV-CHC-03 | clickhouse_parts_v1 output cardinality ≤ 10000 regardless of part count | TestPartsCollectorBoundedAggregated | COVERED | BEHAVIORAL | Structural: GROUP BY partition + LIMIT 10000. |

## ClickHouse live qualification (CH-3, #566/#567)

Spec: `specifications/clickhouse-live-qualification.md` (ACTIVE, CHLQ-R001..R007,
INV-CHLQ-01..03). The normal cmd/signals daemon collects a real ClickHouse (CI
service container `integration-clickhouse` + local Dev Image, single-node) and
exports through the production exporter; success asserted as status='success'
with reconciled evidence. #566 adds a REPLICATED leg: a pinned 1-shard/2-replica
cluster + Keeper (`examples/clickhouse-cluster`, `scripts/clickhouse-cluster-fixture.sh`,
CI job `integration-clickhouse-replicated`) exercising the cluster-scope collectors
against real replication. Harness: `scripts/clickhouse-dev-fixture.sh`,
`scripts/clickhouse-cluster-fixture.sh`, `scripts/clickhouse-live-qual.sh`,
`internal/collector/clickhouse_live_test.go` (//go:build clickhouse_live),
`examples/clickhouse-init.sql`, `examples/clickhouse-cluster/*`,
`examples/clickhouse-daemon.yaml`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| CHLQ-R001 | Producer is the normal cmd/signals daemon; never direct Collect | TestClickHouseLiveCadenceQualification, TestClickHouseLiveExportReconciliation | COVERED | INTEGRATION | `//go:build clickhouse_live`; pinned ClickHouse 24.8 (CI service + local). |
| CHLQ-R002 | Each snapshot passes VerifyCadenceSnapshot (engine=clickhouse, every collector status='success', reconciled, ids unique, restart appends) | TestClickHouseLiveCadenceQualification, TestClickHouseLiveCadenceRejectsFailedFinalCollector, TestLiveCadenceWaitsForCommit | COVERED | INTEGRATION | Wait for a committed cycle, check every snapshot, reject a failed final collector without reporting success. |
| CHLQ-R003 | Legitimate empty system.* results are successes, never failures | TestClickHouseLiveCadenceQualification | COVERED | INTEGRATION | single-node replicas/merges/mutations empty = success. |
| CHLQ-R004 | One exact snapshot passes VerifyExportReconciliation: metadata engine/version, no foreign PG collector, collected==persisted==exported, query redacted, manifest complete | TestClickHouseLiveExportReconciliation, TestClickHouseExportSerializationReconciles, TestClickHouseDefaultQualificationRejectsUnredactedSQL | COVERED | INTEGRATION | Live + deterministic serialization legs. |
| CHLQ-R005 | The ClickHouse live qualification runs in CI as integration-clickhouse and is a dependency of ci-gate | TestCIGateRequiresPostgreSQL | COVERED | STRUCTURAL | M0 guard asserts every integration-* job in ci-gate.needs. |
| CHLQ-R006 | Replicated qualification: cluster-scope collectors surface real replication (system.clusters 2 replicas, system.replicas carries the ReplicatedMergeTree) via the pinned 2-replica cluster + Keeper; daemon qualifies against ch1 | TestClickHouseLiveCadenceQualification, TestCIGateRequiresPostgreSQL | COVERED | INTEGRATION | CI `integration-clickhouse-replicated` runs `clickhouse-cluster-fixture.sh up/verify` + the live-qual; proven locally (11 snapshots all success, verify: clusters=2, replicas=1). |
| CHLQ-R007 | Cluster-scope replica evidence requires SHOW-level visibility (SHOW TABLES on monitored db); baseline SELECT ON system.* alone yields zero system.replicas rows. Metadata grant only — role stays read-only | TestClickHouseLiveCadenceQualification | COVERED | INTEGRATION | Proven locally: signals_ro replicas=0 at baseline, =1 after `GRANT SHOW TABLES ON signals_demo.*`; INV-CHLQ-01 preserved. |
| INV-CHLQ-01 | Collection is read-only; no writes beyond the one-time seed | TestClickHouseLiveCadenceQualification | COVERED | INTEGRATION | SELECT-only (CHC-R001). |
| INV-CHLQ-02 | Dedicated container/service + isolated temp store; never touches a developer's own ClickHouse | TestClickHouseLiveExportReconciliation | COVERED | INTEGRATION | clickhouse-dev-fixture fail-closed, refuses existing container (#588). |
| INV-CHLQ-03 | status='success' is the success signal; a row/snapshot count is never sufficient | TestClickHouseLiveCadenceQualification | COVERED | INTEGRATION | Shared verifier asserts status. |

## MySQL statement-digest workload collector (#540)

Adds `mysql_statement_digests_v1` (performance_schema.events_statements_summary_by_digest,
top-200 by latency) — MySQL's query-workload signal (analogue of pg_stat_statements).
Spec: `specifications/mysql-collectors.md` (MYC-R004 extended to DIGEST_TEXT).
Validated live against MySQL 8.4 (full 10-collector catalog clean via the daemon;
DIGEST_TEXT redacted end-to-end).

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| MYC-R004 (digest) | mysql_statement_digests_v1 is HighSensitivity with DIGEST_TEXT redacted (normalized sample SQL) | TestMySQLStatementDigestsRedaction, TestMySQLLiveExportReconciliation | COVERED | BEHAVIORAL | #540. Deterministic redaction + live reconciliation (redaction held). |
| MYC-540-01 | The digest collector is a read-only SELECT, bounded (top-200 by latency), empty when Performance Schema is off, NULL-digest overflow row included | TestMySQLCatalogReadOnly, TestMySQLCatalogExpectedSet, TestMySQLLiveCadenceQualification | COVERED | BEHAVIORAL | 10-collector catalog; live 12-snapshot cadence all status=success. A digest id is never equated with a PostgreSQL queryid (engine-native evidence). |

## #558 — ClickHouse connection hardening (TLS)

Spec: `specifications/clickhouse-connection-hardening.md` (ACTIVE, CCH-R001..R005,
INV-CCH-01..03). The configured sslmode + CA now reach the native driver (the F1
bug); verify crypto is the shared `internal/dbtls` (hermetic TLS tests). Mirrors
SCH-R001/R002/R003; PostgreSQL + MySQL-wire TLS unchanged.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| CCH-R001 | verify-full verifies chain + hostname against the configured CA | TestResolveTLS_VerifyFullSetsServerName, TestBuildVerified_VerifyFullTrustedCASucceeds, TestBuildVerified_VerifyFullRejectsUntrustedAndHostname | COVERED | BEHAVIORAL | #558. dbtls hermetic TLS listener proves accept/reject. |
| CCH-R002 | verify-ca verifies chain, not hostname | TestResolveTLS_VerifyCAChainNotHostname, TestBuildVerified_VerifyCAIgnoresHostnameButChecksChain | COVERED | BEHAVIORAL | #558. Wrong host accepted under trusted CA; untrusted CA rejected. |
| CCH-R003 | TLS-required mode never plaintext; verify mode fails closed on bad CA; unknown sslmode errors | TestResolveTLS_RequireEncryptsNoVerify, TestOpen_VerifyModeBadCAFailsClosed, TestResolveTLS_UnknownModeErrors, TestBuildVerified_FailsClosedOnBadCA | COVERED | BEHAVIORAL | #558. Open resolves TLS before dialing. |
| CCH-R004 | disable/empty sslmode = plaintext (explicit opt-out) | TestResolveTLS_DisablePlaintext | COVERED | BEHAVIORAL | #558. nil tls.Config only for disable/empty. |
| CCH-R005 | Session passes target sslmode + root CA into the native connector | TestClickHouseConnConfigCarriesTLS | COVERED | BEHAVIORAL | #558. clickHouseConnConfig maps SSLMode/SSLRootCertFile (the F1 fix). |
| INV-CCH-01 | A configured verify mode never silently downgrades to plaintext/unverified | TestOpen_VerifyModeBadCAFailsClosed, TestResolveTLS_DisablePlaintext | COVERED | BEHAVIORAL | #558. |
| INV-CCH-02 | PostgreSQL/MySQL-wire TLS behavior unchanged | — | COVERED | DOC | #558 adds a ClickHouse-only TLS path; mysqlwire + pgx untouched. |
| INV-CCH-03 | No credential/CA-private material logged or persisted | — | COVERED | DOC | CA file path is non-secret; password used only to dial. |

## #565 — ClickHouse least-privilege grants

Spec: `specifications/clickhouse-grants.md` (ACTIVE, CHG-R001..R004, INV-CHG-01..02).
Source-permission-first: baseline = SELECT on the 11 metadata system.* tables (no
cross-user query visibility); the query-log collectors need an OPTIONAL grant and
degrade to skipped without it. Grant ladder confirmed live (ClickHouse 24.8).

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| CHG-R001 | Baseline = SELECT on the 11 metadata system.* tables; read-only; collects 12/14, no cross-user query visibility | TestOptionalGrantSurfaceIsQueryLogsOnly | COVERED | BEHAVIORAL | #565. Confirmed live: 11 metadata OK, writes ACCESS_DENIED. |
| CHG-R002 | query_log/query_thread_log collectors need the optional grant; degrade to skipped (497) without it, never failed | TestOptionalGrantSurfaceIsQueryLogsOnly | COVERED | BEHAVIORAL | #565. Reuses CHB-R004 degrade; confirmed live (ACCESS_DENIED on baseline role). |
| CHG-R003 | Optional query-log grant exposes cross-user query text and is separately approved; Signals redacts query (defense in depth) | TestQueryLogCollectorRedactsQuery | COVERED | BEHAVIORAL | #565. query redacted; normalized_query_hash identity retained. |
| CHG-R004 | No write/admin/SYSTEM grant ever required; SELECT-only | — | COVERED | DOC | #565. Confirmed live: CREATE/INSERT denied under SELECT-only. |
| INV-CHG-01 | Collection never requires more than SELECT on system.* tables | — | COVERED | DOC | #565. |
| INV-CHG-02 | Broad cross-user query-log visibility is opt-in, never conferred by the baseline | TestOptionalGrantSurfaceIsQueryLogsOnly | COVERED | BEHAVIORAL | #565. Baseline excludes query logs; surface guarded against catalog drift. |

## #545 — MySQL least-privilege grants + cross-user exposure

Spec: `specifications/mysql-grants.md` (ACTIVE, MYG-R001..R004). Configuration
decision: SELECT+PROCESS baseline; PROCESS broadens PROCESSLIST/INNODB_TRX to all
sessions. The controls for live SQL and normalized digest text are independent.
Grant model exercised by the integration-mysql live qualification.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| MYG-R001 | Baseline SELECT+PROCESS covers the registered MySQL catalog without write/admin privileges | TestMySQLLiveCadenceQualification, TestMySQLCatalogReadOnly, TestMySQLGrantCatalogCount | COVERED | BEHAVIORAL | TC-MYG-01/03/04, #545/#1009. Registry count includes server_identity_v1. |
| MYG-R002 | PROCESS is the only privilege beyond SELECT; broadens PROCESSLIST/INNODB_TRX to all sessions | — | COVERED | DOC | #545. Documented MySQL privilege semantics; empirically observed. |
| MYG-R003 | HighSensitivity covers INFO/trx_query/LOCK_DATA and the separately controlled DIGEST_TEXT | TestMySQLCatalogNoUnredactedSensitiveColumn, TestMySQLInnodbTransactionsRedaction, TestMySQLDataLocksRedaction, TestSQT04_Independent | COVERED | BEHAVIORAL | #545. Reuses MYC-R004/R008 catalog redaction guard. |
| MYG-R004 | No elevated/optional grant; replication/GR absence is legitimate empty | TestMySQLCatalogExpectedSet, TestMySQLLiveExportReconciliation | COVERED | BEHAVIORAL | #545. Standalone returns empty, not failed. |

## #626 — MariaDB least-privilege grants + cross-user exposure

Spec: `specifications/mariadb-grants.md` (ACTIVE, MDG-R001..R004). MariaDB-distinct
(perf_schema off by default; Galera not Group Replication; InnoDB views in
information_schema). SELECT+PROCESS baseline; cross-user SQL / locked data redacted
by default. Grant model exercised by the integration-mariadb live qualification.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| MDG-R001 | Baseline SELECT+PROCESS covers all 15 collectors; no write/admin ever required | TestMariaDBLiveCadenceQualification, TestMariaDBCatalogReadOnly | COVERED | BEHAVIORAL | #626. 15/15 status=success live; catalog is SELECT-only. |
| MDG-R002 | PROCESS is the only privilege beyond SELECT; broadens PROCESSLIST/INNODB_TRX/INNODB_LOCKS to all sessions | — | COVERED | DOC | #626. Documented MariaDB privilege semantics; empirically observed. |
| MDG-R003 | Cross-user SQL / locked data (INFO/trx_query/lock_data/DIGEST_TEXT) is HighSensitivity + redacted by default | TestMariaDBCatalogNoUnredactedSensitiveColumn, TestMariaDBInnodbTransactionsRedaction, TestMariaDBInnodbLocksRedaction | COVERED | BEHAVIORAL | #626. Reuses MDC-R004/R008 catalog redaction guard. |
| MDG-R004 | No elevated grant; perf_schema-off / standalone / Galera-not-connected are legitimate empty | TestMariaDBCatalogExpectedSet, TestMariaDBLiveExportReconciliation | COVERED | BEHAVIORAL | #626. Empty, not failed. |

## #625/#547 — version support policy + MySQL 8.0 qualification

Specs: `specifications/version-support-policy.md` (ACTIVE, VSP-R001..R006,
INV-VSP-01/02) + `specifications/mysql-support.md` (ACTIVE, MYS-R001/R002) +
`specifications/mariadb-support.md` (ACTIVE, MDS-R001/R002, #638).
Tiered qualified/best-effort/unsupported/unknown per engine (honest per-vendor
release models). MySQL 8.0, 8.4, 9.7 and 26.10 run in integration-mysql.
MariaDB 10.6, 10.11, 11.4, 11.8, 12.3 and 13.1 run in integration-mariadb.
MariaDB 13.0 remains best-effort.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| VSP-R001 | "Qualified" = live CI against a pinned image, all collectors status=success; no claim without evidence | TestMySQLVersionMatrixQualifies80And84, TestMySQLLiveCadenceQualification | COVERED | BEHAVIORAL | #625. Pinned digests + green live quals. |
| VSP-R002 | MySQL 8.0, 8.4, 9.7 and 26.10 qualify independently. Other Innovation releases remain best-effort. | TestMySQLVersionMatrixQualifies80And84 | COVERED | STRUCTURAL | #625/#547. Parses ci.yml integration-mysql matrix; red if any leg dropped. 8.0.46 + 9.7.4 verified live without version-specific SQL. |
| VSP-R003 | Each engine policy independent; MariaDB never inferred from MySQL | TestMariaDBVersionMatrixQualifiesLTS, TestMySQLVersionMatrixQualifies80And84 | COVERED | STRUCTURAL | #625/#638. Independent MySQL + MariaDB matrix guards; a green MySQL matrix establishes nothing for MariaDB. |
| VSP-R004 | Preserve real version and evidence while skipping unavailable catalog objects on best-effort versions | TestBestEffortCatalogErrors, TestBestEffortPostgresErrors, TestBestEffortPostgresCatalog, TestIntegration_BestEffortVersions | COVERED | BEHAVIORAL | TC-VSP-03, #829. |
| VSP-R005 | Support docs, config validation, and CI matrix agree (this spec is the source) | TestMySQLVersionMatrixQualifies80And84 | COVERED | BEHAVIORAL | #625. mysql-support.md + matrix cite the policy. |
| INV-VSP-01 | No qualification claim without a pinned live-CI image + green result | TestMySQLVersionMatrixQualifies80And84 | COVERED | BEHAVIORAL | #625. |
| INV-VSP-02 | Preserve real version and evidence while skipping unavailable catalog objects on best-effort versions | TestBestEffortCatalogErrors, TestBestEffortPostgresErrors, TestBestEffortPostgresCatalog, TestIntegration_BestEffortVersions | COVERED | BEHAVIORAL | TC-VSP-03, #829. |
| MYS-R001 | MySQL support page carries no independent claim; agrees with the cited specs | TestMySQLVersionMatrixQualifies80And84 | COVERED | DOC | #547. Index cites VSP/MYG/MYC/ECONN/WMM. |
| MYS-R002 | MySQL distinguishes qualified lines from best-effort versions per VSP-R004 | TestMySQLVersionMatrixQualifies80And84 | COVERED | BEHAVIORAL | #547. One image never qualifies the whole 8.x line. |
| VSP-R006 | MariaDB 10.6, 10.11, 11.4, 11.8, 12.3 and 13.1 qualified separately. 13.0 is best-effort. | TestMariaDBVersionMatrixQualifiesLTS | COVERED | STRUCTURAL | #638/#832. Parses ci.yml integration-mariadb matrix; red if any leg dropped. All lines verified live (15/15 collectors success, no version-specific SQL; INNODB_LOCKS/LOCK_WAITS present on all). |
| MDS-R001 | MariaDB support page carries no independent claim; agrees with the cited specs | TestMariaDBVersionMatrixQualifiesLTS | COVERED | DOC | #638. Index cites VSP/MDG/MDC/ECONN/WMM. |
| MDS-R002 | MariaDB distinguishes qualified lines from best-effort versions per VSP-R004 | TestMariaDBVersionMatrixQualifiesLTS | COVERED | BEHAVIORAL | #638/#832. One image never qualifies another line. |

## #530 — producer conformance corpus

Spec: `specifications/conformance-corpus.md` (ACTIVE, CC-R001..R005, INV-CC-01/02).
Real Signals production-exporter artifacts for MySQL/MariaDB/ClickHouse, generated
via `scripts/gen-conformance-corpus.sh` (the `SIGNALS_CORPUS_OUT` hook in the three
`*-live-qual.sh` scripts), with provenance under
`features/signals/conformance-corpus/*.provenance.json`. Consumer-side proof lives
in Analyzer #3890 (`engine_conformance_producer_test.go` through `RunWithConfig`).

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| CC-R001 | Artifacts are real daemon→exporter output, captured verbatim after the live verifier passes; never hand-edited | TestMySQLLive*, TestMariaDBLive*, TestClickHouseLive* (producer) + Analyzer engine_conformance_producer_test | COVERED | INTEGRATION | #530. emit_conformance_artifact runs only after `go test -tags *_live` passes. |
| CC-R002 | Provenance records commit/engine/version/fixture/mechanism/sha256 | — | COVERED | DOC | #530. features/signals/conformance-corpus/*.provenance.json + Analyzer PROVENANCE.md. |
| CC-R003 | Corpus reproducible from the recorded commit via gen-conformance-corpus.sh | — | COVERED | DOC | #530. Pinned dev fixtures; deterministic seed. |
| CC-R004 | Artifacts carry representative evidence (identity/version/status/table-stats/digests; MySQL/MariaDB Tier-1 columns+index) | Analyzer engine_conformance_producer_test | COVERED | INTEGRATION | #530. MySQL 18 / MariaDB 17 / ClickHouse 14 collectors, status=success. |
| CC-R005 | Loop proven against the real Analyzer consumer; validation never weakened; disagreement attributed to the violating side | Analyzer engine_conformance_producer_test (ingest→dispatch→normalize) | COVERED | INTEGRATION | #530/#3890. 3 engines PASS; SingleStore stays green; PG regression control. run_scope=snapshot tolerated (forward-compat), flagged for Analyzer enum reconciliation. |
| INV-CC-01 | No writes to the target beyond the one-time seed | TestMySQLLive*, TestMariaDBLive*, TestClickHouseLive* | COVERED | INTEGRATION | #530. Inherits live-qual read-only invariant. |
| INV-CC-02 | SIGNALS_CORPUS_OUT hook inert when unset (CI unaffected) | — | COVERED | DOC | #530. Gated `[ -n "${SIGNALS_CORPUS_OUT:-}" ]`. |

## #624 — Semantic collector qualification (lifecycle gate)

Spec: `specifications/semantic-collector-qualification.md` (ACTIVE). Acceptance:
`specifications/semantic-collector-qualification.acceptance.md`. A semantic-value
assertion is a REQUIRED step in the collector-qualification lifecycle:
`status='success'` and row-count reconciliation are never sufficient for
`semantically_qualified`. Registry + verifier:
`internal/collector/semantic_qual.go`; deterministic no-Docker gate:
`internal/collector/semantic_qual_test.go`; live legs reuse the registry in
`singlestore_live_test.go` / `clickhouse_live_test.go` and the Replay Tier-1
verifier in `mysql_live_test.go` / `mariadb_live_test.go`. POC-minimum: one
representative semantically-qualified collector per engine; exhaustive
per-collector coverage is the 2.0 scope.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| SCQ-R001 | Checked-in registry maps each engine to its qualified collectors with critical fields, kinds, units, and zero-row legitimacy | TestSemanticQual_RepresentativeProofPerEngine, TestSemanticQual_LevelsAreDistinctAndHonest | COVERED | BEHAVIORAL | SemanticQualRegistry() + SemanticContract; representative per engine (POC). |
| SCQ-R002 | Verifier asserts emitted VALUES (required present/non-empty, numeric parses, identifier clean), never status/row-count | TestSemanticQual_ExecutionWithoutValuesIsNotQualification, TestSemanticQual_ZeroRowLegitimacy | COVERED | BEHAVIORAL | A status-success row with a wrong value is rejected. |
| SCQ-R003 | A semantically_qualified contract must have a non-empty field set or a dedicated verifier (teeth) | TestSemanticQual_SemanticallyQualifiedHasTeeth | COVERED | BEHAVIORAL | EffectiveVerifier() nil ⇒ lifecycle violation; no status-only semantic claim. |
| SCQ-R004 | Every engine in SupportedEngines has >=1 semantically_qualified representative whose verifier passes a controlled fixture | TestSemanticQual_RepresentativeProofPerEngine | COVERED | BEHAVIORAL | PG/SS/MySQL/MariaDB/ClickHouse all covered deterministically. |
| SCQ-R005 | A deliberately altered field value makes the verifier fail deterministically | TestSemanticQual_TamperedValueFails | COVERED | BEHAVIORAL | Per-engine tamper (non-numeric, blanked identifier, broken ordinal). |
| SCQ-R006 | PostgreSQL output stays covered; representative contract here + full producer regression in the PG fixtures | TestSemanticQual_RepresentativeProofPerEngine | COVERED | BEHAVIORAL | bloat_estimate_v1 representative; PG regression unchanged. |
| SCQ-R007 | Registry declares only the real level reached; executed/structurally_validated never reported as semantically qualified | TestSemanticQual_LevelsAreDistinctAndHonest | COVERED | BEHAVIORAL | Levels are distinct strings; honesty asserted. |
| SCQ-INV-1 | status='success' + reconciliation are necessary but NOT sufficient for semantic qualification | TestSemanticQual_ExecutionWithoutValuesIsNotQualification | COVERED | BEHAVIORAL | The governing invariant: collector success != qualification. |
| SCQ-INV-2 | Additive: existing cadence/reconciliation/Tier-1 verifiers and PostgreSQL behaviour unchanged | — | COVERED | DOC | New file only; MySQL/MariaDB Tier-1 reused verbatim. |
| SCQ-INV-3 | Deterministic pass/fail and violation ordering for identical input | TestSemanticQual_TamperedValueFails | COVERED | BEHAVIORAL | Row-then-field ordering; pure function of payload. |

## CI Supply-Chain Tool Pinning (`specifications/ci-tool-pinning.md`, #733)

CI verifies the `kube-linter` and `conftest` release tarballs against pinned
SHA-256 digests before extraction (audit A8). `scripts/install-pinned-tool.sh`
stages the download, verifies the digest, and extracts only on match; the
`ci.yml` install steps call it with pinned digests. Acceptance:
`specifications/ci-tool-pinning.acceptance.md`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| SCT-R001 | CI verifies each pinned tool tarball against an expected SHA-256 before extraction; no unverified download piped into tar | TestCIPinnedTool_MatchingDigestExtracts, TestCIPinnedTool_WorkflowPinsBothTools | COVERED | BEHAVIORAL | Verified fixture extracts; ci.yml pins both digests via the script. |
| SCT-R002 | Mismatch / missing download / malformed pin / absent member fail closed (no extract, no execute) | TestCIPinnedTool_AlteredBytesRejected, TestCIPinnedTool_MissingDownloadRejected, TestCIPinnedTool_MalformedDigestRejected, TestCIPinnedTool_MissingMemberRejected | COVERED | BEHAVIORAL | Each failure mode exits non-zero and leaves nothing extracted. |
| SCT-R003 | Installer preserves transient-network retry, fails on HTTP error, dependency-free beyond bash/curl/tar/sha256 | TestCIPinnedTool_MissingDownloadRejected | COVERED | BEHAVIORAL | `curl --retry` with `-f`; `sha256sum`/`shasum` fallback. |
| SCT-R004 | Expected digests recorded with version/URL in ci.yml; update procedure documented | TestCIPinnedTool_WorkflowPinsBothTools | COVERED | STRUCTURAL | Digests pinned next to versions; procedure in the spec. |
| SCT-R005 | Only transient CI pulls retry, always with the same digest and a fixed limit | TestCIPinnedPull, TestCIPinnedPullJobs | COVERED | BEHAVIORAL | Simulated Docker failures and workflow checks (#958). |
| SCT-R006 | Exclude built commands from Git and Docker inputs | TestSupplyChainCommandOutputs | COVERED | STRUCTURAL | Command sources remain available for qualification. |
| SCT-R007 | Pin Semgrep by digest and G3 signing wheels by hash | TestSupplyChainTools | COVERED | STRUCTURAL | CI and G3 workflows (#45). |
| SCT-R008 | Keep builder, CI and staged binaries on the patched Go version | TestSupplyChainGoVersion | COVERED | STRUCTURAL | Check embedded Go version before release checksums. |
| INV-SCT-01 | CI never extracts/executes tool bytes whose identity has not matched a pinned digest | TestCIPinnedTool_MatchingDigestExtracts, TestCIPinnedTool_AlteredBytesRejected | COVERED | BEHAVIORAL | Match extracts; mismatch does not. |
| INV-SCT-02 | A tool version bump cannot land without a digest update | TestCIPinnedTool_WorkflowPinsBothTools | COVERED | STRUCTURAL | Changed URL with stale digest fails the gate. |

## Export Collection-Time Policy Provenance (`specifications/export-collection-provenance.md`, #729)

Per-snapshot collection-time sensitivity/unsafe policy (migration 009, nullable
tri-state) so an export describes its included evidence honestly — uniform only
when every packaged snapshot agrees, else "mixed"/"unknown", never the current
exporter's flag stamped over history (audit A3). Acceptance:
`specifications/export-collection-provenance.acceptance.md`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| CTP-R001 | Each snapshot records its collection-time unsafe/high-sensitivity policy immutably | TestInsertSnapshot_PersistsCollectionPolicy | COVERED | BEHAVIORAL | Collector sets policy at insert; round-trips via store. |
| CTP-R002 | Tri-state policy; pre-#729 rows read unknown; migration 009 invents nothing | TestMigration009_DoesNotInventLegacyPolicy, TestCTP_UnknownLegacyNotInvented | COVERED | BEHAVIORAL | Nullable columns, no backfill UPDATE. |
| CTP-R003 | metadata.json collection_policy aggregate: uniform only on agreement, else mixed/unknown | TestCTP_UniformPolicyReported, TestCTP_MixedHistoryNotFalselyClean, TestCTP_UnknownLegacyNotInvented, TestCTP_KnownPlusUnknownIsMixed | COVERED | BEHAVIORAL | Current exporter flag never advertised over mixed/unknown history. |
| CTP-R004 | snapshots.ndjson carries each snapshot's collection-time policy (true/false/null) | TestCTP_SnapshotNdjsonCarriesPerCyclePolicy | COVERED | BEHAVIORAL | Per-cycle provenance attribution. |
| CTP-R005 | Opt-out suppresses future collection only; top-level flags describe the export process | TestCTP_MixedHistoryNotFalselyClean | COVERED | DOC | `collection_policy.semantics` string + spec; existing keys clarified. |
| INV-CTP-01 | A uniform true/false is reported only when every packaged snapshot agrees | TestCTP_MixedHistoryNotFalselyClean, TestCTP_KnownPlusUnknownIsMixed | COVERED | BEHAVIORAL | Mixed/known+unknown never reads as uniform. |
| INV-CTP-02 | Unknown policy is explicit and never replaced by a fabricated value | TestCTP_UnknownLegacyNotInvented, TestMigration009_DoesNotInventLegacyPolicy | COVERED | BEHAVIORAL | NULL preserved through upgrade and export. |

## Collector Shutdown Join (`specifications/collector-shutdown-join.md`, #731)

Every daemon shutdown path (signal and server-error) cancels and joins the
collector goroutine within a bounded deadline before closing the store, so
in-flight collection is not raced by store.Close and the goroutine is not leaked
(audit A7a). Acceptance: `specifications/collector-shutdown-join.acceptance.md`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| SHUT-R001 | Every shutdown path cancels + joins the collector before closing the store | TestJoinCollector_FinishesBeforeDeadline, TestJoinCollector_FinishesJustInTime | COVERED | BEHAVIORAL | joinCollector waits for the goroutine's done signal. |
| SHUT-R002 | Join bounded by a positive finite deadline; proceed with warning on elapse | TestJoinCollector_TimesOutWhenCollectorHangs, TestCollectorShutdownTimeout_Bounded | COVERED | BEHAVIORAL | 20s default; returns false, does not hang exit. |
| SHUT-R003 | Server-error path cancels+joins before returning the error | TestJoinCollector_FinishesBeforeDeadline | COVERED | BEHAVIORAL | errCh path no longer returns early; cancel()+join then return serverErr. |
| INV-SHUT-01 | store.Close never runs while the collector is still running within deadline | TestJoinCollector_FinishesJustInTime | COVERED | BEHAVIORAL | Deferred close reached only after join returns. |
| INV-SHUT-02 | Collector goroutine always signalled to stop on exit; not leaked | TestJoinCollector_TimesOutWhenCollectorHangs | COVERED | BEHAVIORAL | cancel() invoked on both paths. |

## Singleton Store Upgrade Lifecycle (`specifications/singleton-store-upgrade.md`, #718)

The collector Deployment pins `strategy.type: Recreate` so the single-writer
SQLite store has exactly one owner across an upgrade (stop-before-start), rather
than the Kubernetes-default RollingUpdate that would surge a second writer
(audit F12). Acceptance: `specifications/singleton-store-upgrade.acceptance.md`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| STO-R001 | Deployment uses strategy.type Recreate, never RollingUpdate | TestHelm_DeploymentUsesRecreateStrategy | COVERED | STRUCTURAL | helm render asserts Recreate; skips if helm CLI absent. |
| STO-R002 | Upgrade contract (stop-before-start, bounded downtime, forward-only schema, backup rollback) documented | — | COVERED | DOC | docs/install/kubernetes-production.md upgrade section. |
| INV-STO-01 | At most one collector pod owns the SQLite store at any time | TestHelm_DeploymentUsesRecreateStrategy | COVERED | STRUCTURAL | Recreate forbids a co-mounting surge pod. |

## NetworkPolicy Egress Composition (`specifications/networkpolicy-egress-composition.md`, #727)

The opt-in restrictive NetworkPolicy permits egress for every configured target
port (primary + `targets[]`) and provides an operator-scoped `extraEgress`
passthrough for cloud-credential / S3-export endpoints, without weakening
default-deny or adding blanket internet egress (audit A1). Acceptance:
`specifications/networkpolicy-egress-composition.acceptance.md`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| NPE-R001 | Egress permits every configured target port, not just the primary | TestHelm_EgressCoversAllTargetPorts | COVERED | STRUCTURAL | Distinct ports from target.port + targets[].port. |
| NPE-R002 | Operator-scoped extraEgress passthrough for cloud/S3 endpoints | TestHelm_EgressExtraEgressPassthrough | COVERED | STRUCTURAL | Rendered verbatim; empty by default. |
| NPE-R003 | No weakening of default-deny; no blanket 0.0.0.0/0 egress added | TestHelm_EgressNoBlanketInternetByDefault | COVERED | STRUCTURAL | Only operator-configured CIDRs/ports. |
| INV-NPE-01 | No egress destination broader than operator config | TestHelm_EgressNoBlanketInternetByDefault | COVERED | STRUCTURAL | targetCIDRs + kubeDNS + extraEgress only. |

## Cloud API Port Binding (`specifications/cloud-api-binding.md`, #719)

Under Docker bridge networking the daemon binds the container interface
(`0.0.0.0:8081`) so the host publish reaches it, while the host publication
stays loopback-restricted (`127.0.0.1:8081:8081`) so other hosts cannot — fixing
the Azure/GCP host-side control-plane reachability (audit F13). Acceptance:
`specifications/cloud-api-binding.acceptance.md`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| CAB-R001 | Bridge templates bind the container interface (0.0.0.0:8081), not loopback | TestCloudTemplates_BindContainerInterface | COVERED | STRUCTURAL | Azure/GCP terraform + bicep. |
| CAB-R002 | Host publish stays loopback-restricted (127.0.0.1:8081:8081), never all-interfaces | TestCloudTemplates_HostPublishStaysLoopback | COVERED | STRUCTURAL | No external exposure introduced. |
| INV-CAB-01 | No change widens reachability beyond the VM itself | TestCloudTemplates_HostPublishStaysLoopback | COVERED | STRUCTURAL | Loopback-published + token-authenticated. |
## Apply Config-Only Helm Changes (`specifications/config-apply-on-upgrade.md`, #728)

The pod template carries a `checksum/config` annotation derived from the target
ConfigMap, so a config-only `helm upgrade` changes the pod template and rolls
the pod (single-store-safe via Recreate, #718) — the daemon has no config
watcher, so otherwise a changed ConfigMap would leave the old target set active
(audit A2). Acceptance: `specifications/config-apply-on-upgrade.acceptance.md`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| CAU-R001 | Pod template carries checksum/config so a config change rolls the pod | TestHelm_ConfigChangeRollsPod | COVERED | STRUCTURAL | sha256 of rendered configmap.yaml. |
| CAU-R002 | Annotation tracks ConfigMap only; unrelated changes do not restart | TestHelm_NonConfigChangeDoesNotRollPod | COVERED | STRUCTURAL | Image-tag edit leaves checksum unchanged. |
| INV-CAU-01 | After a config-changing upgrade the running pod reflects the new ConfigMap | TestHelm_ConfigChangeRollsPod | COVERED | STRUCTURAL | New pod template → rollout. |
| INV-CAU-02 | Config-triggered rollout preserves single-store ownership (Recreate) | TestHelm_ConfigChangeRollsPod | COVERED | DOC | Pairs with STO-R001 (#718). |

## Helm Per-Target Engine & Config Mapping (`specifications/helm_multi_target.md`, #976)

The Helm chart renders `engine` (and every other supported per-target field)
for BOTH the single `.Values.target` and every `.Values.targets[]` item via one
shared `signals.target.render` helper, with engine-aware port/dbname defaults,
so non-PostgreSQL and heterogeneous installs are expressible through Helm.
Previously `engine` (and `secret_json_key`/`max_cache_ttl`/`enabled`/
`collectors`) were silently dropped, forcing every Helm-configured target to
PostgreSQL. An unsupported engine fails rendering (schema enum + template
`fail`), never a silent downgrade.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| HMT-R008 | Both target surfaces render per-target `engine` when set via a shared helper | TestHelm_SingleTarget_EngineRendered, TestHelm_MultiTarget_HeterogeneousEngines (`tests/signals_helm_multi_target_test.go`); helm-target-engine-render-test.sh | COVERED | BEHAVIORAL | Single MySQL target + heterogeneous 2 PostgreSQL + 1 MySQL list both carry the correct `engine`. |
| HMT-R009 | Engine-aware default port (5432/3306/9000); `postgres` dbname only for PostgreSQL | TestHelm_SingleTarget_EngineRendered, TestHelm_MultiTarget_HeterogeneousEngines | COVERED | BEHAVIORAL | MySQL target renders port 3306 and NO `dbname: postgres` (ECONN-R002). |
| INV-HMT-03 | Chart never silently downgrades an engine; verbatim render or explicit fail | TestHelm_Target_UnsupportedEngineFailsRender | COVERED | BEHAVIORAL | Unsupported engine fails render. |
| FC-HMT-ENGINE | An engine outside SupportedEngines fails `helm template` (schema enum + template `fail`) | TestHelm_Target_UnsupportedEngineFailsRender; helm-target-engine-render-test.sh | COVERED | BEHAVIORAL | Fail-closed; actionable error names the engine. |
| HMT-R010 | Explicit false/0/empty survives render verbatim (presence-based, not truthiness) | TestHelm_Target_EnabledFalsePreserved, TestHelm_Target_ExplicitEmptyDbnamePreservedOnPostgres, TestHelm_Target_ExplicitPortPreserved, TestHelm_Target_FalseZeroEmpty_LoadsThroughRealLoader (`tests/signals_helm_multi_target_test.go`); helm-target-engine-render-test.sh | COVERED | BEHAVIORAL | `enabled: false`, explicit `dbname: ""` on PG (not overridden to `postgres`), explicit port all survive render AND round-trip through `config.Load`. |
| HMT-R011 | Heterogeneous runtime acceptance is a MANDATORY, aggregated gate at both merge (ci-gate) and release (G_HELM_HET), digest-bound, no hollow gate (#978) | TestCIGateHasNoHollowDependencies (`tests/ci_postgresql_gate_test.go`); qualification-selftest.sh | COVERED | BEHAVIORAL | ci-gate aggregates every need incl helm-heterogeneous-runtime; qualify-candidate lists G_HELM_HET mandatory + pulls candidate chart by digest; aggregator rejects on missing/failed G_HELM_HET or G6_PVC. |
| FC-HMT-UNKNOWN-FIELD | An unsupported/denylisted target field reaching signals.yaml is rejected by the loader (CFG-R001) | TestHelm_Target_UnknownFieldRejectedByLoader | COVERED | BEHAVIORAL | `config.Load` fails loud and names the offending key. |
| FC-HMT-AUTH-TLS | A token/secret method + sslmode weaker than verify-full (FC006) is a hard ValidateStrict error | TestHelm_Target_IncompatibleAuthTLSRejected | COVERED | BEHAVIORAL | Rendered chart loads then ValidateStrict rejects; runtime acceptance also exercises it. |

## GCP Startup Reconcile Idempotency (`specifications/gcp-startup-idempotency.md`, #732)

The GCP startup reconcile reuses an existing operator token and reconciles the
collector container by name (start if present, run only if absent) instead of an
unconditional token-mint + `docker run` that failed on re-run/reboot name clash
and orphaned operator access (audit A7b). The logic lives in a single shared
`reconcile-collector.sh` embedded by the terraform startup script. Acceptance:
`specifications/gcp-startup-idempotency.acceptance.md`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| GSI-R001 | Reuse existing operator token; mint only on first boot | TestGCPReconcile_IdempotentAcrossRerun | COVERED | BEHAVIORAL | Token unchanged across re-run. |
| GSI-R002 | Reconcile container by name; never unconditional docker run | TestGCPReconcile_IdempotentAcrossRerun | COVERED | BEHAVIORAL | Second run docker-starts, no re-run. |
| GSI-R003 | Single shared reconcile script embedded by terraform | TestGCPReconcile_TerraformEmbedsSharedScript | COVERED | STRUCTURAL | file() embed of reconcile-collector.sh. |
| INV-GSI-01 | After reboots/re-runs exactly one container runs with the stored token | TestGCPReconcile_IdempotentAcrossRerun | COVERED | BEHAVIORAL | Idempotent reconcile. |
| INV-GSI-02 | Re-running never destroys durable data or orphans access | TestGCPReconcile_IdempotentAcrossRerun | COVERED | DOC | /data + token preserved. |

## Cloud Data Disk Mount Safety (`specifications/cloud-data-disk-safety.md`, #713)

The VM bootstraps resolve the durable data volume by provider identity, wait
bounded, and format only a provably-blank device (blkid -p exit 2) — never
scan-and-pick an arbitrary disk, never format on a probe error, and the AWS
volume AZ is sourced from the subnet (not the replaceable instance). Shared
`prepare-data-disk.sh` (embedded by the terraform bootstraps) + inline probe
gates in the generic templates (audit F07). Acceptance:
`specifications/cloud-data-disk-safety.acceptance.md`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| CDD-R001 | Resolve by identity, bounded wait, fail closed on absence/ambiguity; no scan-pick | TestPrepareDisk_MissingDeviceFailsClosed, TestPrepareDisk_AmbiguousIdentityFailsClosed | COVERED | BEHAVIORAL | Shared script fails closed. |
| CDD-R002 | Format only on confirmed-blank probe; fail closed on probe error | TestPrepareDisk_FormatsBlankDevice, TestPrepareDisk_ProbeErrorFailsClosed | COVERED | BEHAVIORAL | blkid -p exit 2 gate. |
| CDD-R003 | Existing filesystem preserved on re-attach | TestPrepareDisk_PreservesExistingFilesystem | COVERED | BEHAVIORAL | Probe exit 0 → no reformat. |
| CDD-R004 | No affected template retains the unsafe patterns | TestCloudTemplates_NoUnsafeDiskPattern | COVERED | STRUCTURAL | 6 templates: embed shared script or inline probe gate. |
| CDD-R005 | AWS data volume AZ sourced from the subnet, not the instance | TestCloudTemplates_NoUnsafeDiskPattern | COVERED | DOC | data.aws_subnet.selected breaks the replacement dependency + cycle. |
| INV-CDD-01 | Existing data filesystem never destroyed by the bootstrap | TestPrepareDisk_PreservesExistingFilesystem | COVERED | BEHAVIORAL | Format only on confirmed-blank. |
| INV-CDD-02 | Absence/ambiguity/probe errors fail closed | TestPrepareDisk_ProbeErrorFailsClosed, TestPrepareDisk_MissingDeviceFailsClosed | COVERED | BEHAVIORAL | Never act on an unverified device. |

## Bounded Export Memory and Cancellation (`specifications/bounded-export.md`, #730)

Concurrent full-history exports are admission-bounded (`max_concurrent_exports`,
default 2; 0 = unlimited) so excess requests get HTTP 429 instead of piling up
history + buffered ZIPs past the memory budget, and `WriteToCtx` honours
request-context cancellation so a cancelled/timed-out export aborts and frees
resources (audit A6, POC scope). Acceptance:
`specifications/bounded-export.acceptance.md`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| BEX-R001 | /export admits <= max_concurrent_exports; excess -> HTTP 429, no buffering | TestExportLimiter_AdmitsUpToLimitThenRejects | COVERED | BEHAVIORAL | Non-blocking semaphore. |
| BEX-R002 | max_concurrent_exports<=0 = unlimited; default 2 bounds by default | TestExportLimiter_NilIsUnlimited | COVERED | BEHAVIORAL | nil limiter admits all. |
| BEX-R003 | Export honours context cancellation; WriteTo stays a background shim | TestWriteToCtx_CancelledReturnsError, TestWriteTo_BackgroundContextStillWorks | COVERED | BEHAVIORAL | Phase-boundary ctx.Err() checks; no partial archive. |
| INV-BEX-01 | Peak concurrent exports bounded unless opted out | TestExportLimiter_AdmitsUpToLimitThenRejects | COVERED | BEHAVIORAL | Caps peak materialization memory. |
| INV-BEX-02 | A cancelled export never emits a partial 200 and frees its slot/lock | TestWriteToCtx_CancelledReturnsError | COVERED | BEHAVIORAL | Deferred lock+slot release; 499/503. |

## Audit Event Retention (`specifications/audit-event-retention.md`, #726)

The `events` audit log is pruned by its own `audit_retention_days` bound
(default 90, distinct from diagnostic retention; 0 = keep forever) in the
cleanup pass under the retention lock, so the store cannot grow unbounded over
the daemon's lifetime while recent incident evidence is preserved (audit F19).
Acceptance: `specifications/audit-event-retention.acceptance.md`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| AER-R001 | DeleteEventsOlderThan prunes events with timestamp < cutoff (strict) | TestDeleteEventsOlderThan_PrunesOldKeepsRecent, TestDeleteEventsOlderThan_CutoffIsStrict | COVERED | BEHAVIORAL | Indexed single-statement DELETE. |
| AER-R002 | Cleanup prunes events by audit bound even when diagnostic retention is off | TestCleanup_PrunesAuditEventsByOwnBound | COVERED | BEHAVIORAL | Under the retention lock. |
| AER-R003 | audit_retention_days<=0 keeps events forever; default 90 bounds growth | TestCleanup_AuditRetentionZeroKeepsEvents | COVERED | BEHAVIORAL | Config default 90; 0 = opt-out. |
| INV-AER-01 | With default config the events table cannot grow unbounded | TestCleanup_PrunesAuditEventsByOwnBound | COVERED | BEHAVIORAL | Bounded by audit_retention_days. |
| INV-AER-02 | Audit retention is a separate contract from diagnostic retention | TestCleanup_PrunesAuditEventsByOwnBound | COVERED | DOC | Distinct config field + prune path. |

## Snapshot-at-rest Hardening (`specifications/snapshot-at-rest-hardening.md`, #864)

The SQLite store and every export artifact are written at mode 0600, and each
export ZIP carries a detached Ed25519 signature over a manifest that digests
every other entry, so the moderately-sensitive snapshot metadata is neither
group/world-readable at rest nor tamper-able undetected in transit. The
encrypted-volume production requirement is documented. Acceptance:
`specifications/snapshot-at-rest-hardening.acceptance.md`.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| SAR-R001 | db + WAL/SHM sidecars are mode 0600 after Open; main-file chmod failure is loud | TestOpen_DBAndSidecarsAre0600, TestOpen_NonWALDBIs0600, TestOpen_UnwritableDirFailsLoud | COVERED | BEHAVIORAL | Chmod after file creation; sidecar-missing tolerated. |
| SAR-R002 | CLI `-o` output is 0600 (private); scheduled handoff ZIP is GROUP-read 0640 via the configurable share group inherited from the setgid exchange dir, explicit pre-rename descriptor chmod (REVISED by #1036, supersedes #871 world-read 0644) | TestScheduledExport_FinalFileIs0640, TestScheduledExport_DirAndFileSurviveRestrictiveUmask | COVERED | BEHAVIORAL | Scheduled CreateTemp 0600 + pre-rename descriptor chmod 0640; self-provisioned dir 2770 setgid; CLI output OpenFile 0600 unchanged. E2e consumer-in-group read: installer-e2e.sh TC-CIM-07 (retargeted). |
| SAR-R003 | Export ZIP carries manifest.json (digesting every other entry) + manifest.json.sig | TestExport_SignedManifestVerifies | COVERED | BEHAVIORAL | Manifest + signature are the final two entries; neither self-digested. |
| SAR-R004 | manifest.json.sig is the Ed25519 signature over manifest.json; public_key embedded | TestExport_SignedManifestVerifies, TestExport_TamperedManifestFailsSignature | COVERED | BEHAVIORAL | Verify under embedded public_key; tamper fails. |
| SAR-R005 | Signing key: env override, else persisted beside db, else generated+persisted | TestSignKey_StableAcrossRestarts, TestSignKey_ConfiguredKeyUsedVerbatim, TestSignKey_ConfiguredMissingFailsLoud | COVERED | BEHAVIORAL | Stable public_key across restarts; loud on bad configured key. |
| SAR-R006 | Signing-key file is private: created + kept at mode 0600; no DB privilege implied | TestSignKey_PersistedFileIs0600 | COVERED | BEHAVIORAL | Filesystem key; unrelated to PG roles. |
| INV-SAR-01 | Manifest contains only digests + a public key; never rows or credentials | TestExport_SignedManifestVerifies | COVERED | BEHAVIORAL | Manifest shape asserted. |
| INV-SAR-02 | Verification is self-contained via the embedded public_key | TestExport_SignedManifestVerifies | COVERED | BEHAVIORAL | No external key distribution needed for tamper-evidence. |
| INV-SAR-03 | Hardening changes only file modes + adds two ZIP entries; existing entries unchanged | TestExportManifestCoversEveryEntryWithMatchingDigest, TestExport_TamperedEntryFailsVerification | COVERED | BEHAVIORAL | #455 digest test still passes; no existing entry bytes change. |
| SAR-DOC-01 | Encrypted-volume production requirement + emptyDir caveat documented | — | COVERED | DOC | docs/install/kubernetes-production.md + snapshot-format-policy.md. |

## Scheduled Export — single-snapshot artifact (`specifications/scheduled-export.md`, #865)

The scheduled/on-collect per-target export collapses the R084
latest-per-collector run set under the single newest snapshot, so the delivered
artifact carries one distinct snapshot_id in query_runs.ndjson and
snapshot_count==1 (the shape the Analyzer analyzes) with no collector coverage
lost — fixing the multi-snapshot history_only skip (#865).

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| SE-R016 | Bounded scheduled delivery independent of retention | TestScheduledDirectoryBlockedRetention, TestScheduledDirectoryAbruptExit, TestScheduledDirectoryStagingFailure, TestScheduledExporter_Deliver_BoundedDeadlineOnHungSink | COVERED | BEHAVIORAL | SE-AC-11 and SE-AC-12 (#1045) cover stalled storage, concurrent retention, cancellation, Linux process exit and recovery. |
| SE-R017 | Auto-delivery emits a single-snapshot-per-DB artifact (1 snapshot_id, snapshot_count==1) with full collector coverage | TestExportCollapse_SingleSnapshotArtifact, TestExportCollapse_DefaultScopeIsMultiSnapshot, TestScheduledExport_RequestsCollapseToLatestSnapshot, TestScheduledExportRetarget, TestScheduledExportRequiresCurrentSuccess, TestScheduledExportAmbiguousSource, TestScheduledExportBeforeFirstUpsert, TestScheduledExportMixedPolicy | COVERED | BEHAVIORAL | SE-AC-10 (#1041) verifies captured source and engine before grouping runs under the newest snapshot. Explicit historical selectors retain original evidence. |
| SE-R018 | Prune only this target’s regular exports in the literal directory | TestScheduledExporter_Retention_LiteralDirectory, TestScheduledExporter_Retention_ExtremeAge, TestScheduledExporter_Retention_PathConsistency, TestScheduledExporter_Retention_OtherEntries, TestScheduledExporter_Retention_Days, TestScheduledExporter_Retention_MaxFiles | COVERED | BEHAVIORAL | SE-AC-14 (#1034) checks sibling isolation, generated names, symlinks and directories. |
| SE-INV-04 | Every auto-delivered artifact has one snapshot_id + snapshot_count==1, no coverage loss; never history_only | TestExportCollapse_SingleSnapshotArtifact | COVERED | BEHAVIORAL | Both collectors' latest runs retained; distinct snapshot_id count = 1. |

## Onboarding guided flow (`specifications/onboarding-guided-flow.md`, #870)

Deletes onboarding friction steps: `add-target <dsn>` infers engine + default
port and verifies via the guided-connect engine; `print-grant` emits the exact
least-privilege PostgreSQL grant (no superuser); `export --target-id` accepts a
target name as well as the numeric id. Reliable single-snapshot auto-delivery
is #865 (SE-R017), a dependency.

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| OGF-R001 | add-target infers engine + defaults missing port to 5432; non-PG scheme is a usage error | TestAddTarget_URLDSNInfersEngineAndDefaultPort, TestAddTarget_KeywordDSNParsed, TestAddTarget_NonPostgresSchemeIsUsageError | COVERED | BEHAVIORAL | pgx.ParseConfig; URL + keyword DSN. |
| OGF-R002 | add-target verifies via the guided-connect engine (reuse), prints no secret | TestAddTarget_URLDSNInfersEngineAndDefaultPort | COVERED | STRUCTURAL | Calls guidedconnect.Run; inherits SIGNALS-CONNECT-INV001. |
| OGF-R003 | print-grant emits least-priv PostgreSQL grant (GRANT pg_monitor), never superuser | TestPrintGrant_PostgresLeastPrivNoSuperuser, TestPrintGrant_CustomRoleName | COVERED | BEHAVIORAL | No WITH/GRANT SUPERUSER in output. |
| OGF-R004 | print-grant --engine unsupported is a usage error naming the supported set | TestPrintGrant_UnsupportedEngineIsUsageError, TestPrintGrant_PostgresAliasAccepted | COVERED | BEHAVIORAL | postgresql default; postgres alias accepted. |
| OGF-R005 | export --target-id accepts numeric id (verbatim) or name (resolved via /status); unknown name is a usage error | TestResolveTargetID_NameResolvesToID, TestResolveTargetID_NumericUsedVerbatim, TestResolveTargetID_UnknownNameIsUsageError | COVERED | BEHAVIORAL | Name resolved against /status targets. |
| OGF-R006 | integer-looking value is always the id; non-positive id is a usage error | TestResolveTargetID_NumericUsedVerbatim, TestResolveTargetID_ZeroIsUsageError | COVERED | BEHAVIORAL | Exact, case-sensitive name match. |
| INV-OGF-02 | No onboarding command advises/requires a superuser (only pg_monitor + optional GRANTs) | TestPrintGrant_PostgresLeastPrivNoSuperuser | COVERED | BEHAVIORAL | Safety-model aligned. |
| OGF-DOC-01 | Onboarding fast path (add-target/print-grant/target-id by name) documented | — | COVERED | DOC | docs/adoption-guide.md. |
| OAM-R001 | Owner-admin merge runs gh pr merge --merge --admin --match-head-commit <accepted SHA> (D1); never squash/rebase | owner-admin-merge-test.sh AC-OAM-01/02 | COVERED | BEHAVIORAL | Stub-gh selftest drives the real script; runs in CI as owner-admin-merge-selftest (ci-gate dependency). |
| OAM-R002 | Full-protection snapshot; post-restore byte-for-byte normalized compare (url/contexts_url stripped); drift logs CRITICAL (D2) | owner-admin-merge-test.sh AC-OAM-01/09/15 | COVERED | BEHAVIORAL | Stub-gh selftest drives the real script; runs in CI as owner-admin-merge-selftest (ci-gate dependency). |
| OAM-R003 | Every required context PRESENT in the HEAD rollup AND SUCCESS before the exemption; unreported or empty set aborts (D3) | owner-admin-merge-test.sh AC-OAM-08/14 | COVERED | BEHAVIORAL | Stub-gh selftest drives the real script; runs in CI as owner-admin-merge-selftest (ci-gate dependency). |
| OAM-R004 | INT/TERM trapped to 130/143; EXIT trap restores enforce_admins exactly once (D4) | owner-admin-merge-test.sh AC-OAM-10 | COVERED | BEHAVIORAL | Stub-gh selftest drives the real script; runs in CI as owner-admin-merge-selftest (ci-gate dependency). |
| OAM-R005 | Sourced invocation refused before set/traps leak (D5) | owner-admin-merge-test.sh AC-OAM-11 | COVERED | BEHAVIORAL | Stub-gh selftest drives the real script; runs in CI as owner-admin-merge-selftest (ci-gate dependency). |
| OAM-R006 | repos.permissions.admin == true asserted before any protection mutation (D6) | owner-admin-merge-test.sh AC-OAM-03 | COVERED | BEHAVIORAL | Stub-gh selftest drives the real script; runs in CI as owner-admin-merge-selftest (ci-gate dependency). |
| OAM-R007 | PR OPEN on main at the accepted SHA; acceptance body binds SHA + ACCEPT; enforce_admins true at start (D7) | owner-admin-merge-test.sh AC-OAM-04..07/13 | COVERED | BEHAVIORAL | Stub-gh selftest drives the real script; runs in CI as owner-admin-merge-selftest (ci-gate dependency). |
| OAM-R008 | Acceptance artifact is an issue comment or PR review; unknown ACCEPT_TYPE aborts (D8, #995) | owner-admin-merge-test.sh AC-OAM-02/12 | COVERED | BEHAVIORAL | Stub-gh selftest drives the real script; runs in CI as owner-admin-merge-selftest (ci-gate dependency). |
| GER-R001 | Replay regression verifies preserved evidence only against the pinned contemporaneous expectations snapshot, never the live contract (#1165) | TestReplayUsesPinnedExpectations, TestEraSeparationPG16, g3-replay-regression-test.sh | COVERED | BEHAVIORAL | Behavioral 8/8 verified with the grown live contract; structural guard pins the script's EXP. |
| GER-R002 | Live contract carries no replay-driven exemptions; every registered collector mandatory on every applicable leg (reverts the #825 pg16 exemption) | TestEraSeparationPG16 | COVERED | BEHAVIORAL | Live pg16 requires io_timing_flags_v1; pinned snapshot does not. |
| INV-GER-01 | Preserved evidence + pinned snapshot verify as an immutable pair; digest-covered in VENDORED.md, replaced only together | TestPinnedSnapshotIntegrity | COVERED | BEHAVIORAL | sha256 drift check vs VENDORED.md; parse + replayed-legs presence. |
| INV-GER-02 | Fresh-qualification paths never read the pinned snapshot | TestFreshPathsNeverReadPinned | COVERED | STRUCTURAL | All six fresh-path scripts + qualify-candidate.yml asserted free of pinned references. |
| RAG-R001 | Release candidate must descend from recovery baseline db45491; off-lineage rejected (#899/#900) | TestReleaseGate_LineageAcceptsDescendant, TestReleaseGate_LineageRejectsPreBaseline | COVERED | BEHAVIORAL | scripts/release-gates/check-lineage.sh. |
| RAG-R002 | Qualification binds to a pinned <ref>@sha256:<64hex> digest; empty/tag/malformed rejected (#899) | TestReleaseGate_DigestAcceptsPinned, TestReleaseGate_DigestRejectsInvalid | COVERED | BEHAVIORAL | scripts/release-gates/validate-digest.sh. |
| RAG-R003 | Every mandatory gate fails closed independently — absent runner/digest/env never a pass (#898) | TestReleaseGate_InstallStorageFailClosed | COVERED | BEHAVIORAL | g3-matrix/g4-install/g5-storage + G1 provenance + G6 PVC. |
| RAG-R004 | Acceptance summary rechecks digest binding, not merely green job conclusions (#899) | TestReleaseGate_DigestRejectsInvalid | COVERED | BEHAVIORAL | beta4-acceptance.yml gate-summary calls validate-digest.sh. |
| INV-RAG-01 | No gate exits 0 without executing assertions against the exact candidate artifact | TestReleaseGate_InstallStorageFailClosed | COVERED | BEHAVIORAL | Hollow-gate prohibition (#898). |
| RAG-R005 | Bidirectional enforcement: canonical mandatory gate set == MANDATORY_GATES (each emitted + aggregated); required pre-merge acceptances are ci-gate deps; audited from the required set toward enforcement (#978/#980) | TestReleaseEnforcementContract, TestCIGateHasNoHollowDependencies | COVERED | BEHAVIORAL | tests read the real ci.yml + qualify-candidate.yml; qualification-selftest proves missing/failed G_CLEANROOM/G_HELM_HET/G6_PVC reject. |
| INV-RAG-02 | A mandatory acceptance that passes but is wired into no authorization gate is a defect, not a pass | TestReleaseEnforcementContract | COVERED | BEHAVIORAL | Hollow-gate class prohibition (#980). |
| RAG-R006 | Single authoritative publication path: only promote-candidate.yml publishes, gated on the nine-gate consume-decision.py; release-staged.yml is build-only; release.yml retired fail-closed; no bypass entry point (#984/RSR-R013) | TestSingleAuthoritativePublicationPath | COVERED | BEHAVIORAL | Static: no workflow publishes outside promote-candidate.yml + release-staged has no qualify/promote. Behavioural: consume-decision.py refuses an incomplete/not-qualified decision (promote-authz-negatives-selftest). |
| RAG-R007 | Canonical mandatory sets declared once, machine-readably, in the spec gate-inventory block; enforcement derives from it fail-closed; one-sided edits red, two-sided deletion needs a visible spec change (#982) | TestGateInventoryDeclaredInSpec, TestGateInventoryParserFailsClosed, TestReleaseEnforcementContract | COVERED | BEHAVIORAL | Parser fails closed (8 negative shapes); mutation-verified in both drift directions on 2026-12-29. |
| INV-RAG-03 | No release workflow may publish except through the single nine-gated path; a legacy/alternative path publishing on fewer gates is a defect | TestSingleAuthoritativePublicationPath | COVERED | BEHAVIORAL | Release-control bypass prohibition (#984). |
| CFG-R001 | Config loader rejects unknown/misspelled fields (username/tls/store_path) fail-loud, never silently ignored (JKL install root cause) | TestConfigLoader_RejectsUnknownField, TestConfigLoader_RejectsWrongTLSFields, TestAdvancedReferenceExample, TestAdvancedReferenceInventory | COVERED | BEHAVIORAL | internal/config/config.go strict KnownFields + per-target known-key check. |
| INV-CFG-01 | Every examples/ config parses via production config.Load with a supported engine+host per target | TestConfigExamples_ParseUnderProductionLoader | COVERED | BEHAVIORAL | Automated example validation. |
| INV-CFG-02 | Advanced fields, credential references, environment overrides and historical sensitivity match the production loader and ZIP | TestAdvancedReferenceExample, TestAdvancedReferenceInventory, TestAdvancedReferenceExportPolicy | COVERED | BEHAVIORAL | Validate YAML and metadata examples against the loader and mixed-history exports (#1008). |

## API health / readiness vs collection health (#442 refined by #922)

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| HLTH-R001 | /livez (and /health alias) report process liveness only | TestLivezEndpoint, TestHealthEndpoint | COVERED | BEHAVIORAL | internal/api/server.go. |
| HLTH-R002 | /readyz 200 iff store operational + init complete + collector wired; independent of targets/collection/reachability | TestReadyz_ZeroTargetsReady, TestReadyz_ConfiguredTargetsPreCollectionReady, TestReadyz_RestartPersistentStateReady | COVERED | BEHAVIORAL | #922 service-readiness vs collection separation. |
| HLTH-R003 | /readyz 503 with reason on store_unreachable / initializing / collector_unavailable | TestReadyz_StoreFailureNotReady, TestReadyz_InitializingNotReady | COVERED | BEHAVIORAL | Broken store/init/subsystem keep it not-ready. |
| HLTH-R004 | Collection health observable via /status (per-target, snapshot_count), not /readyz | TestStatus_ReflectsSuccessfulCollection, TestStatus_ReflectsPerTargetCollectionHealth | COVERED | BEHAVIORAL | Reuses /status; no API expansion. |
| HLTH-R005 | Qualification asserts successful collection explicitly, separate from readiness | g3-verify.py | COVERED | BEHAVIORAL | G3 mandatory_collectors + snapshot_count; readiness never satisfies collection acceptance. |

## Qualification provisioning diagnostics (#923)

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| RGD-R001 | Each provisioning stage captures diagnostics BEFORE teardown (EXIT trap: capture then cleanup) | gate-diagnostics-test.sh, TestProvisioningScripts_WireDiagnosticsBeforeCleanup | COVERED | BEHAVIORAL | provision-k8s/jkl/storage.sh on_exit. |
| RGD-R002 | Capture preserves the stage's original exit code | gate-diagnostics-test.sh | COVERED | BEHAVIORAL | CI job gate-diagnostics-selftest. |
| RGD-R003 | Captured output redacts credentials/tokens/DSNs/signing material | gate-diagnostics-test.sh | COVERED | BEHAVIORAL | redact_secrets in capture-gate-diagnostics.sh. |
| RGD-R004 | Diagnostic bundle uploaded as a workflow artifact even on failure | release-staged.yml | COVERED | BEHAVIORAL | if: always() upload step, GATE_DIAG_DIR. |

## G4 deployment resolution (#925)

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| G4DR-R001 | G4 resolves the Deployment by Helm instance labels (never hardcoded); works for the real name and fullname overrides | deploy-resolver-test.sh | COVERED | BEHAVIORAL | resolve-candidate-deployment.sh; CI job deploy-resolver-selftest + live two-leg G4. |
| G4DR-R002 | Exactly one match required; zero or multiple fail with actionable diagnostics (no blind items[0]) | deploy-resolver-test.sh | COVERED | BEHAVIORAL | TC-G4DR-03/04. |
| G4DR-R003 | Resolved Deployment must be owned by the installed Helm release in the namespace | deploy-resolver-test.sh | COVERED | BEHAVIORAL | managed-by=Helm + meta.helm.sh/release-name+namespace; TC-G4DR-05. |
| G4DR-R004 | Resolved Deployment's signals container must run the intended candidate image | deploy-resolver-test.sh | COVERED | BEHAVIORAL | TC-G4DR-06. |
| G4DR-R005 | Both G4 legs assert rollout + readiness on the resolved Deployment; failure fails the gate | deploy-resolver-test.sh | COVERED | BEHAVIORAL | assert_deployment_ready; TC-G4DR-07/08; not weakened. |
| G4DR-R006 | Leg-2 unreachable-target config must be daemon-valid AND production-safe (verify-full + CA, no insecure-TLS override) | deploy-resolver-test.sh | COVERED | BEHAVIORAL | TC-G4DR-09; #927 static guard over provision-k8s.sh; verified vs candidate binary at env=prod (/readyz 200). |
| G4DR-R007 | G4-JKL resolves exports by metadata target_name via the shared production resolver (behaviourally verified) | jkl-export-match-test.sh, deploy-resolver-test.sh | COVERED | BEHAVIORAL | TC-G4DR-10; jkl_resolve_export.py is the one function gate+test share; CI job jkl-export-match-selftest. |
| G4DR-R008 | Export resolution distinguishes legitimate historical duplicates (same identity -> newest) from ambiguous (different identity -> reject); rejects missing/malformed metadata + engine mismatch | jkl-export-match-test.sh | COVERED | BEHAVIORAL | TC-G4DR-11; every negative is an actual non-zero rejection. |
| G4DR-R009 | Freshness proven only by snapshot_id change (not timestamps); healthy advance, unavailable target stale, missing/malformed/ambiguous fails closed; no ordering assumed | jkl-export-match-test.sh | COVERED | BEHAVIORAL | TC-G4DR-12; shared resolver --assert-new-since; gate records baseline-then-advance. |
| G4DR-R010 | JKL clears the signals-uid-owned exportdir via the shared fenced clear_qualification_exports (necessary for deterministic freshness); rejects symlinked dir/parents (canonical-path validated); never an inline rm | jkl-clear-exports-test.sh, deploy-resolver-test.sh | COVERED | BEHAVIORAL | TC-G4DR-13; #932/#933; CI job jkl-clear-exports-selftest (fence + symlink refusals + Linux permission defect/fix); empirically necessary (candidate #5 no-cleanup -> all stale). |
| G4DR-R011 | Before Signals starts, every DB fixture proves its real networked server is serving (MySQL discriminates real TCP 3306 from the socket-only port-0 init server; no bare socket mysqladmin ping), provisions the least-priv collection account FAIL-LOUD (no `\|\| true`), and proves that account authenticates over TCP to its exact target db; shared jkl-db-readiness.sh functions; no arbitrary sleeps; creds via MYSQL_PWD/PGPASSWORD never on argv | jkl-db-readiness-test.sh | COVERED | BEHAVIORAL | TC-G4DR-14; #934; CI job jkl-db-readiness-selftest (Part A stub-docker anywhere + Part B real mysql:8.4 on Linux); root-caused from candidate #6 diagnostics (temp init server port 0 @21:59:46 vs real TCP 3306 @21:59:49.818; Error 1045 signals_ro, collectors_total=0, circuit_opened). |
| G4DR-R012 | Provision the reader group before publication, require authenticated request-linked manual snapshots and distinguish permission failure from absence | jkl-clear-exports-test.sh, jkl-export-match-test.sh | COVERED | BEHAVIORAL | TC-G4DR-15, provision-jkl.sh, jkl-collection.sh and jkl_resolve_export.py, #931. |
| QC-R001 | qualify-candidate verifies the dispatched identity (image/chart digest + build source SHA) against the ORIGINAL build run inventory.json; no trust of inputs; mismatch fails closed; canonical artifact_inventory_sha256 binds all gates | qualification-selftest.sh | COVERED | BEHAVIORAL | TC-QC-01; #935; verify-inventory.py; CI job qualification-selftest. |
| QC-R002 | Gates run as independent parallel jobs (g3/g4/g5/g6 each need only verify-inventory; no inter-gate coupling); a gate failure never blocks siblings; evidence + diagnostics preserved for success AND failure (if: always()) | qualification-selftest.sh | COVERED | STATIC | TC-QC-02; #935; static assertions over qualify-candidate.yml + live dispatch (#936 orchestration + candidate-#6 run). |
| QC-R003 | Every evidence document records both the artifact build_source_sha AND the qualification harness_sha, plus gate_contract_version, run_id, artifact_inventory_sha256 | qualification-selftest.sh | COVERED | BEHAVIORAL | TC-QC-03; #935; emit-gate-evidence.py; version-1 schema. |
| QC-R004 | Fail-closed aggregation: qualified ONLY when valid matching successful evidence exists for every mandatory gate; missing/failed/ambiguous/identity-mismatch/obsolete/unsupported-schema -> rejected with reasons; success never inferred from absence | qualification-selftest.sh | COVERED | BEHAVIORAL | TC-QC-04; #935; aggregate-decision.py. |
| QC-R005 | No rebuild — qualify-candidate builds no image/chart/binary; pulls + validates digest-addressed artifacts only | qualification-selftest.sh | COVERED | STATIC | TC-QC-05; #935; static assertion over qualify-candidate.yml. |
| QC-R006 | Stable versioned evidence/decision schema (evidence-schema.json v1); the aggregator rejects evidence whose schema_version it does not support | qualification-selftest.sh | COVERED | BEHAVIORAL | TC-QC-06; #935; the #935<->#936 interface. |
| QC-R007 | qualify-candidate performs NO promotion/publish (no action-gh-release/cosign sign/docker push/UpdateVisibility/promote job); ends at the qualification-decision artifact; promotion is owner-authorized (#936) | qualification-selftest.sh | COVERED | STATIC | TC-QC-07; #935; static assertion over qualify-candidate.yml. |
| QC-R008 | G3 verifies isolated teardown on exit and cancellation, keeps ClickHouse passwords off argv, and checks a distinct non-root reader for group access | g3-producer-readiness-test.sh, g3-fixture-safety-test.sh, g3-fixture-client-test.sh | COVERED | BEHAVIORAL | TC-QC-08, #965/#972. |
| RQ-R001 | Per-gate requalification without rebuild: a failed gate rerun against the SAME immutable candidate with a subsequently-accepted harness re-aggregates to qualified; candidate identity unchanged; prior gate evidence retained | orchestration-selftest.sh | COVERED | BEHAVIORAL | TC-RQ-01; #936. |
| RQ-R002 | No silent reuse of obsolete evidence: a bumped gate_contract_version rejects old evidence (--require-contract) until that gate is requalified; inventory-sha mismatch likewise rejected | orchestration-selftest.sh | COVERED | BEHAVIORAL | TC-RQ-02; #936; aggregate-decision.py contract enforcement. |
| RQ-R003 | Promotion consumes the decision, never re-decides: refuses unless qualified + all_mandatory_satisfied; missing/rejected/unsupported-schema fails closed | orchestration-selftest.sh, promote-authz-negatives.sh | COVERED | BEHAVIORAL | TC-RQ-03/03a/04; #931 and #936. Every mandatory record must succeed under the current contract. |
| RQ-R004 | Promotion binds to the SAME immutable artifacts: image+chart digests to promote must equal the decision candidate; mismatch refused; no rebuild | orchestration-selftest.sh | COVERED | BEHAVIORAL | TC-RQ-03/04; #936; consume-decision.py. |
| RQ-R005 | Promotion never automatic: consume-decision refuses without explicit owner authorization; complemented by the production environment + authorize-publication.sh in the promotion job | orchestration-selftest.sh | COVERED | BEHAVIORAL | TC-RQ-04; #936; consume-decision.py (env wiring added with the promotion job). |
| RQ-R006 | Promotion-side contract verification: consume-decision --require-contract refuses unless each required gate's decision gate_contract_version matches; binds promotion to current gate contracts, not just a qualified verdict | orchestration-selftest.sh | COVERED | BEHAVIORAL | TC-RQ-05; #936; requires per-gate provenance in the decision (QC-R003). |
| RQ-R007 | Single mandatory authorization path, no legacy bypass: promote-candidate.yml downloads the qualification-decision, runs consume-decision.py (the one gate) before any publish, under the production environment, with no OWNER_APPROVED/evidence-only encoding and no rebuild | orchestration-selftest.sh | COVERED | STATIC | TC-RQ-06; #936; promote-candidate.yml (findings 1/2/5). |
| RQ-R008 | Complete immutable inventory promoted with no rebuild: image (GHCR, required anonymous direct-download verification and Docker Hub under #499), chart (.tgz, digest-verified, no repackage), binaries+SBOM+checksums (release assets), cosign signature; reuses the build run's release-artifacts; build run bound to the decision candidate | orchestration-selftest.sh, TestPromoteReleaseNotes, TestQualifyVersionDescription, TestCosignIdempotent_DestinationVerification, TestPromoteReleaseSource, TestPromoteRegistryLogin, TestPromoteDirectRegistry | COVERED | BEHAVIORAL | TC-RQ-07/09/10/11/12/13, #1004/#936/#1046/#1032/#675. Only verified channels enter the release notes. |
| RQ-R009 | No alternative production publication path: release.yml retired (retired-path), release-staged.yml promote retired (fail-closed guard), no other workflow publishes production artifacts; only promote-candidate.yml (decision-gated) publishes | orchestration-selftest.sh, TestOperatorReleaseVerification | COVERED | BEHAVIORAL | TC-RQ-08, #936 and #1046. Audit workflows and exercise operator verification with offline fixtures. |
| CCF-R001 | Deterministic config discovery/precedence; facade-vs-advanced decided by CONTENT (top-level databases: key), not file name; same-directory collision fails loud | TestCustomerFacadeConfigCollision, TestCustomerFacadeAdvancedContentNotMisrouted | COVERED | BEHAVIORAL | TC-CCF-08; #1015. customer-config-facade.md. |
| CCF-R002 | Facade parses config.yaml directly into the in-memory Config; no generated signals.yaml written to disk | TestCustomerFacadeKentScenario, TestCustomerFacadeNoGeneratedFile | COVERED | BEHAVIORAL | TC-CCF-01/10; #1015. |
| CCF-R003 | databases[] map to engine-aware TargetConfig for all five engines (engine-aware port + dbname via ECONN) | TestCustomerEndpointScalars, TestCustomerFacadeAllEnginesDefaultPorts, TestCustomerFacadeKentScenario, TestCustomerFacadeDefaultIntervalAndServerWideDB | COVERED | BEHAVIORAL | TC-CCF-01/02/05; #1015. |
| CCF-R004 | credential reference defaults to the target name; explicit credential/advanced auth overrides and suppresses the default | TestCustomerFacadeCredentialMapping, TestCustomerFacadeRawRefs, TestCustomerFacadeAdvancedAuthOverridesExplicitRef | COVERED | BEHAVIORAL | TC-CCF-07/12, #1015/#1019/#1023. |
| CCF-R005 | Global defaults.ca_file fan-out with per-target ca_file override; sslmode always verify-full, never weakened | TestCustomerFacadeCAPrecedence | COVERED | BEHAVIORAL | TC-CCF-06; #1015. |
| CCF-R006 | Fail-loud strict parsing: unknown field named; missing required target field names the target | TestCustomerFacadeUnknownFieldFailsLoud, TestCustomerFacadeMissingHostNamesTarget, TestCustomerFacadeRejectsAmbiguity | COVERED | BEHAVIORAL | TC-CCF-03/04/12, #1015/#1043. extends CFG-R001. |
| CCF-R007 | Opacity: no customer field names a container-internal path/port/uid/volume | TestCustomerFacadeRejectsInternalKnob, TestCustomerMountSeparation | COVERED | BEHAVIORAL | TC-CCF-09, TC-CIM-11, #1015/#1043. Keep exchange, private mounts and CA inputs separate. |
| CCF-R008 | System trust store when no CA is supplied — verify-full chain + hostname verification preserved on every engine connect path (pgx sslrootcert=system; MySQL-wire + ClickHouse nil-RootCAs system pool); explicit-CA behavior byte-identical; prod weak-sslmode rejection intact | TestCustomerFacadeSystemTrustFallback, TestBuildConnConfig_SystemTrustVerifyFull, TestBuildConnConfig_ExplicitCAUnchanged, TestBuildSafeDSN_SystemTrust, TestSingleStoreConnConfig_SystemTrustMapping, TestBuildTLSConfig_SystemTrustRefusesPrivateCA, TestBuildVerified_SystemTrustRefusesPrivateCA, TestResolveTLS_SystemTrustVerifyModes | COVERED | BEHAVIORAL | TC-CCF-06b; #1018. |
| CCF-R009 | Explicit per-target `tls: false` opt-out: sslmode=disable + facade-only marker, permitted in every env incl. prod with a non-blocking security warning; tls:false + per-target ca_file contradiction fails loud; mixed TLS/non-TLS configs work; genuine plaintext (no TLS negotiation) and no silent downgrade (verify-full vs plaintext server fails loud) on the pgx, MySQL-wire and ClickHouse paths; advanced schema cannot express the marker and its prod weak-TLS rejection is unchanged | TestCustomerFacadeTLSOptOutMixed, TestCustomerFacadeTLSOptOutContradiction, TestCustomerFacadeTLSOptOutMTLSContradiction, TestCustomerFacadeTLSDefaultOn, TestAdvancedSchemaRejectsTLSOptOutMarker, TestValidateProdTLS_ExplicitOptOutPermittedWithWarning, TestReloadSurfacesTLSOptOutWarning, TestBuildConnConfig_TLSDisabledPlaintext, TestPGDisableSendsPlaintextStartup, TestPGVerifyFullRefusesPlaintextServer, TestSingleStoreConnConfig_DisablePlaintext, TestOpen_TLSRequiredRefusesPlaintextServer, TestOpen_TLSFalseNeverNegotiatesTLS, TestOpen_VerifyFullRefusesPlaintextServer, TestOpen_DisableSendsPlaintextHello | COVERED | BEHAVIORAL | TC-CCF-11; #1028 (owner decision 2026-12-14). Warning surfaces on POST /reload + SIGHUP too (PR #1029 security-review blocking finding; TestReloadSurfacesTLSOptOutWarning). End-to-end mixed-config proof (plaintext pg-legacy target collected alongside verify-full targets, startup warning in the daemon log, verify-full-vs-plaintext failed collection) in installer-e2e.sh. |
| CCF-R010 | Optional per-target ZIP limit in config.yaml | TestCustomerExportMaxFiles, TestCustomerExportRetention | COVERED | BEHAVIORAL | TC-CCF-13, #1034. Omitted or zero remains unlimited. |
| CCF-R011 | `label` is the preferred spelling of the per-entry identity key, exact alias of legacy `name`; both together is a hard error with correction; effective value drives TargetConfig.Name + the CCF-R004 default credential reference, same token rules + shared uniqueness namespace (#1146) | TestCustomerFacadeLabelAliasesName, TestCustomerFacadeLabelDistinctSameDatabase, TestCustomerFacadeLabelAndNameConflict, TestCustomerFacadeLabelValidation | COVERED | BEHAVIORAL | Alias byte-equivalence incl. credential refs; mixed-spelling duplicate rejected; token validation distinct from strict-decoder rejection. |
| INV-CCF-01 | No customer-facing field references a container internal | TestCustomerFacadeRejectsInternalKnob, TestCustomerMountSeparation | COVERED | BEHAVIORAL | TC-CCF-09, TC-CIM-11, #1015/#1043. Keep exchange, private mounts and CA inputs separate. |
| INV-CCF-02 | config.yaml never contains a secret value (no password/key field) | TestCustomerFacadeRejectsInlinePassword | COVERED | BEHAVIORAL | TC-CCF-07b; #1015. |
| INV-CCF-03 | Facade never writes a persistent resolved-config or resolved-credential file | TestCustomerFacadeNoGeneratedFile | COVERED | BEHAVIORAL | TC-CCF-10; #1015. |
| INV-CCF-04 | Secure by default: verify-full (chain + hostname) for every facade target; the ONLY departure is the explicit per-target `tls: false` opt-out (warned, CCF-R009); no automatic TLS<->plaintext fallback in either direction; no encrypted-but-unverified mode expressible | TestCustomerFacadeCAPrecedence, TestCustomerFacadeTLSOptOutMixed, TestCustomerFacadeTLSDefaultOn, TestPGVerifyFullRefusesPlaintextServer, TestOpen_TLSRequiredRefusesPlaintextServer, TestOpen_VerifyFullRefusesPlaintextServer | COVERED | BEHAVIORAL | TC-CCF-06/11; #1015, rewritten for #1028. |
| INV-CCF-05 | The advanced signals.yaml path is unchanged when no config.yaml is used | TestCustomerFacadeConfigCollision | COVERED | BEHAVIORAL | TC-CCF-08; #1015. |
| CIM-R008 | Installer derives its plan (credential refs, CA files, export dir) from the facade loader via print-install-plan — never parses YAML in shell; sh output eval-safe | TestCustomerInstallPlan_DerivesCredsCAsAndExport, TestCustomerInstallPlan_PropagatesFacadeError, TestShellSingleQuote, TestInstallPlanCLI, TestInstallerRejectsBeforeProvisioning | COVERED | BEHAVIORAL | TC-CIM-08/10, #1016/#1043. signalsctl print-install-plan validates before provisioning. |
| CIM-R001 | signals-install.sh up auto-prompts securely for missing credentials then starts; no per-database provisioning command | installer-e2e.sh | COVERED | BEHAVIORAL | TC-CIM-01; #1016; native-Linux e2e CI job installer-e2e (#1021). |
| CIM-R002 | set-credential provisions/rotates one named credential independent of up | installer-e2e.sh | COVERED | BEHAVIORAL | TC-CIM-06; #1016; #1021. |
| CIM-R003 | Credentials provisioned as mode-0600 password files owned by the SELECTED runtime identity (SIGNALS_UID:SIGNALS_GID, default 10001:10001), NEVER share-group readable; never in config.yaml/store/logs/diagnostics | installer-e2e.sh | COVERED | BEHAVIORAL | TC-CIM-01/02; #1016; #1021; revised by #1036 (RID-R007). |
| CIM-R004 | Installer never changes ownership/permissions of customer config.yaml, CA sources, or existing export_directory | installer-e2e.sh | COVERED | BEHAVIORAL | TC-CIM-03; #1016; #1021. |
| CIM-R005 | CA readability + export_directory writability validated AS THE SELECTED runtime identity (-u uid:gid --group-add share-gid access probe) BEFORE start; actionable identity-aware error, never silent chown | installer-e2e.sh | COVERED | BEHAVIORAL | TC-CIM-04/05; #1016; revised by #1036 (RID-R006): probes carry the share group; daemon DDW/EDW re-checks as defense in depth; e2e-proven by the installer-e2e CI job (#1021). |
| CIM-R009 | Plan-time input validation: absolute [A-Za-z0-9._/-] paths (no colon/space/newline/..), [A-Za-z0-9._-]+ credential refs; out-of-mount credential file fails loud — no unvalidated string reaches Compose generation or volume filenames | TestCustomerInstallPlan_RejectsUnsafePaths, TestCustomerInstallPlan_RejectsUnsafeRefs, TestCustomerFacadeRawRefs, TestInstallerRejectsBeforeProvisioning, TestCustomerMountSeparation | COVERED | BEHAVIORAL | TC-CIM-09/10/11, #1016/#1019/#1023/#1043. Blocks service-directive injection + space/colon silent mis-mount. |
| CIM-R006 | Idempotent across re-run, config change, credential rotation, host restart | installer-e2e.sh | COVERED | BEHAVIORAL | TC-CIM-06; #1016; config-edit apply via the generated service's config-sha256 label; restart proven at DOCKER-ENGINE level (systemctl restart docker -> unattended return via restart policy, anchored post-restart clean collections); rotation attributed via anchored --since audit events, not export growth (#1021). |
| CIM-R007 | Generated Compose runs container as the selected non-root identity (user: SIGNALS_UID:SIGNALS_GID + group_add ELEVARQ_SHARE_GID, defaults 10001:10001+2000), no added caps, no root entrypoint; inputs read-only; volumes provisioned per RID-R005 | installer-e2e.sh | COVERED | BEHAVIORAL | TC-CIM-01/07; #1016; #1021; revised by #1036 — e2e exercises the DEFAULT knobs; custom knobs proven by the wave-2 TC-RID-E2E-CustomIdentity leg (#1039). |
| INV-CIM-01 | Container runtime process is always the selected NON-ROOT identity (default uid 10001); no root entrypoint | installer-e2e.sh | COVERED | BEHAVIORAL | TC-CIM-01; #1016; #1021; revised by #1036. |
| INV-CIM-02 | Installer never mutates ownership/permissions of any path it did not create | installer-e2e.sh | COVERED | BEHAVIORAL | TC-CIM-03; #1016; #1021. |
| INV-CIM-03 | A secret value never appears in config.yaml, argv, shell history, logs, or diagnostics; credential files 0600 owned by the selected identity, never share-group readable | installer-e2e.sh | COVERED | BEHAVIORAL | TC-CIM-02; #1016; #1021; revised by #1036. |
| INV-CIM-04 | Re-running any verb is safe; a failed validation stops before starting and changes nothing | installer-e2e.sh | COVERED | BEHAVIORAL | TC-CIM-04/06; #1016; #1021. |

### Runtime identity and shared-group storage (#1036, epic #1014) — `specifications/runtime-identity.md`

Customer-selected non-root runtime identity (image default 10001:10001, never
mandatory) + ONE configurable share group (default GID 2000) carrying
shared-storage access. Acceptance: `specifications/runtime-identity.acceptance.md`.
Wave 1 (#1036) covers the unit-testable surface and the default-knob e2e via the
retargeted installer-e2e. Wave 2 (#1038/#1039, epic #1014) adds the shipped
no-installer compose path (RID-R008) and the cross-identity e2e matrix — the
TC-RID-E2E-* legs of `installer-e2e.sh` (custom uid:gid 4242 + custom share GID
7700 from UNPREPARED storage via documented commands only; pre-existing customer
storage via the documented ACL grant, ownership unchanged; recreation +
engine-restart persistence under the custom identity).

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| RID-R001 | Image default identity 10001:10001 is never mandatory; runtime code derives identity from the process, never a literal uid | TestPreflightGuidance_NamesRuntimeIdentityAndShareGroup | COVERED | BEHAVIORAL | #1036; guidance text asserted literal-10001-free; runtime sweep: no load-bearing 10001 literal left in internal/ or cmd/. |
| RID-R002 | Any non-root uid:gid via standard `user:` is fully functional (collect, /data store, export) with no chown and no root help | installer-e2e.sh | COVERED | BEHAVIORAL | Wave 2 (#1039): TC-RID-E2E-CustomIdentity (SIGNALS_UID/SIGNALS_GID=4242, share GID 7700; anchored clean collections for all 4 targets, ZIPs delivered) + TC-RID-E2E-PersistenceCustom (recreate + engine restart under the same identity). |
| RID-R003 | Exchange access rides on ONE configurable share group (default 2000): setgid 2770 exchange dir, membership via group_add, never uid matching or world bits | installer-e2e.sh, g5-storage-harness-test.sh, g5-current-test.py | COVERED | BEHAVIORAL | #1036: retargeted TC-CIM-07 (consumer uid 12345 reads ONLY via group_add 2000) + 2770 exchange-dir Given. TC-RID-G5 (#1039) verifies C7 on bind, named volume, NFS and SMB. Wave 2 (#1039): custom share GID 7700 (TC-RID-E2E-CustomIdentity, consumer read + rename-retire) + documented ACL grant on existing storage (TC-RID-E2E-ExistingDir). |
| RID-R004 | Handoff artifacts 0640 group-inherited; explicit chmod defeats umask; self-provisioned dirs 2770 setgid, never world bits | TestScheduledExport_FinalFileIs0640, TestScheduledExport_DirAndFileSurviveRestrictiveUmask, TestPreflightExportDirWritable_SelfProvisionsMissingDir, TestPreflightNestedUmask, TestCheckExportDestWritable_SelfProvisionsMissingDir | COVERED | BEHAVIORAL | #1036; exporter + EDW preflight + doctor C7 all provision 2770 setgid. |
| RID-R005 | /data joins the share-group model: image default 10001:2000 2770 setgid; one-shot init re-provisions for custom knobs; no root entrypoint, fail-loud DDW on wrong provisioning | installer-e2e.sh | COVERED | BEHAVIORAL | Wave 2 (#1039): TC-RID-E2E-CustomIdentity asserts the /data volume is 2770 group 7700 after the one-shot init and the store works (collections + engine-restart persistence); default path exercised by the main flow + TC-RID-E2E-PlainCompose (exchange-init converges /data). Decision record in runtime-identity.md. |
| RID-R006 | Probes/diagnostics run AS the actual identity and name it + the share-group remedy, never a literal uid | TestPreflightGuidance_NamesRuntimeIdentityAndShareGroup, TestPreflightExportDirWritable_NotWritable, TestCheckExportDestWritable_NonWritableFailsWithRemedy | COVERED | BEHAVIORAL | #1036; DDW/EDW/doctor guidance identity-derived, share-group-first. |
| RID-R007 | Installer knobs SIGNALS_UID/SIGNALS_GID/ELEVARQ_SHARE_GID flow into compose user:/group_add, credential ownership, volume provisioning, preflight probes; credentials never share-group readable | installer-e2e.sh | COVERED | BEHAVIORAL | #1036: default knobs end-to-end. Wave 2 (#1039): TC-RID-E2E-CustomIdentity proves the NON-default knobs flow everywhere (generated compose user:/group_add asserted, preflight probed as uid 4242 + group 7700, credentials 0600 owned by 4242, volumes provisioned for the custom knobs). |
| RID-R008 | No-installer compose path: shipped deploy/standalone/docker-compose.yml + .env — same identity knobs (user:/group_add), read-only inputs, exchange at export_directory (bind or named volume), profile-gated idempotent non-destructive root one-shot exchange-init (same pinned image), daemon never root | TestStandaloneComposePinsNonRootIdentity, TestStandaloneComposeInitIsProfileGatedOneShot, TestStandaloneComposeMountsAndPorts, TestStandaloneComposeVolumeInit, TestStandaloneInstallInputs, TestStandaloneComposeEntryPoints, TestComposeTrialIsolation | COVERED | BEHAVIORAL | Wave 2 (#1038): artifact contract pinned by tests/standalone_compose_test.go; live path = installer-e2e.sh TC-RID-E2E-PlainCompose (UNPREPARED exchange, documented commands only, init idempotence over a marker file, clean collections, 0640 ZIP, cross-uid consumer read). |
| RID-R009 | Remote-storage (NFS/SMB) qualification legs: custom-identity mapping (artifact owned by the selected uid), denial (C7 reports the actual identity, no ZIP published), bounded interruption (soft/timeout mounts, server-side outage assertions, no new valid ZIP while down, daemon survives, full-assertion recovery) — real export path only (#1039) | g5-storage-harness-test.sh RID-R009 guards (structural, ci-gate); provision-storage.sh legs nfs/smb-custom/denial/interrupt (behavioral, qualification G5) | COVERED | STRUCTURAL+QUALIFICATION | Guards body-scoped and stub-proven non-vacuous; behavioral verdicts land on the next qualify-candidate run. |
| INV-RID-02 | Nothing Signals creates is world-writable; no handoff artifact world-readable | TestScheduledExport_FinalFileIs0640, TestScheduledExport_DirAndFileSurviveRestrictiveUmask | COVERED | BEHAVIORAL | #1036; 0640/2770 asserted; harness Givens no longer use 0777. |

## Workflow action pinning (`specifications/release-action-pinning.md`, #921)

| Rule ID | Rule Summary | Test ID(s) | Coverage Status | Evidence Type | Notes |
|---------|-------------|------------|-----------------|---------------|-------|
| RAP-R001 | Parse workflow action and reusable workflow pins as full commit SHAs | TestWorkflowActionsPinnedToFullSHA | COVERED | BEHAVIORAL | TC-RAP-01 covers live files offline and invalid fixtures. |
| RAP-R002 | Resolve exact commits in the referenced repository | TestActionPinResolution | COVERED | BEHAVIORAL | TC-RAP-02 covers anonymous Git fetches and failure handling offline and live in verify-action-pins. |
| RAP-R003 | Require the guard through the terminal CI gate | TestActionPinGate | COVERED | BEHAVIORAL | TC-RAP-03 executes the aggregation shell with simulated job results. |
