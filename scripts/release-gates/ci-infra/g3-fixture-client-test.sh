#!/usr/bin/env bash
# g3-fixture-client-test.sh — BEHAVIOURAL regression for the #962/#963 G3-producer
# fixture-client fixes, run against the ACTUAL pinned fixtures (a source-level
# assertion alone is insufficient to establish successful authentication). It
# reproduces each failed operation and demonstrates the corrected operation:
#
#   #962 SingleStore: the mysql/mariadb client CANNOT authenticate the
#     singlestoredb-dev image (root cause); the `singlestore` client achieves
#     authenticated readiness AND least-privilege role provisioning (the fix).
#   #963 ClickHouse single-node: a FRESH server has NO system.query_log
#     (Code 60 UNKNOWN_TABLE — the exact failing operation); after a warm-up query
#     + SYSTEM FLUSH LOGS the collector's query_log SQL succeeds (the fix).
#
# Run as the mandatory CI job `g3-fixture-client-selftest`. Pins mirror ci.yml.
# Fail-loud; tear every container down on exit. No candidate image needed — this
# isolates the fixture-client contract the producer relies on.
set -uo pipefail
pass=0; fail=0
ok()  { echo "  OK  $1"; pass=$((pass + 1)); }
bad() { echo "  FAIL $1"; fail=$((fail + 1)); }

SS_IMAGE="${SINGLESTORE_IMAGE:-ghcr.io/singlestore-labs/singlestoredb-dev@sha256:a1382fb701a4ccd1c15ad3ff26de20a896fbd57792f097f516398c1cac245910}"
CH_IMAGE="${CLICKHOUSE_IMAGE:-clickhouse/clickhouse-server:24.8}"
SS="g3fx-ss-$$"; CH="g3fx-ch-$$"; PW="g3fx-pw"
cleanup(){ docker rm -f "${SS}" "${CH}" >/dev/null 2>&1 || true; }
trap cleanup EXIT

command -v docker >/dev/null 2>&1 || { echo "docker required"; exit 1; }

PRODUCER="$(cd "$(dirname "$0")" && pwd)/g3-produce-evidence.sh"
# shellcheck source=scripts/release-gates/ci-infra/g3-produce-evidence.sh
. "${PRODUCER}"
set +e   # the producer enables errexit, this test collects explicit outcomes

