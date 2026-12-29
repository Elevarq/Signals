# Database login verification

Operator checks for the monitoring logins created in step 2 of
[INSTALL.md](INSTALL.md). Run them before step 3; they catch the common
grant and account mistakes while an administrator is still at hand.

## PostgreSQL: one role per cluster

Roles are cluster-wide. Two monitored databases on the SAME cluster share
ONE `signals_ro` role, created once with one password; SEPARATE clusters
each get their own role and their own unique generated password. The
administrator of each cluster creates the role; no per-database re-creation.

If `CONNECT` has been revoked from `PUBLIC` on a monitored database, the
administrator additionally runs, once per such database:

```sql
GRANT CONNECT ON DATABASE <name> TO signals_ro;
```

Validate **as the monitoring user itself**, once per monitored database.
Both the login and the query must succeed and the privilege column must be
`t`; a later skip of extension-dependent collectors during collection is
normal and needs no extra grant, but a login or permission error here is a
setup fault:

```bash
psql "host=<host> dbname=<database> user=signals_ro sslmode=verify-full" \
  -c "SELECT current_database(), has_database_privilege('signals_ro', current_database(), 'CONNECT');"
```

## MySQL: account = name AND host

MySQL matches an account by BOTH name and host, so `'signals_ro'@'<host>'`
with the wrong host silently never applies — the address in INSTALL.md step
2 must be the source address MySQL sees from the Docker host. Before
creating, check no entry already exists (a second host entry is a second,
independent account):

```sql
SELECT user, host, ssl_type FROM mysql.user WHERE user = 'signals_ro';
```

After creating, verify the effective grants are exactly the documented
minimum — `SELECT, PROCESS ON *.*` and nothing more:

```sql
SHOW GRANTS FOR 'signals_ro'@'192.0.2.10';
```

`REQUIRE SSL` binds the ACCOUNT to TLS, independent of Signals'
per-target setting. The INSTALL.md template account is TLS-only, matching
the secure default (`tls` unset). For a target you deliberately run with
`tls: false`, create a SEPARATE account for that target's host WITHOUT
`REQUIRE SSL` — never remove `REQUIRE SSL` from an account used by TLS
targets. An empty `ssl_type` in the check above means plaintext is
permitted for that account; `ANY` means TLS is required. A login that
requires SSL can never be collected over plaintext; Signals never
downgrades on error.

## Fresh evidence, not fresh files

The step 5 checks accept only a per-target `success` on the LATEST
completion, with the completion time after the recorded container start.
Two behaviors make weaker checks wrong:

- On startup Signals re-exports previously stored evidence, and scheduled
  export can redeliver the latest available evidence independently of
  current collection. A new ZIP in the exchange therefore never proves a
  fresh successful collection — match `snapshot_id`, time, name and engine
  as step 5 requires. Redelivery of valid earlier evidence is correct and
  needs no action.
- A healthy container (`docker compose ps`) proves the process runs, not
  that collection succeeds. After a restart, a target whose latest
  completion is a failure stays failed regardless of process health or new
  files; rerun the step 5 checks after the next scheduled cycle instead of
  accepting file timestamps.
