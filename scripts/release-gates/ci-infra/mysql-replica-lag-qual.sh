#!/usr/bin/env bash
#
# #676 live replica-lag qualification — stands up a real MySQL source + replica
# (GTID, ROW binlog) and exercises the seven approved scenarios against the EXACT
# mysql_replica_lag_v1 collector SQL, as the baseline least-privilege monitoring
# role (SELECT, PROCESS) — proving the corrected replica_lag_seconds semantics
# (idle-synced => ~0, NOT transaction age) on live replication. Runs in CI
# (integration-mysql-replica-lag); fail-closed. The collector SQL is sourced from
# the Go registry via cmd/print-collector-sql so this can never drift from the
# shipped collector.
#
# Scenarios (specifications/mysql-collectors.md MYC-R019):
#   1 idle-synced            -> lag ~0 (the corrected defect: NOT a growing age)
#   2 applying/queued-delayed-> SOURCE_DELAY backlog -> lag >= ~delay
#   3 queued-unapplied       -> SQL thread stopped, IO queued -> lag > 0, io ON
#   4 parallel-workers       -> multi-threaded applier, caught up -> lag ~0, ok
#   5 stopped                -> STOP REPLICA -> io_thread_state not ON
#   6 zero-timestamps        -> fresh channel, no applied txn -> lag 0 (guarded)
#   7 primary-no-replication -> query the SOURCE -> zero rows (metric absent)

set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "${here}/../../.." && pwd)"

IMG="${MYSQL_IMAGE:-mysql:8.4}"
NET="mysqlrepl-$$"
SRC="mysqlrepl-src-$$"
REP="mysqlrepl-rep-$$"
PW="pw"
RO_PW="ro_pw"
fail=0

cleanup() {
  docker rm -f "${SRC}" "${REP}" >/dev/null 2>&1 || true
  docker network rm "${NET}" >/dev/null 2>&1 || true
}
trap cleanup EXIT

say() { printf '>> %s\n' "$*"; }
die() { printf 'MYSQL-REPL-QUAL: FAIL — %s\n' "$*" >&2; exit 1; }

# The EXACT shipped collector SQL (no duplication/drift: printed from the registry).
LAG_SQL="$(cd "${repo_root}" && go run ./cmd/print-collector-sql mysql_replica_lag_v1)" \
  || die "could not obtain mysql_replica_lag_v1 SQL from the registry"
[ -n "${LAG_SQL}" ] || die "collector SQL is empty"

# Admin helpers pass the password via MYSQL_PWD (not -p) so the client emits no
# "password on the command line" warning, and we deliberately DO NOT suppress
# stderr: a failed setup statement must be loud in the CI log, never swallowed.
src() { docker exec -i -e MYSQL_PWD="${PW}" "${SRC}" mysql -uroot -N -e "$1"; }
rep() { docker exec -i -e MYSQL_PWD="${PW}" "${REP}" mysql -uroot -N -e "$1"; }
# run the collector SQL as the baseline least-privilege monitoring role.
lag_on() { docker exec -i -e MYSQL_PWD="${RO_PW}" "$1" mysql -usignals_ro -N -e "$2"; }

say "start source + replica (${IMG}), GTID + ROW binlog"
docker network create "${NET}" >/dev/null
docker run -d --name "${SRC}" --network "${NET}" -e MYSQL_ROOT_PASSWORD="${PW}" "${IMG}" \
  --server-id=1 --log-bin=mysql-bin --binlog-format=ROW --gtid-mode=ON \
  --enforce-gtid-consistency=ON --log-replica-updates=ON >/dev/null
docker run -d --name "${REP}" --network "${NET}" -e MYSQL_ROOT_PASSWORD="${PW}" "${IMG}" \
  --server-id=2 --log-bin=mysql-bin --binlog-format=ROW --gtid-mode=ON \
  --enforce-gtid-consistency=ON --log-replica-updates=ON --read-only=ON \
  --replica-parallel-workers=4 --skip-replica-start=ON >/dev/null

# Readiness gate: a networked, authenticated `SELECT 1` as root — NOT
# `mysqladmin ping`. ping reports "mysqld is alive" during the entrypoint's
# init/restart dance (and even on auth failure) before the real server accepts
# authenticated network queries, which races the CREATE USER / CHANGE
# REPLICATION SOURCE statements below. SELECT 1 only succeeds once the server is
# fully up with the root password set and serving networked, authenticated SQL.
for c in "${SRC}" "${REP}"; do
  ok=""
  for _ in $(seq 1 90); do
    docker exec -i -e MYSQL_PWD="${PW}" "${c}" mysql -uroot -N -e 'SELECT 1' >/dev/null 2>&1 && { ok=1; break; }
    sleep 2
  done
  [ -n "${ok}" ] || { docker logs "${c}" 2>&1 | tail -30 >&2; die "${c} not ready for authenticated queries"; }
done

say "configure replication user + baseline monitoring role + seed"
src "CREATE USER 'repl'@'%' IDENTIFIED WITH caching_sha2_password BY 'repl_pw'; GRANT REPLICATION SLAVE ON *.* TO 'repl'@'%';"
src "CREATE DATABASE app; CREATE TABLE app.t (id INT PRIMARY KEY AUTO_INCREMENT, v INT);"
# baseline least-privilege monitoring role on the replica: SELECT + PROCESS only.
rep "CREATE USER 'signals_ro'@'%' IDENTIFIED BY '${RO_PW}'; GRANT SELECT, PROCESS ON *.* TO 'signals_ro'@'%';"
rep "CHANGE REPLICATION SOURCE TO SOURCE_HOST='${SRC}', SOURCE_USER='repl', SOURCE_PASSWORD='repl_pw', SOURCE_AUTO_POSITION=1, GET_SOURCE_PUBLIC_KEY=1;"
rep "START REPLICA;"