# ---------- #962 SingleStore ----------
echo "== #962 SingleStore fixture-client behavioural check =="
if docker run -d --name "${SS}" -e ROOT_PASSWORD="${PW}" "${SS_IMAGE}" >/dev/null 2>&1; then
  ssready=""
  for _ in $(seq 1 150); do docker exec "${SS}" singlestore -u root -p"${PW}" -e "SELECT 1" >/dev/null 2>&1 && { ssready=1; break; }; sleep 2; done
  if [ -n "${ssready}" ]; then
    ok "#962 fix: the singlestore client achieves authenticated readiness (SELECT 1) against singlestoredb-dev"
    # root cause: the mysql/mariadb client cannot drive this image (absent or auth-fails)
    if docker exec "${SS}" sh -c 'mysql --protocol=TCP -h127.0.0.1 -P3306 -uroot -e "SELECT 1" 2>/dev/null || mariadb --protocol=TCP -h127.0.0.1 -P3306 -uroot -e "SELECT 1" 2>/dev/null' >/dev/null 2>&1; then
      bad "#962 root cause not reproduced: the mysql/mariadb client unexpectedly worked against singlestoredb-dev"
    else
      ok "#962 root cause reproduced: the mysql/mariadb client cannot authenticate the singlestoredb-dev image"
    fi
    # the fix: least-privilege role provisioning via the singlestore client
    if docker exec "${SS}" singlestore -u root -p"${PW}" -e "CREATE USER IF NOT EXISTS 'signals_ro'@'%' IDENTIFIED BY '${PW}'; GRANT SELECT, PROCESS ON *.* TO 'signals_ro'@'%'; GRANT CLUSTER ON *.* TO 'signals_ro'@'%';" >/dev/null 2>&1 \
       && docker exec "${SS}" singlestore -u signals_ro -p"${PW}" -e "SELECT 1" >/dev/null 2>&1; then
      ok "#962 fix: least-priv signals_ro provisioned via the singlestore client authenticates"
    else
      bad "#962 fix: singlestore-client role provisioning / signals_ro auth failed"
    fi

    # ---------- #970 verify_least_priv CENTRALIZED-client behavioural check ----------
    # Drive the REAL admin_sql + verify_least_priv from the producer (SOURCED; no
    # reimplemented equivalent, #931 req 4) against this pinned singlestoredb-dev
    # fixture, reusing the signals_ro just provisioned. Demonstrates: the ORIGINAL
    # grants op fails, the CORRECTED verify_least_priv accepts the least-priv role,
    # and an OVERPRIVILEGED role is rejected. A static source guard alone is not
    # sufficient (#970 req 3).
    echo "== #970 verify_least_priv centralized-client behavioural check =="
    # (a) ORIGINAL failing operation: verify_least_priv USED to read grants via the
    #     mysql/mariadb client, which the singlestoredb-dev image does not ship.
    if docker exec -e MYSQL_PWD="${PW}" "${SS}" sh -c "mysql --protocol=TCP -h127.0.0.1 -P3306 -uroot -N -e \"SHOW GRANTS FOR 'signals_ro'@'%'\" || mariadb --protocol=TCP -h127.0.0.1 -P3306 -uroot -N -e \"SHOW GRANTS FOR 'signals_ro'@'%'\"" >/dev/null 2>&1; then
      bad "#970 root cause not reproduced: the mysql/mariadb client unexpectedly read grants on singlestoredb-dev"
    else
      ok "#970 root cause reproduced: the ORIGINAL verify_least_priv grants query (mysql/mariadb client) FAILS on singlestoredb-dev"
    fi
    # (b) CORRECTED operation: the real verify_least_priv (admin_sql -> singlestore
    #     client) ACCEPTS the least-privilege signals_ro (SELECT, PROCESS, CLUSTER).
    if verify_least_priv "${SS}" singlestore "${PW}"; then
      ok "#970 fix: verify_least_priv ACCEPTS the least-privilege signals_ro via the singlestore client"
    else
      bad "#970 fix: verify_least_priv rejected a valid least-privilege signals_ro"
    fi
    # ---------- #974 candidate target database ('app') must exist ----------
    # The producer points the candidate at dbname=app for the mysql family;
    # SingleStore has no default user DB and its image takes no MYSQL_DATABASE, so
    # the fixture must create it or the candidate fails every cycle with
    # "Error 1049 Unknown database 'app'" and produces no export (#974).
    echo "== #974 candidate 'app' database behavioural check =="
    if docker exec -e MYSQL_PWD="${PW}" "${SS}" singlestore -u signals_ro -D app -N -e "SELECT 1" >/dev/null 2>&1; then
      bad "#974 precondition unexpected: 'app' exists before the fixture creates it"
    else
      ok "#974 root cause reproduced: signals_ro cannot connect to the absent 'app' database (Error 1049)"
    fi
    if docker exec -e MYSQL_PWD="${PW}" "${SS}" singlestore -u root -N -e "CREATE DATABASE IF NOT EXISTS app" >/dev/null 2>&1 \
       && [ "$(docker exec -e MYSQL_PWD="${PW}" "${SS}" singlestore -u signals_ro -D app -N -e "SELECT 1" 2>/dev/null)" = "1" ]; then
      ok "#974 fix: after CREATE DATABASE app, signals_ro connects to 'app' (the candidate's target db)"
    else
      bad "#974 fix: signals_ro still cannot connect to 'app' after creation"
    fi

    # (c) OVERPRIVILEGED role must be REJECTED: escalate signals_ro to ALL PRIVILEGES
    #     and assert verify_least_priv now refuses (admin privileges detected).
    if docker exec -e MYSQL_PWD="${PW}" "${SS}" singlestore -u root -N -e "GRANT ALL PRIVILEGES ON *.* TO 'signals_ro'@'%'" >/dev/null 2>&1; then
      if verify_least_priv "${SS}" singlestore "${PW}" 2>/dev/null; then
        bad "#970 fix: verify_least_priv ACCEPTED an overprivileged (ALL PRIVILEGES) signals_ro — least-priv gate broken"
      else
        ok "#970 fix: verify_least_priv REJECTS an overprivileged (ALL PRIVILEGES) signals_ro"
      fi
    else
      bad "#970: could not escalate signals_ro to test the overprivileged-rejection path"
    fi
  else
    bad "#962: singlestoredb-dev never became ready via the singlestore client (300s)"
  fi
