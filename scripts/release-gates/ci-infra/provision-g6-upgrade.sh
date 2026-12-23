#!/usr/bin/env bash
#
# G6 populated-volume UPGRADE acceptance (#945) — DOCKER NAMED-VOLUME variant.
#
# Proves a CUSTOMER with a deployed, POPULATED install can upgrade to candidate #7
# WITHOUT data loss, using the ACTUAL previously-distributed immutable images and a
# REAL persistent volume + running containers:
#
#   1.9.0 -> candidate   beta.1 -> candidate   beta.2 -> candidate
#   beta.3 -> candidate   + a CLEAN candidate install
#
# For each source version V (pinned by digest): run V against a fresh Docker NAMED
# VOLUME (/data) and a live PostgreSQL target; let the DAEMON populate real state
# (registered target + collection history + snapshot metadata + instance identity)
# via its own poll-driven collection + export; ESTABLISH the pre-upgrade state
# (copy /data/signals.db out, read with sqlite3) WHILE V is still running; stop V
# (volume persists); start CANDIDATE on the SAME volume; assert: successful start,
# migration completion, authenticated API, collection + export work, restart on the
# same volume, migration idempotency, and preservation of instance identity /
# registered targets / credential references / collection history / snapshot
# metadata. Fail loud; capture diagnostics BEFORE teardown (#923).
#
# SCOPE — this is the DOCKER named-volume upgrade acceptance. It does NOT establish
# Kubernetes PVC upgrade (StatefulSet/Deployment + PersistentVolumeClaim + helm
# upgrade, Recreate strategy per specifications/singleton-store-upgrade.md); that is
# a DISTINCT acceptance and is NOT claimed here.
#
# Env: CANDIDATE_IMAGE_DIGEST (required, pinned <ref>@sha256:…). Exit 0 = every
# source-version upgrade + the clean install preserved state against the candidate.

set -euo pipefail

# --- pure, unit-testable preservation oracle (sourced by the behavioural test) --
# All operate on a COPIED-OUT /data/signals.db file via sqlite3 (version-independent
# at the SQL level); they are the part most likely to carry a logic bug, so the
# behavioural regression drives these exact functions over fixtures (#931 req 4).

g6_instance_id()    { sqlite3 "$1" "SELECT value FROM meta WHERE key='instance_id'" 2>/dev/null; }
g6_target_fp()      { sqlite3 "$1" "SELECT name||'|'||host||'|'||port||'|'||dbname||'|'||username||'|'||secret_type||'|'||secret_ref FROM targets ORDER BY name" 2>/dev/null; }
g6_snapshot_ids()   { sqlite3 "$1" "SELECT id FROM snapshots ORDER BY id" 2>/dev/null; }
g6_snapshot_count() { sqlite3 "$1" "SELECT COUNT(*) FROM snapshots" 2>/dev/null | tr -d '[:space:]'; }
g6_ledger()         { sqlite3 "$1" "SELECT filename FROM schema_migrations ORDER BY filename" 2>/dev/null; }

# The beta.4 (candidate) EMBEDDED migration set — every one MUST be present in the
# post-upgrade ledger (a main-line source keeps its historical ordinals too via
# reconcile, so this is a SUPERSET check, never an equality-on-count).
G6_EMBEDDED_MIGRATIONS="001_initial.sql 002_target_metadata.sql 003_query_results.sql 004_query_run_status.sql 005_target_cycle_outcomes.sql 006_circuit_state.sql 007_snapshot_engine.sql 008_cycle_outcome_last_error.sql 009_snapshot_source_identity.sql 010_snapshot_collection_policy.sql 011_snapshot_extensions.sql"

# assert_migrated LABEL POST_DB — every embedded beta.4 migration present.
assert_migrated() {
  local label="$1" post="$2" led m rc=0
  led="$(g6_ledger "${post}")"
  for m in ${G6_EMBEDDED_MIGRATIONS}; do
    printf '%s\n' "${led}" | grep -qxF "${m}" || { echo "G6[${label}]: FAIL — migration ${m} not applied after upgrade (migration incomplete)" >&2; rc=1; }
  done
  return "${rc}"
}

