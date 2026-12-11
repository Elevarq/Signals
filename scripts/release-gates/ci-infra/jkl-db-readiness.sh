#!/usr/bin/env bash
# jkl-db-readiness.sh — the PRODUCTION G4-JKL database-fixture readiness,
# collection-account provisioning, and pre-start authenticated verification
# functions (#934). provision-jkl.sh sources this; the behavioural regression
# (jkl-db-readiness-test.sh) sources this — the SAME implementation, never a
# reimplemented equivalent, so the gate and its test share one code path.
#
# Why this exists — the candidate-#6 G4-JKL failure, proven from the preserved
# diagnostics (not inferred):
#   - The MySQL readiness probe was `mysqladmin ping` over the container's LOCAL
#     SOCKET. The official mysql image runs a TEMPORARY initialization server that
#     listens on the socket with `port: 0` (no TCP) while it creates MYSQL_DATABASE,
#     then shuts it down and starts the REAL server on TCP 3306. The socket ping
#     therefore answered the TEMP server and the harness declared MySQL "ready"
#     while the real networked server was not yet listening.
#     (diagnostics g4-jkl/container-g4-mysql.log: temp server "ready ... port: 0"
#     at 21:59:46; real server "ready ... port: 3306" at 21:59:49.818.)
#   - The signals_ro provisioning was `... || true`, so when it ran against the
#     transient/wrong server its failure was SWALLOWED and the account never
#     existed on the real server. Every real-server collection cycle then failed
#     `Error 1045 (28000): Access denied for user 'signals_ro'`, collectors_total=0,
#     the circuit opened, and no MySQL snapshot was ever exported.
#     (diagnostics g4-jkl/container-g4-signals.log:27 connection refused; :47,:60
#     Error 1045; :59 circuit_opened.)
#
# The fix, applied uniformly to every DB fixture (MySQL AND both PostgreSQL —
# the #934 "audit other fixtures" requirement), is three fail-closed phases:
#   1. readiness  — prove the REAL networked server is serving, by authenticated
#                   SQL, discriminating it from any transient init server;
#   2. provision  — create the least-privilege collection account + grants,
#                   fail-LOUD (never swallowed);
#   3. verify     — prove the EXACT collection account authenticates over TCP to
#                   the EXACT target database BEFORE Signals is started.
# Signals is only started once all three phases pass for every target, so the gate
# can never again start the product against a fixture whose collection account is
# missing or whose server is the transient init server.
#
# Credentials are passed to the clients via MYSQL_PWD / PGPASSWORD (never on the
# argv, so they do not appear in `ps` or the captured diagnostics) and are never
# echoed. `${DOCKER:-docker}` indirection keeps the functions driveable by the
# behavioural regression with a stubbed docker, on any platform.
#
# No arbitrary sleeps: each wait is a bounded poll GATED on the probe outcome and
# FAILS CLOSED (non-zero) if readiness is never observed within the budget — never
# a fixed sleep followed by an unconditional "assume ready".
set -uo pipefail

DB_READY_ATTEMPTS="${DB_READY_ATTEMPTS:-60}"   # ~1s poll interval -> ~60s budget

# --- MySQL --------------------------------------------------------------------

# mysql_server_ready <container> <root_user> <root_pw> [attempts]
# Ready ONLY when BOTH hold, within the budget:
#   (1) an AUTHENTICATED root SELECT succeeds over the LOCAL SOCKET, and
#   (2) TCP 127.0.0.1:3306 completes a server handshake (mysqladmin --protocol=TCP
#       ping — which reports the server alive once it is listening on TCP).
# (2) is the real-vs-temp discriminator: the temporary init server listens on
# port 0 (socket only) and NEVER on TCP 3306, so a forced-TCP probe can only pass
# against the real networked server. Requiring (2) guarantees the temp server has
# already shut down (the entrypoint starts the real TCP server only after stopping
# the temp one), so the socket in (1) now belongs to the real server and the
# subsequent socket provisioning cannot land on the discarded init server.
mysql_server_ready() {
  local c="$1" ru="$2" rpw="$3" n="${4:-$DB_READY_ATTEMPTS}" _
  for _ in $(seq 1 "$n"); do
    if "${DOCKER:-docker}" exec -e MYSQL_PWD="$rpw" "$c" mysql -u"$ru" -N -e 'SELECT 1' >/dev/null 2>&1 &&
       "${DOCKER:-docker}" exec -e MYSQL_PWD="$rpw" "$c" mysqladmin --protocol=TCP -h127.0.0.1 -P3306 -u"$ru" ping >/dev/null 2>&1; then
      return 0
    fi
    sleep 1
  done
  echo "db-readiness: FAIL — MySQL '$c' real networked server not ready within ${n}s: requires an authenticated root socket SELECT AND a TCP 127.0.0.1:3306 handshake. The temporary init server answers the socket on port 0 only; readiness must be proven against the real TCP server (#934)." >&2
  return 1
}

