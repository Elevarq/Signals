# MySQL Monitoring Grants

## Status

ACTIVE

## Purpose

Define the least-privilege, read-only MySQL role Signals uses to run the MySQL
collector catalog (`specifications/mysql-collectors.md`), and
characterize the cross-user / sensitive evidence each grant exposes
(Elevarq/Signals #545, audit finding F2). Source-permission-first: the database
grant is the primary collection boundary; Signals-side redaction is defense in
depth, not a substitute. PostgreSQL behavior is unchanged.

## Empirical findings (live MySQL 8.4 Community Server)

| Grant | Examples of visibility |
|-------|--------------------|
| `GRANT SELECT ON *.*` | identity, global_variables, global_status, innodb_metrics, table_statistics, engines, schemata, replication_status, statement_digests, innodb_transactions, data_locks, data_lock_waits, metadata_locks, replica_applier_status, group_replication_members, replica_lag — **but** `information_schema.PROCESSLIST` / `INNODB_TRX` show only the monitoring session's own rows |
| `+ GRANT PROCESS ON *.*` | the above with `mysql_processlist_v1` and `mysql_innodb_transactions_v1` surfacing **all** sessions/transactions (operational visibility) |

The `integration-mysql` job requires `status=success` for each registered
collector under `SELECT, PROCESS`. That includes the shared `server_identity_v1`
as well as every MySQL-specific collector. The replay evidence for MySQL
8.0.46 under `scripts/release-gates/reviewer/testdata/g3-replay/mysql-8.0`
records a successful attempt for each of these collectors.
`REPLICATION CLIENT` is **not** required; the replication collectors read
`performance_schema` views a `SELECT`-granted role can read (zero rows on a
standalone server = a legitimate empty result).

## Decision

- **Baseline monitoring role = `GRANT SELECT, PROCESS ON *.*`** — read-only,
  covers the entire MySQL catalog. `PROCESS` is the one privilege beyond `SELECT`;
  it is a read-only monitoring privilege (no data mutation).
- **No elevated/optional grant** is needed (unlike SingleStore's `CLUSTER`). A
  standalone server returns empty replication/Group-Replication results.
- The role has no schema write privilege and never mutates the target (Signals
  safety baseline).

## Cross-user / sensitive exposure (what each grant makes visible)

`PROCESS` is the privilege that broadens visibility from the collector's own
session to **every** session/account on the server. With `PROCESS`, these
collectors can surface other users' SQL and locked data:

| Collector | Sensitive field | What it exposes | Collection control |
|-----------|-----------------|-----------------|------------------|
| `mysql_processlist_v1` | `INFO` | the live SQL text of every session | `high_sensitivity_collectors_enabled` |
| `mysql_innodb_transactions_v1` | `trx_query` | the live SQL of every active transaction | `high_sensitivity_collectors_enabled` |
| `mysql_statement_digests_v1` | `DIGEST_TEXT` | the normalized sample SQL per digest (cross-account workload) | `collect_normalized_query_text` |
| `mysql_data_locks_v1` | `LOCK_DATA` | the locked index-key values (row data) | `high_sensitivity_collectors_enabled` |

Non-SQL metadata (schema/table names, engine/version, counters, replication
channel/GTID state, account user/host in `PROCESSLIST`) is collected as native
evidence. By default `high_sensitivity_collectors_enabled` is true, so authorized
live SQL and locked key values can appear in exports. Disabling it redacts
`INFO`, `trx_query` and `LOCK_DATA`. The live qualification fixture explicitly
disables this setting in `examples/mysql-daemon.yaml`. The independent
`collect_normalized_query_text` option defaults to false, keeping `DIGEST_TEXT`
redacted unless enabled (see `structural-query-text.md`).

Signals masks supported structured credential literals in retained SQL
regardless of the sensitivity setting (INV-SIGNALS-07). Arbitrary literals
and comments can still contain sensitive data.

## Rules

| ID | Rule |
|----|------|
| **MYG-R001** | Baseline role = `GRANT SELECT, PROCESS ON *.*`; read-only, covers all 27 collectors. The count must match `CatalogFor("mysql")`. No write/admin/superuser privilege is ever required. |
| **MYG-R002** | `PROCESS` is the only privilege beyond `SELECT`; it broadens `PROCESSLIST` / `INNODB_TRX` from own-session to all sessions. Without it those are own-session only (not denied) and the rest of the catalog is unaffected. |
| **MYG-R003** | Every collector that can surface cross-user SQL or locked row data (`INFO`, `trx_query`, `DIGEST_TEXT`, `LOCK_DATA`) is `HighSensitivity` and follows the corresponding collection control above. The DB grant is the primary boundary. |
| **MYG-R004** | No elevated/optional grant is required; replication/Group-Replication absence is a legitimate empty result, never a failure. |

## Example

```sql
CREATE USER IF NOT EXISTS 'signals_ro'@'%' IDENTIFIED BY '<password>';
GRANT SELECT, PROCESS ON *.* TO 'signals_ro'@'%';
```

Operator privacy note: granting `PROCESS` lets the monitoring role observe every
session's live SQL and active-transaction SQL. Omitting `PROCESS` limits that to the collector's own session at
the cost of operational visibility. The password is supplied out of band (env /
secret manager), never checked in.

## Traceability

Acceptance: `specifications/mysql-grants.acceptance.md`. MYG-R003's redaction
surface is enforced by the catalog redaction guard
(`TestMySQLCatalogNoUnredactedSensitiveColumn`, MYC-R004/R008); the SELECT+PROCESS
grant model is exercised by the `integration-mysql` live qualification.
`TestMySQLGrantCatalogCount` compares MYG-R001 with the registry (#1009).
The additions since the previous count were `server_identity_v1`,
`mysql_innodb_index_stats_v1`, `mysql_partitions_v1`,
`mysql_column_histograms_v1` and `mysql_foreign_keys_v1`.