# assert_preserved LABEL PRE_DB POST_DB — instance identity, registered targets
# (incl. credential references), and collection history survive; no silent loss.
assert_preserved() {
  local label="$1" pre="$2" post="$3" rc=0 pi qi line
  pi="$(g6_instance_id "${pre}")"; qi="$(g6_instance_id "${post}")"
  [ -n "${pi}" ] || { echo "G6[${label}]: FAIL — pre-upgrade instance_id empty (the historical install was not populated; refusing to call an empty-volume upgrade a pass)" >&2; return 1; }
  [ "${pi}" = "${qi}" ] || { echo "G6[${label}]: FAIL — instance identity changed across upgrade (${pi} -> ${qi})" >&2; rc=1; }
  # every pre-upgrade target fingerprint (name/host/port/db/user/secret_type/secret_ref) still present
  while IFS= read -r line; do
    [ -n "${line}" ] || continue
    g6_target_fp "${post}" | grep -qxF "${line}" || { echo "G6[${label}]: FAIL — registered target / credential reference not preserved: ${line}" >&2; rc=1; }
  done <<EOF
$(g6_target_fp "${pre}")
EOF
  # every pre-upgrade snapshot id (collection history + metadata) still present
  while IFS= read -r line; do
    [ -n "${line}" ] || continue
    g6_snapshot_ids "${post}" | grep -qxF "${line}" || { echo "G6[${label}]: FAIL — collection-history snapshot lost across upgrade: ${line}" >&2; rc=1; }
  done <<EOF
$(g6_snapshot_ids "${pre}")
EOF
  local prec postc; prec="$(g6_snapshot_count "${pre}")"; postc="$(g6_snapshot_count "${post}")"
  [ "${postc:-0}" -ge "${prec:-0}" ] || { echo "G6[${label}]: FAIL — snapshot count decreased ${prec} -> ${postc} (silent state loss)" >&2; rc=1; }
  return "${rc}"
}

# assert_idempotent LABEL POST_DB POST2_DB — a second start re-ran no migration
# (ledger unchanged, no duplicate) and did not change instance identity.
assert_idempotent() {
  local label="$1" a="$2" b="$3" rc=0
  [ "$(g6_ledger "${a}")" = "$(g6_ledger "${b}")" ] || { echo "G6[${label}]: FAIL — migration ledger changed on restart (not idempotent / duplicate migration)" >&2; rc=1; }
  [ "$(g6_instance_id "${a}")" = "$(g6_instance_id "${b}")" ] || { echo "G6[${label}]: FAIL — instance identity changed on restart" >&2; rc=1; }
  return "${rc}"
}

# ACTUAL previously-distributed immutable artifacts (resolved index digests). Shared
# with the Kubernetes-PVC variant (#961) — declared ABOVE the source-guard so that
# runner can source this library and reuse the SAME pinned digests (one source of
# truth; no drift between the Docker and K8s upgrade matrices).
G6_HISTORICAL="\
1.9.0|ghcr.io/elevarq/signals@sha256:d882993df1dec8140cda023a0a5ee90b1f7b9f5005de0e3194d1b22e270460c8
beta.1|ghcr.io/elevarq/signals@sha256:ce4cfa0519c4f605405e695caa00c248047476fff671f415c6a463626907580b
beta.2|ghcr.io/elevarq/signals@sha256:dfd059ee2814b170f06a3ee47a61d8d1bc27cdc0962dd70f0ffa870edcfb85dc
beta.3|ghcr.io/elevarq/signals@sha256:813e2d315279532545629a7360afa7b5a83585d6487285a5bc3cbdd06e5e6447"

# Stop here when sourced for unit testing (no container side effects).
(return 0 2>/dev/null) && return 0

# --- live runner -------------------------------------------------------------

: "${CANDIDATE_IMAGE_DIGEST:?G6 upgrade requires CANDIDATE_IMAGE_DIGEST}"
here="$(cd "$(dirname "$0")" && pwd)"
bash "${here}/../validate-digest.sh" "${CANDIDATE_IMAGE_DIGEST}" image

command -v sqlite3 >/dev/null 2>&1 || { sudo apt-get update -qq && sudo apt-get install -y -qq sqlite3 >/dev/null; }

TOKEN="g6-upgrade-local-only-token-abcdefghijklmnop"
SIGNALS_UID=10001
net="g6net"
work="$(mktemp -d)"
exportdir="${work}/exports"; mkdir -p "${exportdir}"
exportdir="$(cd "${exportdir}" && pwd -P)"; sudo chown "${SIGNALS_UID}:${SIGNALS_UID}" "${exportdir}" 2>/dev/null || true

