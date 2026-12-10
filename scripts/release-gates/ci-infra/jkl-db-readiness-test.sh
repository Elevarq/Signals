#!/usr/bin/env bash
# jkl-db-readiness-test.sh — BEHAVIOURAL regression for the G4-JKL DB-fixture
# readiness / provisioning / pre-start verification (#934). It exercises the ACTUAL
# production functions in jkl-db-readiness.sh — the same code provision-jkl.sh
# invokes — never a reimplemented equivalent.
#
# Part A (runs anywhere) drives the real functions against a STUB `docker` that
# models the candidate-#6 failure shape:
#   - the temporary init server answers the LOCAL SOCKET (and a bare `mysqladmin
#     ping`) immediately, while the REAL server is not yet listening on TCP 3306;
#   - the signals_ro account does not exist until it is provisioned, so an
#     authenticated-TCP probe as signals_ro fails (the Error 1045 symptom) until
#     provisioning succeeds.
# It asserts the functions REFUSE to declare readiness on the socket/temp server,
# FAIL LOUD when provisioning errors (no `|| true` swallow), and gate on the exact
# collection account authenticating over TCP.
#
# Part B (hosted Linux + Docker) runs the real functions against a real mysql:8.4:
# server_ready waits for the real TCP server; verify_ro fails before provisioning
# (signals_ro absent) and succeeds after. SKIPPED with a message elsewhere.
#
# Run as CI job `jkl-db-readiness-selftest`.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
# shellcheck source=scripts/release-gates/ci-infra/jkl-db-readiness.sh
. "${here}/jkl-db-readiness.sh"
pass=0; fail=0
ok()  { echo "  OK  $1"; pass=$((pass + 1)); }
bad() { echo "  FAIL $1"; fail=$((fail + 1)); }
work="$(mktemp -d)"; trap 'rm -rf "${work}" 2>/dev/null || true' EXIT

# ---------------------------------------------------------------------------
# Part A: behavioural, against a stub `docker`.
# ---------------------------------------------------------------------------
mkdir -p "${work}/bin"
cat > "${work}/bin/docker" <<'STUB'
#!/usr/bin/env bash
# Stub `docker` modelling the #934 fixture transition. Classifies the client
# invocation and returns per the scenario in $STUB_SCEN, using counters under
# $STUB_STATE. It drains stdin so piped provisioning SQL does not deadlock.
set -u
all="$*"
# Drain piped SQL ONLY on the `-i` (provisioning) path; draining unconditionally
# would block when the caller's stdin is a terminal.
for a in "$@"; do [ "$a" = "-i" ] && { cat >/dev/null 2>&1 || true; break; }; done
st="${STUB_STATE}"; scen="${STUB_SCEN}"
bump() { local f="${st}.$1"; local n=0; [ -f "$f" ] && n="$(cat "$f")"; n=$((n + 1)); echo "$n" > "$f"; echo "$n"; }

case "${all}" in
  *mysqladmin*--protocol=TCP*ping*)                    # MySQL real-server TCP handshake probe
    c="$(bump tcp)"
    case "${scen}" in
      mysql_never_tcp) exit 1 ;;                       # real TCP server never comes up
      mysql_race)      if [ "$c" -ge 3 ]; then exit 0; else exit 1; fi ;;  # up from the 3rd poll
      *)               exit 0 ;;
    esac ;;
  *mysqladmin*ping*)                                   # bare socket ping (the OLD probe) — temp server answers
    exit 0 ;;
  *mysql*--protocol=TCP*-usignals_ro*)                 # signals_ro authenticated-TCP verify
    if [ -f "${st}.myprov" ]; then exit 0; else exit 1; fi ;;   # 1045 until provisioned
  *mysql*-uroot*-N*SELECT*)                            # socket root SELECT (temp OR real answers)
    exit 0 ;;
  *mysql*-uroot*)                                      # root provisioning via stdin
    case "${scen}" in
      mysql_provision_fail) exit 1 ;;                  # provisioning error must NOT be swallowed
      *) : > "${st}.myprov"; exit 0 ;;
    esac ;;
  *psql*-Usignals_ro*)                                 # pg signals_ro authenticated-TCP verify
    if [ -f "${st}.pgprov" ]; then exit 0; else exit 1; fi ;;
  *psql*ON_ERROR_STOP*|*psql*-Upostgres*ON_ERROR_STOP*)  # pg provisioning via stdin
    : > "${st}.pgprov"; exit 0 ;;
  *psql*-Upostgres*)                                   # pg server-ready authenticated SELECT
    exit 0 ;;
  *) exit 0 ;;
esac
STUB
chmod +x "${work}/bin/docker"
export DOCKER="${work}/bin/docker"

newstate() { export STUB_STATE="${work}/state.$1"; rm -f "${STUB_STATE}".* 2>/dev/null || true; }

# A1 — socket/temp answers but the real TCP server never comes up: readiness MUST
#      fail closed (the #934 defect accepted the socket ping and proceeded).
export STUB_SCEN=mysql_never_tcp; newstate a1
if mysql_server_ready g4-mysql root pw 2 >/dev/null 2>&1; then
  bad "A1 mysql_server_ready accepted the socket/temp server as ready (no real TCP 3306)"