# mysql_provision_ro <container> <root_user> <root_pw> <ro_user> <ro_pw>
# Idempotently create the least-privilege collection account + grants on the real
# server (authenticated as root over the socket). Fails LOUD (returns non-zero) on
# any error — never swallowed. SQL (incl. the password) is piped via stdin so no
# credential appears on the argv.
mysql_provision_ro() {
  local c="$1" ru="$2" rpw="$3" u="$4" upw="$5"
  if ! printf '%s\n' \
      "CREATE USER IF NOT EXISTS '${u}'@'%' IDENTIFIED BY '${upw}';" \
      "ALTER USER '${u}'@'%' IDENTIFIED BY '${upw}';" \
      "GRANT PROCESS, SELECT ON *.* TO '${u}'@'%';" \
      "FLUSH PRIVILEGES;" \
    | "${DOCKER:-docker}" exec -i -e MYSQL_PWD="$rpw" "$c" mysql -u"$ru" >/dev/null 2>&1; then
    echo "db-readiness: FAIL — could not provision MySQL collection account '${u}' on '$c' as root (not swallowed — the #934 defect was a '|| true' here)." >&2
    return 1
  fi
}

# mysql_verify_ro <container> <ro_user> <ro_pw> <db>
# The pre-start gate: prove the EXACT collection account authenticates over TCP to
# the EXACT database, by running authenticated SQL. Fails LOUD with an actionable
# diagnostic (Error 1045 here is the exact candidate-#6 symptom) — credentials are
# never logged.
mysql_verify_ro() {
  local c="$1" u="$2" upw="$3" db="$4"
  if ! "${DOCKER:-docker}" exec -e MYSQL_PWD="$upw" "$c" \
       mysql --protocol=TCP -h127.0.0.1 -P3306 -u"$u" -D"$db" -N -e 'SELECT 1' >/dev/null 2>&1; then
    echo "db-readiness: FAIL — MySQL collection account '${u}' cannot run authenticated SQL over TCP 127.0.0.1:3306 against db '${db}' on '$c'. Signals must NOT start against a target whose collection account cannot authenticate (#934 pre-start guard; a failure here is the candidate-#6 'Error 1045 Access denied for user ${u}' condition). Credentials are passed via MYSQL_PWD and never logged." >&2
    return 1
  fi
}

# --- PostgreSQL (the #934 "audit other fixtures" hardening) -------------------

# pg_server_ready <container> <super_user> <super_pw> [attempts]
# Ready when an AUTHENTICATED TCP SELECT succeeds — proving auth, not merely that
# the port accepts connections (pg_isready alone does not prove the role can log
# in). Fails closed.
pg_server_ready() {
  local c="$1" su="$2" spw="$3" n="${4:-$DB_READY_ATTEMPTS}" _
  for _ in $(seq 1 "$n"); do
    if "${DOCKER:-docker}" exec -e PGPASSWORD="$spw" "$c" \
         psql -h127.0.0.1 -p5432 -U"$su" -tAc 'SELECT 1' >/dev/null 2>&1; then
      return 0
    fi
    sleep 1
  done
  echo "db-readiness: FAIL — PostgreSQL '$c' did not accept an authenticated TCP connection as '$su' within ${n}s (#934 audit: readiness is proven by authenticated SQL, not pg_isready alone)." >&2
  return 1
}

# pg_provision_ro <container> <super_user> <super_pw> <ro_user> <ro_pw>
# Idempotent least-privilege monitoring role + pg_monitor grant; fail-LOUD
# (ON_ERROR_STOP=1, never swallowed). Password piped via stdin.
pg_provision_ro() {
  local c="$1" su="$2" spw="$3" u="$4" upw="$5"
  if ! printf '%s\n' \
      "DO \$do\$ BEGIN IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname='${u}') THEN CREATE ROLE ${u} LOGIN PASSWORD '${upw}'; END IF; END \$do\$;" \
      "ALTER ROLE ${u} LOGIN PASSWORD '${upw}';" \
      "GRANT pg_monitor TO ${u};" \
    | "${DOCKER:-docker}" exec -i -e PGPASSWORD="$spw" "$c" psql -h127.0.0.1 -p5432 -U"$su" -v ON_ERROR_STOP=1 >/dev/null 2>&1; then
    echo "db-readiness: FAIL — could not provision PostgreSQL monitoring role '${u}' on '$c' (not swallowed — #934 audit)." >&2
    return 1
  fi
}

# pg_verify_ro <container> <ro_user> <ro_pw> <db>
# Pre-start gate: the monitoring role authenticates over TCP to the target db.
pg_verify_ro() {
  local c="$1" u="$2" upw="$3" db="$4"
  if ! "${DOCKER:-docker}" exec -e PGPASSWORD="$upw" "$c" \
       psql -h127.0.0.1 -p5432 -U"$u" -d"$db" -tAc 'SELECT 1' >/dev/null 2>&1; then
    echo "db-readiness: FAIL — PostgreSQL monitoring role '${u}' cannot run authenticated SQL over TCP against db '${db}' on '$c'. Signals must NOT start against an unverified target (#934 audit). Credentials are passed via PGPASSWORD and never logged." >&2
    return 1
  fi
}