# Previously-distributed immutable artifacts: G6_HISTORICAL (defined above the
# source-guard; shared with the K8s-PVC variant, #961).
VOLUMES=""
containers=""
cleanup() {
  # best-effort; diagnostics already captured by the trap before this runs
  for c in ${containers}; do docker rm -f "${c}" >/dev/null 2>&1 || true; done
  for v in ${VOLUMES}; do docker volume rm "${v}" >/dev/null 2>&1 || true; done
  docker rm -f g6-pg >/dev/null 2>&1 || true
  docker network rm "${net}" >/dev/null 2>&1 || true
  rm -rf "${work}" 2>/dev/null || true
}
# shellcheck source=scripts/release-gates/ci-infra/capture-gate-diagnostics.sh
. "${here}/capture-gate-diagnostics.sh"
# shellcheck source=scripts/release-gates/ci-infra/jkl-db-readiness.sh
. "${here}/jkl-db-readiness.sh"
on_exit() { local rc=$?; capture_gate_diagnostics g6-upgrade || true; cleanup; exit "${rc}"; }
trap on_exit EXIT

docker network create "${net}" >/dev/null 2>&1 || true

# One shared live PostgreSQL target with a least-priv signals_ro role (authenticated).
echo "G6: start shared PostgreSQL target fixture + least-priv signals_ro"
docker run -d --name g6-pg --network "${net}" -e POSTGRES_PASSWORD=pw postgres:17 >/dev/null
pg_server_ready g6-pg postgres pw
pg_provision_ro g6-pg postgres pw signals_ro pw
pg_verify_ro    g6-pg signals_ro pw postgres

# Version-tolerant config: `engine:` OMITTED (defaults to postgresql in every era,
# incl. 1.9.0 whose targets schema has no engine field); short poll so the DAEMON
# itself populates a real snapshot without any version-specific signalsctl verb.
write_config() {
  cat > "${work}/signals.yaml" <<YAML
env: dev
database:
  path: /data/signals.db
api:
  listen_addr: 0.0.0.0:8081
signals:
  poll_interval: 5s
  min_snapshot_interval: 1s
  export_on_collect: true
  export_dest: /exports
targets:
  - name: upgrade-db
    host: g6-pg
    port: 5432
    dbname: postgres
    user: signals_ro
    sslmode: disable
    password_env: PGPW
    enabled: true
YAML
}
write_config