else
  ok  "A1 mysql_server_ready FAILS closed when the real TCP 3306 server never appears (socket alone is not ready)"
fi

# A2 — DEFECT 1 (false readiness during temporary MySQL initialization) + the fix.
#      The bare socket ping (the OLD probe) is alive immediately — answered by the
#      temp init server — while the REAL server is not yet serving on TCP 3306; the
#      corrected readiness must REJECT this and wait for the real server.
export STUB_SCEN=mysql_race
newstate a2def
old_ready=1; "${DOCKER}" exec -e MYSQL_PWD=pw g4-mysql mysqladmin ping >/dev/null 2>&1 || old_ready=0
real_tcp=1; "${DOCKER}" exec -e MYSQL_PWD=pw g4-mysql mysqladmin --protocol=TCP -h127.0.0.1 -P3306 -uroot ping >/dev/null 2>&1 || real_tcp=0
if [ "${old_ready}" = 1 ] && [ "${real_tcp}" = 0 ]; then
  ok  "A2 DEFECT-1 reproduced: the OLD socket 'mysqladmin ping' reports READY while the real TCP 3306 server is NOT yet serving (temp init server answers the socket)"
else
  bad "A2 did not reproduce the false-readiness defect (old_ready=${old_ready} real_tcp=${real_tcp})"
fi
newstate a2
if mysql_server_ready g4-mysql root pw 5 >/dev/null 2>&1 && [ "$(cat "${STUB_STATE}.tcp")" -ge 3 ]; then
  ok  "A2 FIX: mysql_server_ready becomes ready ONLY after the real TCP 3306 handshake succeeds (rejects the temp-init false readiness)"
else
  bad "A2 mysql_server_ready did not gate on the real TCP handshake"
fi

# A3 — DEFECT 2 (suppressed account-provisioning failure) + the fix. The raw
#      provisioning command fails, but the old `|| true` suppresses it to success;
#      the corrected mysql_provision_ro surfaces the failure (fails loud).
export STUB_SCEN=mysql_provision_fail; newstate a3
raw_rc=0; printf 'x' | "${DOCKER}" exec -i -e MYSQL_PWD=pw g4-mysql mysql -uroot >/dev/null 2>&1 || raw_rc=$?
sup_rc=0; { printf 'x' | "${DOCKER}" exec -i -e MYSQL_PWD=pw g4-mysql mysql -uroot >/dev/null 2>&1 || true; } || sup_rc=$?
if [ "${raw_rc}" != 0 ] && [ "${sup_rc}" = 0 ]; then
  ok  "A3 DEFECT-2 reproduced: raw provisioning fails (rc=${raw_rc}) but '|| true' SUPPRESSES it to success (rc=0)"
else
  bad "A3 did not reproduce the suppressed-provisioning defect (raw_rc=${raw_rc} sup_rc=${sup_rc})"
fi
if mysql_provision_ro g4-mysql root pw signals_ro pw >/dev/null 2>&1; then
  bad "A3 mysql_provision_ro swallowed a provisioning failure"
else
  ok  "A3 FIX: mysql_provision_ro FAILS loud when provisioning errors (not swallowed)"
fi

# A4 — pre-start guard end to end: verify FAILS before provisioning (the 1045
#      candidate-#6 symptom) and SUCCEEDS only after the account is provisioned.
export STUB_SCEN=mysql_e2e; newstate a4
mysql_server_ready g4-mysql root pw 3 >/dev/null 2>&1 || bad "A4 server_ready unexpectedly failed"
if mysql_verify_ro g4-mysql signals_ro pw orders >/dev/null 2>&1; then
  bad "A4 mysql_verify_ro passed before signals_ro was provisioned (would have started Signals into Error 1045)"
else
  ok  "A4 mysql_verify_ro FAILS before provisioning (the candidate-#6 Error 1045 condition is caught pre-start)"
fi
mysql_provision_ro g4-mysql root pw signals_ro pw >/dev/null 2>&1 || bad "A4 provisioning unexpectedly failed"
if mysql_verify_ro g4-mysql signals_ro pw orders >/dev/null 2>&1; then
  ok  "A4 mysql_verify_ro PASSES once signals_ro is provisioned (authenticated TCP to db 'orders')"
else
  bad "A4 mysql_verify_ro still failed after provisioning"
fi

# A5 — PostgreSQL fixtures get the identical audit treatment.
export STUB_SCEN=pg_e2e; newstate a5
pg_server_ready g4-pg1 postgres pw 3 >/dev/null 2>&1 || bad "A5 pg_server_ready unexpectedly failed"
if pg_verify_ro g4-pg1 signals_ro pw postgres >/dev/null 2>&1; then
  bad "A5 pg_verify_ro passed before the monitoring role was provisioned"
else
  ok  "A5 pg_verify_ro FAILS before provisioning (PG fixtures audited the same way)"