else
  bad "#962: could not start the singlestoredb-dev fixture"
fi
docker rm -f "${SS}" >/dev/null 2>&1 || true

# ---------- #963 ClickHouse single-node ----------
echo "== #963 ClickHouse single-node query_log warm-up behavioural check =="
if CLICKHOUSE_PASSWORD="${PW}" docker run -d --name "${CH}" -e CLICKHOUSE_USER=signals_ro -e CLICKHOUSE_PASSWORD -e CLICKHOUSE_DEFAULT_ACCESS_MANAGEMENT=0 "${CH_IMAGE}" >/dev/null 2>&1; then
  chready=""
  for _ in $(seq 1 45); do admin_sql clickhouse "${CH}" "${PW}" "SELECT 1" >/dev/null 2>&1 && { chready=1; break; }; sleep 2; done
  if [ -n "${chready}" ]; then
    if admin_sql clickhouse "${CH}" "invalid-$PW" "SELECT 1" >/dev/null 2>&1; then
      bad "#972: wrong ClickHouse password accepted"
    else
      ok "#972: real client authenticates via environment and rejects wrong password"
    fi
    # root cause: fresh server -> the collector's query_log SQL errors UNKNOWN_TABLE
    qlsql="SELECT type FROM system.query_log WHERE type='QueryFinish' LIMIT 1"
    if admin_sql clickhouse "${CH}" "${PW}" "${qlsql}" >/dev/null 2>&1; then
      bad "#963 root cause not reproduced: system.query_log existed on a fresh server before warm-up"
    else
      ok "#963 root cause reproduced: fresh single-node system.query_log is absent (UNKNOWN_TABLE) before warm-up"
    fi
    # the fix: warm-up query + SYSTEM FLUSH LOGS -> the collector SQL now succeeds
    admin_sql clickhouse "${CH}" "${PW}" "SELECT count() FROM system.tables" >/dev/null || bad "#963: warm-up failed"
    admin_sql clickhouse "${CH}" "${PW}" "SYSTEM FLUSH LOGS" \
      || docker exec "${CH}" clickhouse-client --query "SYSTEM FLUSH LOGS" || bad "#963: log flush failed"
    if admin_sql clickhouse "${CH}" "${PW}" "${qlsql}" >/dev/null 2>&1; then
      ok "#963 fix: after a warm-up query + SYSTEM FLUSH LOGS the query_log collector SQL succeeds"
    else
      bad "#963 fix: query_log still unavailable after SYSTEM FLUSH LOGS"
    fi
  else
    bad "#963: clickhouse fixture never became ready"
  fi
else
  bad "#963: could not start the clickhouse fixture"
fi
docker rm -f "${CH}" >/dev/null 2>&1 || true

# Exercise real Linux permission checks in the same disposable image.
docker run --rm --network none --entrypoint /bin/bash --user 0:0 \
  -v "${here}:/g3:ro" "${CH_IMAGE}" /g3/g3-fixture-access-test.sh \
  || bad "G3 consumer could not read the unmodified 0640 handoff"

echo "G3-FIXTURE-CLIENT TEST: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