api_ready() { # container port -> wait for authenticated /status 200 (daemon up + populated path)
  local c="$1" hp="$2"
  for _ in $(seq 1 45); do
    curl -fsS -o /dev/null -H "Authorization: Bearer ${TOKEN}" "http://127.0.0.1:${hp}/status" 2>/dev/null && return 0
    [ "$(docker inspect -f '{{.State.Running}}' "${c}" 2>/dev/null)" = "true" ] || return 1
    sleep 2
  done
  return 1
}
run_signals() { # name image hostport volume [fresh]
  local name="$1" image="$2" hp="$3" vol="$4"
  # Keep the previous standalone account for both sides of a populated upgrade.
  local identity=(--user "${SIGNALS_UID}:${SIGNALS_UID}")
  if [[ ${5:-} == fresh ]]; then identity=(); fi
  docker rm -f "${name}" >/dev/null 2>&1 || true
  if ! docker run -d --name "${name}" --network "${net}" "${identity[@]}" \
      -p "${hp}:8081" \
      -e SIGNALS_API_TOKEN="${TOKEN}" -e SIGNALS_ENV=dev -e SIGNALS_ALLOW_INSECURE_PG_TLS=true \
      -e SIGNALS_LISTEN_ADDR=0.0.0.0:8081 -e PGPW=pw \
      -v "${work}/signals.yaml:/etc/signals/signals.yaml:ro" \
      -v "${vol}:/data" \
      -v "${exportdir}:/exports" \
      "${image}" >/tmp/g6-run.log 2>&1; then
    echo "G6: FAIL — ${name} (${image}) did not start:" >&2; sed 's/^/  docker-run: /' /tmp/g6-run.log >&2 || true; return 1
  fi
}
# db_capture_consistent CONTAINER DESTFILE — capture a TRANSACTIONALLY CONSISTENT copy
# of the live SQLite store (#966). The daemon runs SQLite in WAL mode, so a file-level
# copy of a CONCURRENTLY-written DB (even with -wal/-shm) can be torn by an interleaved
# checkpoint/write. Instead we GRACEFULLY SHUT DOWN the writer first (docker stop =
# SIGTERM), which closes SQLite cleanly and checkpoints the WAL into the main file,
# then copy the now-quiescent complete DB and verify PRAGMA integrity_check. This is
# also exactly the real upgrade's "stop the old instance before upgrading" step.
# Fails closed on a non-graceful stop (SIGKILL/137), a still-running writer, or a
# failed integrity_check. (The SQLite Online Backup API is the only higher-fidelity
# option but needs an in-container sqlite3 the minimal images do not ship; a graceful
# writer-quiesced capture is the simplest reliable equivalent and matches the scenario.)
db_capture_consistent() {
  local c="$1" dst="$2" ec ic
  docker stop --time 30 "${c}" >/dev/null 2>&1 || true
  [ "$(docker inspect -f '{{.State.Running}}' "${c}" 2>/dev/null)" = "false" ] \
    || { echo "G6: FAIL — ${c} did not stop within grace (still running; refusing a live, possibly-torn capture)" >&2; return 1; }
  ec="$(docker inspect -f '{{.State.ExitCode}}' "${c}" 2>/dev/null || echo '?')"
  [ "${ec}" = "0" ] \
    || { echo "G6: FAIL — ${c} did not shut down gracefully (exit=${ec}; 137=SIGKILL/forced) — a forced kill is not a writer-quiesced capture" >&2; docker logs --tail 40 "${c}" >&2 2>&1 || true; return 1; }
  rm -f "${dst}" "${dst}-wal" "${dst}-shm" 2>/dev/null || true
  docker cp "${c}:/data/signals.db" "${dst}" >/dev/null 2>&1 \
    || { echo "G6: FAIL — cannot copy ${c}:/data/signals.db after graceful stop" >&2; return 1; }
  # A clean close checkpoints the WAL (so -wal is normally absent); defensively fold
  # any residual sidecar, then the integrity_check is the hard gate.
  if docker cp "${c}:/data/signals.db-wal" "${dst}-wal" >/dev/null 2>&1; then
    docker cp "${c}:/data/signals.db-shm" "${dst}-shm" >/dev/null 2>&1 || true
    sqlite3 "${dst}" "PRAGMA wal_checkpoint(TRUNCATE);" >/dev/null 2>&1 || true
  fi
  ic="$(sqlite3 "${dst}" 'PRAGMA integrity_check;' 2>/dev/null | tail -1)"
  [ "${ic}" = "ok" ] \
    || { echo "G6: FAIL — captured DB from ${c} failed PRAGMA integrity_check (got '${ic}')" >&2; return 1; }
  rm -f "${dst}-wal" "${dst}-shm" 2>/dev/null || true
  return 0
}

# zipcount DIR — number of export ZIPs in DIR (exports are written by the container
# uid, so read with sudo like the rest of the fixture).
zipcount() { sudo find "$1" -maxdepth 1 -name '*.zip' -type f 2>/dev/null | wc -l | tr -d ' '; }

# wait_export_grew CONTAINER EXPORTDIR BASELINE — the daemon writes one export ZIP per
# collection cycle (export_on_collect). Wait until EXPORTDIR has MORE zips than
# BASELINE — i.e. the daemon actually collected — a liveness signal that does NOT read
# the live DB (no torn-copy risk). Fails if the container exits first.
wait_export_grew() {
  local c="$1" expdir="$2" base="$3"
  for _ in $(seq 1 45); do
    [ "$(zipcount "${expdir}")" -gt "${base}" ] 2>/dev/null && return 0
    [ "$(docker inspect -f '{{.State.Running}}' "${c}" 2>/dev/null)" = "true" ] \
      || { echo "G6: FAIL — ${c} exited before collecting (exit=$(docker inspect -f '{{.State.ExitCode}}' "${c}" 2>/dev/null))" >&2; docker logs --tail 40 "${c}" >&2 2>&1 || true; return 1; }
    sleep 2
  done
  echo "G6: FAIL — ${c} never produced an export (collection did not populate the volume)" >&2
  docker logs --tail 40 "${c}" >&2 2>&1 || true; return 1
}

