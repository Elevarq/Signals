#!/usr/bin/env bash
#
# G4 JKL-representative END-TO-END acceptance (#3). Requirement-linked to the
# flagship fundamental capabilities (SIGNALS-R033 multi-target, engine-identity,
# SIGNALS-R036 persistence, SIGNALS-R127 shared export, SAR-R002 cross-uid) and
# the acceptance-contract G4.
#
# Starting from the CANDIDATE image and the CUSTOMER-FACING config example (no
# internal shortcuts): ONE Signals instance, TWO PostgreSQL targets + ONE MySQL
# target, each configured independently in signals.yaml, exporting to an
# existing customer-managed shared directory. Asserts, with real operations:
#   - authenticated external administration (signalsctl via token, from outside);
#   - collection from all three targets with the CORRECT per-target engine;
#   - a valid snapshot export per target to the shared dir;
#   - a DIFFERENT consumer uid can read the exports;
#   - restart preserves all targets + config, and a second cycle still exports;
#   - one target down does not stop the others (SIGNALS-R033 isolation).
#
# Env: CANDIDATE_IMAGE_DIGEST (required). Exit 0 = JKL e2e passed.

set -euo pipefail

: "${CANDIDATE_IMAGE_DIGEST:?G4 JKL requires CANDIDATE_IMAGE_DIGEST}"
bash "$(dirname "$0")/../validate-digest.sh" "${CANDIDATE_IMAGE_DIGEST}" image

net="g4jkl-net"
work="$(mktemp -d)"
exportdir="${work}/exports"
mkdir -p "${exportdir}"
# Canonicalize so the provisioned fixture is symlink-free (some runners put tmp
# under a symlinked parent); the cleanup fence (#933) requires abspath==realpath.
exportdir="$(cd "${exportdir}" && pwd -P)"
TOKEN="g4-jkl-local-only-token-abcdefghijklmnop"
SIGNALS_UID=10001
SHARE_GID="$(id -g)"
names=(g4-pg1 g4-pg2 g4-mysql g4-signals)
cleanup() {
  for n in "${names[@]}"; do docker rm -f "$n" >/dev/null 2>&1 || true; done
  docker network rm "${net}" >/dev/null 2>&1 || true
  rm -rf "${work}" 2>/dev/null || true
}
# shellcheck source=scripts/release-gates/ci-infra/capture-gate-diagnostics.sh
. "$(dirname "$0")/capture-gate-diagnostics.sh"
# #932/#933: the fenced, privileged export-dir cleanup (clear_qualification_exports)
# — the SAME function the behavioural regression (jkl-clear-exports-test.sh) exercises.
# shellcheck source=scripts/release-gates/ci-infra/jkl-clear-exports.sh
. "$(dirname "$0")/jkl-clear-exports.sh"
. "$(dirname "$0")/jkl-collection.sh"
# #934: DB-fixture readiness / least-priv collection-account provisioning /
# pre-start authenticated verification — the SAME functions the behavioural
# regression (jkl-db-readiness-test.sh) exercises.
# shellcheck source=scripts/release-gates/ci-infra/jkl-db-readiness.sh
. "$(dirname "$0")/jkl-db-readiness.sh"
# Capture diagnostics (container logs/state, mounts) BEFORE teardown, preserving
# the original exit code (#923).
on_exit() { local rc=$?; capture_gate_diagnostics g4-jkl || true; cleanup; exit "${rc}"; }
trap on_exit EXIT

# #929/#930: the product names scheduled exports `<instance>-t<targetID>-<ts>.zip`
# (by numeric target ID, not the target name — internal/export/scheduled.go), so
# locate a target's export by the authoritative identity INSIDE metadata.json,
# never by the filename. The resolution + duplicate/ambiguity/engine semantics
# live in jkl_resolve_export.py — the SAME function the behavioural regression
# (jkl-export-match-test.sh) exercises, so the gate and its test share one code
# path (no reimplemented equivalent).
JKL_RESOLVE="$(dirname "$0")/jkl_resolve_export.py"
zip_for_target() { python3 "${JKL_RESOLVE}" "${exportdir}" "$1"; }
have_zip() { zip_for_target "$1" >/dev/null 2>&1; }

