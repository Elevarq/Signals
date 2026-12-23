# MySQL Support

## Status

ACTIVE

## Purpose

Operator-facing support page for MySQL as a Signals target (Elevarq/Signals #547):
engine identification, version policy, configuration, least-privilege grants,
native workload/storage evidence, and known limitations. It is an INDEX that
cites the authoritative specs — it does not restate (and cannot drift from) the
cross-engine version matrix or the grant model, which are owned elsewhere
(VSP-R005). It agrees with those specs by construction.

## Engine identification

A MySQL target is identified by a **positive signal**, never inferred from port or
wire protocol: `internal/engineid` resolves `VERSION()` / `@@version_comment` /
`@@version_compile_os`. MySQL, MariaDB (distinct), and SingleStore all speak the
MySQL wire protocol but resolve to distinct engine identities
(`singlestore-engine-identity.md`). The snapshot records `engine=mysql` and the
real server version as `engine_version`.

## Version policy

Owned by `specifications/version-support-policy.md`. Principle: Signals qualifies
the relevant MySQL **LTS** releases and may additionally qualify selected widely
deployed **legacy** releases; **Innovation** releases are best-effort unless
explicitly qualified. For MySQL:

- **Qualified (live CI):** MySQL **8.0** (8.0.46, legacy), **8.4 LTS**,
  **9.7 LTS** (9.7.4), and the current **26.10 Innovation** (calendar-versioned,
  GA 2026-10-20) — each a pinned digest in the `integration-mysql` matrix. The live
  test requires `status=success` for every registered collector. 26.10 is an explicitly qualified Innovation leg
  (#831): the Innovation track is best-effort *unless* a specific release is
  pinned and live-qualified, which 26.10 now is.
- **Best-effort:** other Innovation releases (calendar-versioned since 26.7) not
  individually pinned, and non-pinned LTS patch releases. Qualifying 26.10 does
  not imply any other Innovation release; an LTS qualification does not imply the
  Innovation track.
- Older versions are best-effort. Missing `performance_schema` views
  introduced in 8.0 result in explicit per-collector skips.
- **Unknown versions** are collected best-effort with the real `engine_version`
  recorded; never claimed qualified without CI evidence.

## Configuration

- Connection defaults are engine-aware (`engine-connection-defaults.md`): MySQL
  uses port **3306**; an explicit port/database always wins; `dbname` is optional
  for MySQL (server-wide monitoring). Env (`SIGNALS_TARGET_ENGINE=mysql`) and YAML
  produce equivalent resolved targets.
- TLS: PostgreSQL-style `sslmode` (verify-ca / verify-full verify against the
  configured CA; fail-closed) via the shared MySQL-wire path
  (`singlestore-connection-hardening.md`).

## Least-privilege grants

Owned by `specifications/mysql-grants.md`: baseline `GRANT SELECT, PROCESS ON *.*`
(read-only, no write/admin). `PROCESS` broadens `PROCESSLIST`/`INNODB_TRX` to all
sessions. The default settings can retain authorized live SQL and locked key
values. Normalized digest text requires separate opt-in. See MYG-R003 for the
collection controls. No elevated grant required.

## Native workload / storage evidence

The MySQL catalog (`mysql-collectors.md`) covers identity, config/status,
InnoDB metrics, schema/table sizing, processlist, replication + Group Replication
state, InnoDB transactions / data-locks / lock-waits / metadata-locks, and the
Performance Schema statement-digest workload (`events_statements_summary_by_digest`).
The workload identity is the MySQL `DIGEST` (`workload-measurement-model.md`), never
equated with a PostgreSQL `queryid` or another engine's identity.

## Known limitations

- `performance_schema` statement digests with zero rows trigger a check. When
  Performance Schema is off the collector records `skipped` with reason
  `perf_schema_disabled`. An enabled server may return a valid empty result.
- `data_locks` / `data_lock_waits` require MySQL 8.0+ and are skipped on 5.7.
- Replication / Group Replication collectors return empty on a standalone server.
- Signals is read-only; it never requires a write/admin grant and never mutates
  the target.

## Rules

| ID | Rule |
|----|------|
| **MYS-R001** | This support page carries no independent support claim: the version matrix, grants, defaults, collectors, and identity are owned by the cited specs and this page agrees with them (VSP-R005). |
| **MYS-R002** | MySQL support claims distinguish qualified (live CI: 8.0 + 8.4 + 9.7 + 26.10) from best-effort releases, per `version-support-policy.md`; one image never qualifies a whole line, and qualifying 26.10 never implies another Innovation release. |

## Traceability

Acceptance: `specifications/mysql-support.acceptance.md`. Cites
`version-support-policy.md` (VSP), `mysql-grants.md` (MYG),
`mysql-collectors.md` (MYC), `engine-connection-defaults.md` (ECONN),
`workload-measurement-model.md` (WMM), `singlestore-engine-identity.md`.