upgrade_leg() { # label historical_image
  local label="$1" old="$2"
  local vol="g6vol-${label//./_}" oldc="g6-old-${label//./_}" newc="g6-new-${label//./_}"
  local pre="${work}/pre-${label}.db" post="${work}/post-${label}.db" post2="${work}/post2-${label}.db"
  VOLUMES="${VOLUMES} ${vol}"; containers="${containers} ${oldc} ${newc}"
  docker volume create "${vol}" >/dev/null

  # per-leg export dir (run_signals mounts the ${exportdir} global) so the export-zip
  # liveness signal is isolated per leg; writable by the container uid.
  exportdir="${work}/exp-${label}"; mkdir -p "${exportdir}"; sudo chown "${SIGNALS_UID}:${SIGNALS_UID}" "${exportdir}" 2>/dev/null || true

  echo "=== G6[${label}]: populate ${old} on a real named volume ==="
  run_signals "${oldc}" "${old}" 38101 "${vol}" || return 1
  api_ready "${oldc}" 38101 || { echo "G6[${label}]: FAIL — historical ${label} API never ready" >&2; docker logs --tail 40 "${oldc}" >&2 2>&1 || true; return 1; }
  wait_export_grew "${oldc}" "${exportdir}" 0 || return 1

  echo "=== G6[${label}]: GRACEFUL stop historical (writer-quiesced consistent capture) ==="
  db_capture_consistent "${oldc}" "${pre}" || return 1
  # populated-state gate: an empty-volume 'upgrade' is never a pass.
  { [ -n "$(g6_instance_id "${pre}")" ] && [ "$(g6_snapshot_count "${pre}")" -ge 1 ]; } \
    || { echo "G6[${label}]: FAIL — historical install not populated (instance_id/snapshots absent in the consistent pre-state)" >&2; return 1; }
  echo "G6[${label}]: pre-upgrade state — instance=$(g6_instance_id "${pre}") targets=$(g6_target_fp "${pre}" | tr '\n' ';') snapshots=$(g6_snapshot_count "${pre}")"

  echo "=== G6[${label}]: start candidate on the SAME volume ==="
  local prezips; prezips="$(zipcount "${exportdir}")"
  run_signals "${newc}" "${CANDIDATE_IMAGE_DIGEST}" 38102 "${vol}" || return 1
  api_ready "${newc}" 38102 || { echo "G6[${label}]: FAIL — candidate did not become ready after upgrade (migration/startup failure)" >&2; docker logs --tail 60 "${newc}" >&2 2>&1 || true; return 1; }
  curl -fsS -o /dev/null "http://127.0.0.1:38102/readyz" || { echo "G6[${label}]: FAIL — candidate /readyz not ready post-upgrade" >&2; return 1; }
  curl -fsS -o /dev/null -H "Authorization: Bearer ${TOKEN}" "http://127.0.0.1:38102/status" || { echo "G6[${label}]: FAIL — candidate authenticated API not reachable post-upgrade" >&2; return 1; }

  echo "G6[${label}]: candidate collects + exports post-upgrade (new snapshot on the migrated store)"
  curl -fsS -o /dev/null -X POST -H "Authorization: Bearer ${TOKEN}" "http://127.0.0.1:38102/collect/now" 2>/dev/null || true
  wait_export_grew "${newc}" "${exportdir}" "${prezips}" || { echo "G6[${label}]: FAIL — candidate produced no NEW export after upgrade (collection broken post-migration)" >&2; return 1; }

  echo "=== G6[${label}]: GRACEFUL stop candidate (consistent post-upgrade capture) ==="
  db_capture_consistent "${newc}" "${post}" || return 1
  assert_migrated   "${label}" "${post}" || return 1
  assert_preserved  "${label}" "${pre}" "${post}" || return 1
  [ "$(g6_snapshot_count "${post}")" -gt "$(g6_snapshot_count "${pre}")" ] \
    || { echo "G6[${label}]: FAIL — candidate recorded no new snapshot post-upgrade (post=$(g6_snapshot_count "${post}") <= pre=$(g6_snapshot_count "${pre}"))" >&2; return 1; }

  echo "G6[${label}]: restart candidate on the SAME volume — migration idempotent, no state loss"
  docker start "${newc}" >/dev/null 2>&1 || { echo "G6[${label}]: FAIL — candidate did not restart on the same volume" >&2; return 1; }
  api_ready "${newc}" 38102 || { echo "G6[${label}]: FAIL — candidate not ready after restart on the same volume" >&2; docker logs --tail 40 "${newc}" >&2 2>&1 || true; return 1; }
  db_capture_consistent "${newc}" "${post2}" || return 1
  assert_idempotent "${label}" "${post}" "${post2}" || return 1
  assert_preserved  "${label}" "${pre}" "${post2}" || return 1
  docker rm -f "${oldc}" "${newc}" >/dev/null 2>&1 || true
  echo "G6[${label}]: PASS — ${old} -> candidate: migrated, state preserved, collect+export work, restart idempotent (consistent captures via graceful shutdown)"
}