fi
pg_provision_ro g4-pg1 postgres pw signals_ro pw >/dev/null 2>&1 || bad "A5 pg provisioning unexpectedly failed"
if pg_verify_ro g4-pg1 signals_ro pw postgres >/dev/null 2>&1; then
  ok  "A5 pg_verify_ro PASSES once the monitoring role is provisioned"
else
  bad "A5 pg_verify_ro still failed after provisioning"
fi

# A6 — static wiring: the gate uses the shared functions, not the #934 defect.
pj="${here}/provision-jkl.sh"
if grep -q 'jkl-db-readiness.sh' "${pj}"; then ok "A6 provision-jkl.sh sources the shared jkl-db-readiness.sh"; else bad "A6 provision-jkl.sh does not source jkl-db-readiness.sh"; fi
if grep -Eq 'mysqladmin[[:space:]]+ping' "${pj}"; then
  bad "A6 provision-jkl.sh still uses a bare 'mysqladmin ping' for MySQL readiness (the #934 defect)"
else
  ok  "A6 provision-jkl.sh no longer uses a bare socket 'mysqladmin ping' for readiness"
fi
for fn in mysql_server_ready mysql_provision_ro mysql_verify_ro pg_server_ready pg_provision_ro pg_verify_ro; do
  if grep -q "${fn}" "${pj}"; then ok "A6 provision-jkl.sh calls ${fn}"; else bad "A6 provision-jkl.sh does not call ${fn}"; fi
done
if grep -Eq "(CREATE USER|CREATE ROLE)[^|]*signals_ro.*\|\|[[:space:]]*true" "${pj}"; then
  bad "A6 provision-jkl.sh still swallows signals_ro provisioning with '|| true'"
else
  ok  "A6 provision-jkl.sh no longer swallows signals_ro provisioning with '|| true'"
fi
# the verify_ro calls must precede the Signals container start (run_signals).
start_line="$(grep -n 'run_signals$' "${pj}" | tail -1 | cut -d: -f1)"
verify_line="$(grep -n 'mysql_verify_ro' "${pj}" | head -1 | cut -d: -f1)"
if [ -n "${start_line}" ] && [ -n "${verify_line}" ] && [ "${verify_line}" -lt "${start_line}" ]; then
  ok  "A6 the pre-start authenticated verification runs BEFORE Signals is started"
else
  bad "A6 verification does not clearly precede the Signals start"
fi

# ---------------------------------------------------------------------------
# Part B: real functions against a real mysql:8.4 (hosted Linux + Docker).
# ---------------------------------------------------------------------------
if [ "$(uname -s)" = "Linux" ] && command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
  unset DOCKER   # use the real docker
  net="jkl934-net-$$"; c="jkl934-mysql-$$"
  cleanupB() { docker rm -f "$c" >/dev/null 2>&1 || true; docker network rm "${net}" >/dev/null 2>&1 || true; }
  trap 'cleanupB; rm -rf "${work}" 2>/dev/null || true' EXIT
  docker network create "${net}" >/dev/null 2>&1 || true
  docker run -d --name "$c" --network "${net}" -e MYSQL_ROOT_PASSWORD=pw -e MYSQL_DATABASE=orders mysql:8.4 >/dev/null

  # Best-effort race observation: as soon as the bare socket ping is alive, is the
  # real TCP server still down? (Informational — the narrow window may be missed.)
  observed_race=0
  for _ in $(seq 1 60); do
    if docker exec -e MYSQL_PWD=pw "$c" mysqladmin ping >/dev/null 2>&1; then
      if ! docker exec -e MYSQL_PWD=pw "$c" mysqladmin --protocol=TCP -h127.0.0.1 -P3306 -uroot ping >/dev/null 2>&1; then
        observed_race=1
      fi
      break
    fi
    sleep 1
  done
  if [ "${observed_race}" = 1 ]; then
    echo "  INFO observed the race window (socket ping alive while real TCP 3306 still down)"
  else
    echo "  INFO race window not captured this run (timing-dependent; not a failure)"
  fi

  if mysql_server_ready "$c" root pw 60; then
    ok "B mysql_server_ready reaches the REAL TCP 3306 server"
  else
    bad "B mysql_server_ready never saw the real TCP server"
  fi
  if mysql_verify_ro "$c" signals_ro pw orders >/dev/null 2>&1; then
    bad "B signals_ro authenticated before being provisioned (unexpected)"
  else
    ok "B signals_ro FAILS authenticated-TCP verify before provisioning (the real Error 1045 condition)"
  fi
  if mysql_provision_ro "$c" root pw signals_ro pw; then
    ok "B mysql_provision_ro provisions signals_ro on the real server (fail-loud path returns success)"
  else
    bad "B mysql_provision_ro failed against the real server"
  fi
  if mysql_verify_ro "$c" signals_ro pw orders; then
    ok "B signals_ro authenticates over TCP to db 'orders' AFTER provisioning (the fix)"
  else
    bad "B signals_ro still cannot authenticate after provisioning"
  fi
  cleanupB
else
  echo "  SKIP Part B (real mysql:8.4) — requires hosted Linux + Docker. Covered by CI job jkl-db-readiness-selftest and the canonical AMD64 G4-JKL run."
fi

echo "JKL-DB-READINESS SELFTEST: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