docker network create "${net}" >/dev/null

echo "G4 JKL: start 2x PostgreSQL + 1x MySQL + least-priv monitoring roles"
docker run -d --name g4-pg1 --network "${net}" -e POSTGRES_PASSWORD=pw postgres:17 >/dev/null
docker run -d --name g4-pg2 --network "${net}" -e POSTGRES_PASSWORD=pw postgres:16 >/dev/null
docker run -d --name g4-mysql --network "${net}" -e MYSQL_ROOT_PASSWORD=pw -e MYSQL_DATABASE=orders mysql:8.4 >/dev/null

# #934: for EVERY fixture, prove the REAL networked server is serving (authenticated
# SQL — MySQL additionally discriminates the real TCP 3306 server from the socket-only
# port-0 init server), provision the least-priv collection account FAIL-LOUD (the old
# `|| true` swallowed the failure that left signals_ro missing → Error 1045), then
# PROVE that exact account authenticates over TCP to its target db BEFORE Signals is
# started. All phases fail closed through the shared jkl-db-readiness.sh functions.
mysql_server_ready g4-mysql root pw
mysql_provision_ro g4-mysql root pw signals_ro pw
pg_server_ready    g4-pg1 postgres pw
pg_provision_ro    g4-pg1 postgres pw signals_ro pw
pg_server_ready    g4-pg2 postgres pw
pg_provision_ro    g4-pg2 postgres pw signals_ro pw
# Pre-start authenticated-TCP verification of the EXACT collection account / db / path
# that each configured target uses (mysql-orders -> orders; pg targets -> postgres):
mysql_verify_ro g4-mysql signals_ro pw orders
pg_verify_ro    g4-pg1   signals_ro pw postgres
pg_verify_ro    g4-pg2   signals_ro pw postgres
echo "G4 JKL: all 3 fixtures ready; signals_ro authenticates over TCP to each target db (pre-start verified)"

echo "G4 JKL: render the CUSTOMER-FACING config (examples/signals.jkl.yaml shape) for this network"
cat > "${work}/signals.yaml" <<YAML
signals:
  poll_interval: 30s
  # Manual phases use the documented R092 override and verify new snapshot IDs.
  min_snapshot_interval: 1s
  export_on_collect: true
  export_dest: /exports
targets:
  - name: pg-primary
    engine: postgresql
    host: g4-pg1
    port: 5432
    dbname: postgres
    user: signals_ro
    sslmode: disable
    password_env: PGPW
    enabled: true
  - name: pg-reporting
    engine: postgresql
    host: g4-pg2
    port: 5432
    dbname: postgres
    user: signals_ro
    sslmode: disable
    password_env: PGPW
    enabled: true
  - name: mysql-orders
    engine: mysql
    host: g4-mysql
    port: 3306
    dbname: orders
    user: signals_ro
    sslmode: disable
    password_env: PGPW
    enabled: true
database:
  path: /data/signals.db
YAML

run_signals() {
  docker rm -f g4-signals >/dev/null 2>&1 || true
  docker run -d --name g4-signals --network "${net}" --user "${SIGNALS_UID}:${SIGNALS_UID}" \
    --group-add "$SHARE_GID" -e SIGNALS_LOG_JSON=true \
    -p 38091:8081 \
    -e SIGNALS_API_TOKEN="${TOKEN}" -e SIGNALS_ENV=dev -e SIGNALS_ALLOW_INSECURE_PG_TLS=true \
    -e PGPW=pw \
    -v "${work}/signals.yaml:/etc/signals/signals.yaml:ro" \
    -v "${exportdir}:/exports" \
    -v "${work}/data:/data" \
    "${CANDIDATE_IMAGE_DIGEST}" >/dev/null
}
mkdir -p "${work}/data"
sudo chown "${SIGNALS_UID}:${SIGNALS_UID}" "${work}/data"
prepare_qualification_exports "$exportdir" "$SIGNALS_UID"

echo "G4 JKL: start ONE Signals instance against the 3-target config"
run_signals
for _ in $(seq 1 30); do curl -fsS "http://127.0.0.1:38091/livez" >/dev/null 2>&1 && break; sleep 2; done