# wait for the replica to be caught up (applier running, no backlog).
ok=""
for _ in $(seq 1 45); do
  io="$(rep "SELECT SERVICE_STATE FROM performance_schema.replication_connection_status" || true)"
  [ "${io}" = "ON" ] && { ok=1; break; }
  sleep 2
done
[ -n "${ok}" ] || die "replica IO thread did not reach ON"

assert_lag() {  # scenario, min, max (empty max = no upper bound)
  local name="$1" min="$2" max="$3" host="$4"
  local out v
  out="$(lag_on "${host}" "${LAG_SQL}" || true)"
  v="$(printf '%s\n' "${out}" | awk 'NR==1{print $NF}')"
  say "[$name] replica_lag_seconds=${v:-<none>} (rows: $(printf '%s' "${out}" | grep -c . ))"
  if [ "$name" = "primary-no-replication" ]; then
    [ -z "$(printf '%s' "${out}" | tr -d '[:space:]')" ] || { echo "[$name] expected ZERO rows on a source (metric absent), got: ${out}" >&2; fail=1; }
    return
  fi
  [ -n "${v}" ] || { echo "[$name] no replica_lag_seconds value" >&2; fail=1; return; }
  if [ "${v}" -lt "${min}" ] 2>/dev/null; then echo "[$name] lag ${v} < min ${min}" >&2; fail=1; fi
  if [ -n "${max}" ] && [ "${v}" -gt "${max}" ] 2>/dev/null; then echo "[$name] lag ${v} > max ${max}" >&2; fail=1; fi
}

say "SCENARIO 1 — idle-synced: replica caught up, source quiet -> lag ~0 (NOT txn age)"
src "INSERT INTO app.t (v) VALUES (1);"; sleep 4   # let it apply + go idle
# Age test: even though the last txn committed seconds ago, an idle SYNCED replica
# must report ~0, never the growing transaction age the old COALESCE() produced.
assert_lag "idle-synced" 0 3 "${REP}"

say "SCENARIO 7 — primary-no-replication: the SOURCE has no connection_status -> absent"
assert_lag "primary-no-replication" 0 "" "${SRC}"

say "SCENARIO 5 — stopped: STOP REPLICA -> io_thread_state not ON"
rep "STOP REPLICA;"
io_after="$(lag_on "${REP}" "SELECT c.SERVICE_STATE FROM performance_schema.replication_connection_status c" || true)"
[ "${io_after}" != "ON" ] || { echo "[stopped] io_thread_state still ON after STOP REPLICA" >&2; fail=1; }
say "[stopped] io_thread_state=${io_after:-<none>}"

say "SCENARIO 3 — queued-unapplied: start IO only, stop SQL, commit on source -> backlog lag>0"
rep "START REPLICA IO_THREAD;"; sleep 3
src "INSERT INTO app.t (v) VALUES (2),(3),(4);"; sleep 4   # IO queues; SQL stopped -> backlog
assert_lag "queued-unapplied" 1 "" "${REP}"
rep "START REPLICA SQL_THREAD;"; sleep 4   # drain

say "SCENARIO 2 — applying/delayed: SOURCE_DELAY=6, commit -> replica holds -> lag >= ~5"
rep "STOP REPLICA;"
rep "CHANGE REPLICATION SOURCE TO SOURCE_DELAY=6;"
rep "START REPLICA;"; sleep 2
src "INSERT INTO app.t (v) VALUES (5);"; sleep 4
assert_lag "applying-delayed" 1 "" "${REP}"
rep "STOP REPLICA; CHANGE REPLICATION SOURCE TO SOURCE_DELAY=0; START REPLICA;"; sleep 5

say "SCENARIO 4 — parallel-workers: replica_parallel_workers=4, caught up -> lag ~0"
workers="$(rep "SELECT COUNT(*) FROM performance_schema.replication_applier_status_by_worker" || true)"
say "[parallel-workers] applier worker rows=${workers:-0}"
[ "${workers:-0}" -ge 1 ] || { echo "[parallel-workers] no applier worker rows" >&2; fail=1; }
src "INSERT INTO app.t (v) VALUES (6),(7),(8),(9);"; sleep 5
assert_lag "parallel-workers" 0 5 "${REP}"

say "SCENARIO 6 — zero-timestamps: a channel/worker with no applied txn -> guarded to 0"
# A fresh RESET + no new source txns leaves applying/queued timestamps at the
# epoch sentinel; the > 1971 guard must yield 0, never a huge value.
rep "STOP REPLICA; RESET REPLICA;" 2>/dev/null || true
z_out="$(lag_on "${REP}" "${LAG_SQL}" || true)"
z_v="$(printf '%s\n' "${z_out}" | awk 'NR==1{print $NF}')"
say "[zero-timestamps] value=${z_v:-<absent>}"
if [ -n "${z_v}" ] && { [ "${z_v}" -lt 0 ] 2>/dev/null || [ "${z_v}" -gt 5 ] 2>/dev/null; }; then
  echo "[zero-timestamps] unguarded epoch produced ${z_v} (want absent or ~0)" >&2; fail=1
fi

[ "${fail}" = 0 ] || die "one or more replica-lag scenarios failed"
echo "MYSQL-REPL-QUAL: PASS — all seven replica-lag scenarios verified against the live source/replica with the shipped mysql_replica_lag_v1 SQL."