echo "###### G6 DOCKER named-volume populated-upgrade acceptance vs ${CANDIDATE_IMAGE_DIGEST} ######"
while IFS='|' read -r label old; do
  [ -n "${label}" ] || continue
  upgrade_leg "${label}" "${old}" || { echo "G6: FATAL — ${label} -> candidate upgrade failed" >&2; exit 1; }
done <<EOF
${G6_HISTORICAL}
EOF

# Clean candidate install leg: fresh volume -> startup, migrate, collect, export, restart.
echo "=== G6[clean]: clean candidate install on a fresh volume ==="
clean_vol="g6vol-clean"; VOLUMES="${VOLUMES} ${clean_vol}"; containers="${containers} g6-clean"
fresh_uid="$(bash "$here/candidate-runtime.sh" uid)"
exportdir="${work}/exp-clean"
sudo install -d -m 0700 -o "$fresh_uid" -g "$fresh_uid" "$exportdir"
docker volume create "${clean_vol}" >/dev/null
run_signals g6-clean "${CANDIDATE_IMAGE_DIGEST}" 38103 "${clean_vol}" fresh || exit 1
api_ready g6-clean 38103 || { echo "G6[clean]: FAIL — clean candidate not ready" >&2; docker logs --tail 60 g6-clean >&2 2>&1 || true; exit 1; }
curl -fsS -o /dev/null "http://127.0.0.1:38103/readyz" || { echo "G6[clean]: FAIL — clean /readyz" >&2; exit 1; }
wait_export_grew g6-clean "${exportdir}" 0 || exit 1
db_capture_consistent g6-clean "${work}/clean.db" || exit 1          # graceful stop + integrity_check
assert_migrated clean "${work}/clean.db" || exit 1
docker start g6-clean >/dev/null 2>&1 || { echo "G6[clean]: FAIL — clean restart did not start" >&2; exit 1; }
api_ready g6-clean 38103 || { echo "G6[clean]: FAIL — clean restart not ready" >&2; exit 1; }
db_capture_consistent g6-clean "${work}/clean2.db" || exit 1
assert_idempotent clean "${work}/clean.db" "${work}/clean2.db" || exit 1
echo "G6[clean]: PASS — clean candidate install: migrate + collect + export + idempotent restart"

# Digest-bound real-execution evidence (#944 pattern), for the aggregate/audit.
python3 "${here}/emit-provision-evidence.py" \
  --out "${GATE_DIAG_DIR:-$(pwd)/gate-diagnostics}/g6-upgrade/g6-upgrade-evidence.json" \
  --digest "${CANDIDATE_IMAGE_DIGEST}" --gate G6.upgrade.docker-volume \
  --assertions migrated,instance_identity_preserved,targets_preserved,credential_refs_preserved,collection_history_preserved,snapshot_metadata_preserved,collect_after_upgrade,export_after_upgrade,restart_idempotent,clean_install \
  --targets "1.9.0,beta.1,beta.2,beta.3,clean" \
  --observed "variant=docker-named-volume,not_claimed=kubernetes-pvc"

echo "G6: PASS — populated DOCKER named-volume upgrade from 1.9.0/beta.1/beta.2/beta.3 + clean install, all preserved against ${CANDIDATE_IMAGE_DIGEST}. (Kubernetes PVC upgrade is a DISTINCT acceptance; NOT claimed here.)"