echo "G4 JKL: authenticated external administration (signalsctl from another container)"
sc() { docker run --rm --network "${net}" "${CANDIDATE_IMAGE_DIGEST}" signalsctl --api-addr http://g4-signals:8081 --api-token "${TOKEN}" "$@"; }
sc status >/dev/null || { echo "G4 JKL: FAIL — external signalsctl admin not reachable" >&2; exit 1; }

# Startup delivers automatically. For manual phases, an older startup ZIP
# must not win the race against the collection just accepted by the API.
cycle_ready() {
  local phase="$1" request="$2" t sid events
  have_zip pg-primary && have_zip pg-reporting && have_zip mysql-orders || return 1
  if [ "$phase" = first-cycle ]; then return 0; fi
  [ -n "$request" ] || return 1
  events=$(docker logs g4-signals 2>&1) || return 1
  for t in pg-primary pg-reporting mysql-orders; do
    sid=$(sid_of "$t") || return 1
    if [ "$phase" = partial-failure ] && [ "$t" = pg-reporting ]; then sid=""; fi
    jkl_completed "$request" "$t" "$sid" <<<"$events" || return 1
  done
}

assert_exports() {
  local phase="$1" request="${2:-}"
  for _ in $(seq 1 30); do
    if cycle_ready "$phase" "$request"; then break; fi
    sleep 2
  done
  local t eng z
  for t in pg-primary pg-reporting mysql-orders; do
    case "$t" in mysql-orders) eng=mysql ;; *) eng=postgresql ;; esac
    # Resolve + assert engine in one call to the production resolver: exits
    # non-zero (with a reason) on no-export / ambiguous-identity / engine-mismatch.
    if ! z="$(python3 "${JKL_RESOLVE}" "${exportdir}" "${t}" --expect-engine "${eng}")"; then
      echo "G4 JKL[$phase]: FAIL — ${t} export did not resolve with engine=${eng} (see reason above)" >&2
      return 1
    fi
    if [ ! -r "$z" ] || [ "$(stat -c %u:%g:%a "$z")" != "$SIGNALS_UID:$SHARE_GID:640" ]; then
      echo "G4 JKL[$phase]: $t cross-UID read or publication mode failed" >&2
      return 1
    fi
    echo "G4 JKL[$phase]: ${t} -> $(basename "$z") (engine=${eng})"
  done
  if ! cycle_ready "$phase" "$request"; then
    echo "G4 JKL[$phase]: missing matching completion and export for request $request" >&2
    return 1
  fi
  echo "G4 JKL[$phase]: 3 target exports present with correct engine identity"
}

# Freshness is proven ONLY by a change in snapshot_id (never timestamps). These
# call the SAME shared resolver (jkl_resolve_export.py) the behavioural regression
# exercises. sid_of prints a target's current export snapshot_id or fails closed.
sid_of() { python3 "${JKL_RESOLVE}" "${exportdir}" "$1" --print-snapshot-id; }
# A healthy target MUST advance to a new snapshot_id vs its recorded baseline.
assert_advanced() { # phase target baseline
  python3 "${JKL_RESOLVE}" "${exportdir}" "$2" --assert-new-since "$3" >/dev/null 2>&1
  case "$?" in
    0) echo "G4 JKL[$1]: ${2} advanced to a NEW snapshot_id (fresh collection)" ;;
    6) echo "G4 JKL[$1]: FAIL — ${2} snapshot_id unchanged vs baseline (no new collection)" >&2; return 1 ;;
    *) echo "G4 JKL[$1]: FAIL — ${2} snapshot identity unverifiable (fail closed)" >&2; return 1 ;;
  esac
}
# An unavailable target MUST remain stale: its re-exported historical snapshot
# keeps the previous snapshot_id and is NEVER counted as a new collection.
assert_stale() { # phase target baseline
  python3 "${JKL_RESOLVE}" "${exportdir}" "$2" --assert-new-since "$3" >/dev/null 2>&1
  case "$?" in
    6) echo "G4 JKL[$1]: ${2} correctly STALE (re-exported historical snapshot; NOT a new collection)" ;;
    0) echo "G4 JKL[$1]: FAIL — ${2} advanced while unavailable (must stay stale)" >&2; return 1 ;;
    *) echo "G4 JKL[$1]: FAIL — ${2} snapshot identity unverifiable (fail closed)" >&2; return 1 ;;
  esac
}

assert_exports first-cycle
# Record per-target baseline snapshot_ids from the first cycle's exports.
base_pp="$(sid_of pg-primary)"; base_pr="$(sid_of pg-reporting)"; base_mo="$(sid_of mysql-orders)"

echo "G4 JKL: runner UID $(id -u) read all three 0640 archives via GID $SHARE_GID"

echo "G4 JKL: restart Signals; targets persist AND a new cycle produces NEW snapshot_ids"
# Clear the fenced export fixture so this phase's freshness evaluates a clean
# per-target set (necessary: exports accumulate across cycles — see
# jkl-clear-exports.sh). Privileged (dir is signals-uid-owned) but fence-scoped.
clear_qualification_exports "${exportdir}"
docker restart g4-signals >/dev/null
for _ in $(seq 1 30); do curl -fsS "http://127.0.0.1:38091/livez" >/dev/null 2>&1 && break; sleep 2; done
sc status | grep -q pg-primary || { echo "G4 JKL: FAIL — targets did not persist across restart" >&2; exit 1; }
request=$(jkl_trigger)
assert_exports after-restart "$request"
# A SUCCESSFUL post-restart collection advances every (healthy) target to a new
# snapshot_id — persistence AND freshness, not persistence alone.
assert_advanced after-restart pg-primary   "${base_pp}" || exit 1
assert_advanced after-restart pg-reporting "${base_pr}" || exit 1
assert_advanced after-restart mysql-orders "${base_mo}" || exit 1
base_pp="$(sid_of pg-primary)"; base_pr="$(sid_of pg-reporting)"; base_mo="$(sid_of mysql-orders)"

echo "G4 JKL: partial failure — one target down; healthy advance, down stays stale (SIGNALS-R033)"
docker rm -f g4-pg2 >/dev/null   # pg-reporting unavailable
clear_qualification_exports "${exportdir}"   # #932: fenced privileged cleanup
request=$(jkl_trigger)
assert_exports partial-failure "$request"
# Healthy targets produce genuinely new snapshots; the down target only re-exports
# its last-known historical snapshot (same snapshot_id) — classified stale, never
# counted as a successful collection.
assert_advanced partial-failure pg-primary   "${base_pp}" || exit 1
assert_advanced partial-failure mysql-orders "${base_mo}" || exit 1
assert_stale    partial-failure pg-reporting "${base_pr}" || exit 1

echo "G4 JKL: PASS — one instance, 2xPG+1xMySQL, independent config, external admin, per-target engine identity, shared export + cross-uid read, restart persistence, snapshot_id freshness (healthy advance, down stale), partial-failure isolation — against ${CANDIDATE_IMAGE_DIGEST}"

# #944: record REAL-execution evidence (digest-bound), replacing the bare
# G4_JKL_WIRED env flag. Reaching this line means every fail-loud assertion above
# passed (external admin, per-target engine identity, cross-uid read, restart
# persistence, snapshot_id freshness, partial-failure isolation). Emitted before
# the EXIT trap tears the fixtures down; the reviewer entrypoint verifies it.
python3 "$(dirname "$0")/emit-provision-evidence.py" \
  --out "${GATE_DIAG_DIR:-$(pwd)/gate-diagnostics}/g4-jkl/g4-jkl-evidence.json" \
  --digest "${CANDIDATE_IMAGE_DIGEST}" --gate G4.jkl \
  --assertions external_admin_ok,per_target_engine_identity_ok,cross_uid_read_ok,restart_persistence_ok,snapshot_freshness_ok,partial_failure_isolation_ok \
  --targets pg-primary,pg-reporting,mysql-orders \
  --observed "sid_pg_primary=${base_pp},sid_pg_reporting=${base_pr},sid_mysql_orders=${base_mo}"
