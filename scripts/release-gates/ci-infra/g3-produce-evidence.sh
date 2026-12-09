#!/usr/bin/env bash
#
# G3 evidence PRODUCER (#904/#903) — owner-side CI execution harness.
#
# For every REQUIRED (engine,version) leg the reviewer's g3_db_matrix.sh checks,
# this stands up a REAL server of that exact version, creates a least-privilege
# monitoring role, runs the EXACT candidate image (CANDIDATE_IMAGE_DIGEST) as the
# collector against it, performs one collect + one export, and writes the
# reviewer's evidence record to G3_EVIDENCE_DIR/<engine>-<label>.json with ACTUAL
# fields (server version queried from the live server; collector status + manifest
# parsed from the produced export). There is NO scaffold, NO commented-out
# execution, NO fabricated evidence: a leg that cannot bring its server up, cannot
# authenticate the candidate, or does not produce a valid export writes NO record
# and fails the run (the reviewer then marks it MISSING). Every mandatory leg —
# including the replicated ClickHouse cluster — is FATAL (no `|| true`).
#
# Division (INFRA-INTERFACE.md): this harness owns EXECUTION against the exact
# digest + evidence production; the reviewer's g3_db_matrix.sh owns the verdict.
#
# Env: CANDIDATE_IMAGE_DIGEST (required, pinned @sha256), G3_EVIDENCE_DIR (required).
#      SINGLESTORE_IMAGE optional override for the pinned SingleStore dev image.
# Requires: docker (+ docker compose for the replicated leg). Runs in CI, not
# locally (the full fleet cannot run on a developer laptop). Exit 0 = an evidence
# record was produced for every required leg; non-zero = a leg could not execute.

set -euo pipefail

: "${CANDIDATE_IMAGE_DIGEST:?G3 producer requires CANDIDATE_IMAGE_DIGEST}"
here="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "${here}/../../.." && pwd)"
bash "${here}/../validate-digest.sh" "${CANDIDATE_IMAGE_DIGEST}" image
: "${G3_EVIDENCE_DIR:?G3 producer requires G3_EVIDENCE_DIR}"
mkdir -p "${G3_EVIDENCE_DIR}"

TOKEN="g3-producer-local-only-token-abcdefghijklmnop"
SINGLESTORE_IMAGE="${SINGLESTORE_IMAGE:-ghcr.io/singlestore-labs/singlestoredb-dev:latest}"

# Required matrix — MUST stay in sync with the reviewer's g3_db_matrix.sh REQUIRED
# list and acceptance-contract.md G3. Each entry: engine|version-label|db-image|port.
# version-label is the reviewer's evidence key (<engine>-<label>.json). The
# replicated ClickHouse leg is handled separately (real keeper+ch1+ch2 cluster).
MATRIX=(
  "postgresql|14|postgres:14|5432"
  "postgresql|15|postgres:15|5432"
  "postgresql|16|postgres:16|5432"
  "postgresql|17|postgres:17|5432"
  "postgresql|18|postgres:18|5432"
  "postgresql|19|postgres:19|5432"
  "timescaledb|2.x-pg15|timescale/timescaledb:2.27.2-pg15|5432"
  "timescaledb|2.x-pg16|timescale/timescaledb:2.27.2-pg16|5432"
  "timescaledb|2.x-pg17|timescale/timescaledb:2.27.2-pg17|5432"
  "mysql|8.0|mysql:8.0|3306"
  "mysql|8.4|mysql:8.4|3306"
  "mysql|9.7|mysql:9.7|3306"
  "mysql|26.10|mysql:26.10|3306"
  "mariadb|10.6|mariadb:10.6|3306"
  "mariadb|10.11|mariadb:10.11|3306"
  "mariadb|11.4|mariadb:11.4|3306"
  "mariadb|11.8|mariadb:11.8|3306"
  "mariadb|12.3|mariadb:12.3|3306"
  "mariadb|13.1|mariadb:13.1|3306"
  "clickhouse|24.8|clickhouse/clickhouse-server:24.8|9000"
  "singlestore|9.1|${SINGLESTORE_IMAGE}|3306"
)

# wire_family maps a leg engine to its connection protocol family (role/version
# bring-up differs by protocol, not by product).
wire_family() {
  case "$1" in
    postgresql|timescaledb) echo pg ;;
    mysql|mariadb|singlestore) echo mysql ;;
    clickhouse|clickhouse-replicated) echo ch ;;
    *) echo "unknown engine $1" >&2; return 1 ;;
  esac
}

# config_engine maps a leg engine to the `engine:` the candidate target uses
# (TimescaleDB speaks the PostgreSQL protocol; replicated ClickHouse is clickhouse).
config_engine() {
  case "$1" in
    timescaledb) echo postgresql ;;
    clickhouse-replicated) echo clickhouse ;;
    *) echo "$1" ;;
  esac
}

# write_evidence_record parses the produced export (unzipped into $1/export) and
# the directly-queried server version ($3), and writes the reviewer's JSON ($4).
# no_foreign_engine is checked against the config engine ($5). Fails (returns 1)
# if the required export files are absent — never fabricates.
write_evidence_record() {
  local work="$1" cfg_engine="$2" server_version="$3" rec="$4"
  local meta="${work}/export/metadata.json" cs="${work}/export/collector_status.json"
  local manifest="${work}/export/manifest.json"
  if [ ! -f "${meta}" ] || [ ! -f "${cs}" ]; then
    echo "G3 producer: candidate produced no metadata.json/collector_status.json; no evidence record (reviewer => MISSING)" >&2
    return 1
  fi
  if [ -z "${server_version}" ]; then
    echo "G3 producer: server version could not be queried from the live server; no evidence record" >&2
    return 1
  fi
  G3_META="${meta}" G3_CS="${cs}" G3_MANIFEST="${manifest}" G3_ENGINE="${cfg_engine}" \
  G3_SERVER_VERSION="${server_version}" G3_DIGEST="${CANDIDATE_IMAGE_DIGEST}" \
  python3 - "${rec}" <<'PY'
import os, json, sys
meta = json.load(open(os.environ["G3_META"]))
cs = json.load(open(os.environ["G3_CS"]))
rows = cs if isinstance(cs, list) else cs.get("collectors", [])
cfg_engine = os.environ["G3_ENGINE"]
succ = sum(1 for r in rows if r.get("status") == "success")
failed = sum(1 for r in rows if r.get("status") == "failed")
skipped = sum(1 for r in rows if r.get("status") == "skipped")
reasons = sorted({r.get("reason", "") for r in rows if r.get("status") == "skipped" and r.get("reason")})
# A collector row's engine must match the configured engine family; a legacy/empty
# value normalizes to postgresql (same rule as metadata.json's engine identity).
def row_engine(r):
    return (r.get("engine") or "postgresql")
no_foreign = all(row_engine(r) == cfg_engine for r in rows)
rec = {
    "image_digest": os.environ["G3_DIGEST"],
    "engine": cfg_engine,
    "server_version": os.environ["G3_SERVER_VERSION"].strip(),
    "collectors_expected": len(rows),
    "collectors_success": succ,
    "collectors_failed": failed,
    "collectors_skipped": skipped,
    "skipped_reasons": reasons,
    "snapshot": {
        "snapshot_count": meta.get("snapshot_count", 1),
        "manifest_ok": os.path.exists(os.environ["G3_MANIFEST"]),
        "all_collectors_status_success": failed == 0 and succ > 0,
        "no_foreign_engine": no_foreign,
    },
}
json.dump(rec, open(sys.argv[1], "w"), indent=2)
print("wrote", sys.argv[1], "server_version=" + rec["server_version"])
PY
}

# run_candidate_collect runs the candidate daemon on $net against the one-target
# config in $work/signals.yaml, triggers one collect, waits for the export ZIP,
# and unzips the evidence files into $work/export. Returns non-zero on any failure.
run_candidate_collect() {
  local work="$1" net="$2" pw="$3"
  local sig="g3sig-$$" exportdir="${work}/export-zips"
  mkdir -p "${exportdir}" "${work}/data" "${work}/export"
  chmod 0777 "${exportdir}" "${work}/data" 2>/dev/null || true
  docker rm -f "${sig}" >/dev/null 2>&1 || true
  docker run -d --name "${sig}" --network "${net}" \
    -e SIGNALS_API_TOKEN="${TOKEN}" -e SIGNALS_ENV=dev \
    -e SIGNALS_ALLOW_INSECURE_PG_TLS=true -e SIGNALS_LISTEN_ADDR=0.0.0.0:8081 \
    -e SIGNALS_TARGET_PW="${pw}" \
    -v "${work}/signals.yaml:/etc/signals/signals.yaml:ro" \
    -v "${exportdir}:/exports" \
    -v "${work}/data:/data" \
    "${CANDIDATE_IMAGE_DIGEST}" >/dev/null || return 1
  # readiness + admin over the container network (sidecar signalsctl).
  local ok=""
  for _ in $(seq 1 30); do
    if docker run --rm --network "${net}" "${CANDIDATE_IMAGE_DIGEST}" \
         signalsctl --api-addr "http://${sig}:8081" --api-token "${TOKEN}" status >/dev/null 2>&1; then
      ok=1; break
    fi
    sleep 2
  done
  [ -n "${ok}" ] || { echo "G3 producer: candidate daemon not reachable" >&2; docker logs "${sig}" 2>&1 | tail -20 >&2; docker rm -f "${sig}" >/dev/null 2>&1 || true; return 1; }
  docker run --rm --network "${net}" "${CANDIDATE_IMAGE_DIGEST}" \
    signalsctl --api-addr "http://${sig}:8081" --api-token "${TOKEN}" collect >/dev/null 2>&1 || true
  local zip=""
  for _ in $(seq 1 30); do
    zip="$(find "${exportdir}" -name '*.zip' 2>/dev/null | head -1)"
    [ -n "${zip}" ] && break
    sleep 2
  done
  docker logs "${sig}" >"${work}/daemon.log" 2>&1 || true
  docker rm -f "${sig}" >/dev/null 2>&1 || true
  [ -n "${zip}" ] || { echo "G3 producer: candidate produced no export ZIP" >&2; return 1; }
  ( cd "${work}/export" && unzip -o "${zip}" metadata.json collector_status.json manifest.json >/dev/null 2>&1 ) || true
}

# produce_leg stands up one single-node server, creates the role, runs the
# candidate, and writes evidence. Returns non-zero (fatal) on any failure.
produce_leg() {
  local engine="$1" label="$2" image="$3" port="$4"
  local rec="${G3_EVIDENCE_DIR}/${engine}-${label}.json"
  local work net db fam cfg_engine pw="pw" server_version=""
  work="$(mktemp -d)"
  net="g3-${engine}-${label//[.\/]/_}"
  db="g3db-$$"
  fam="$(wire_family "${engine}")"
  cfg_engine="$(config_engine "${engine}")"
  # shellcheck disable=SC2064
  trap "docker rm -f '${db}' 'g3sig-$$' >/dev/null 2>&1 || true; docker network rm '${net}' >/dev/null 2>&1 || true; rm -rf '${work}' || true" RETURN

  docker network create "${net}" >/dev/null 2>&1 || true

  case "${fam}" in
    pg)
      docker run -d --name "${db}" --network "${net}" -e POSTGRES_PASSWORD="${pw}" "${image}" >/dev/null || return 1
      local ready=""
      for _ in $(seq 1 45); do docker exec "${db}" pg_isready -U postgres >/dev/null 2>&1 && { ready=1; break; }; sleep 2; done
      [ -n "${ready}" ] || { echo "G3 producer: ${engine} ${label} not ready" >&2; return 1; }
      if [ "${engine}" = timescaledb ]; then
        docker exec "${db}" psql -U postgres -d postgres -c "CREATE EXTENSION IF NOT EXISTS timescaledb;" >/dev/null 2>&1 || true
      fi
      docker exec "${db}" psql -U postgres -c "CREATE ROLE signals_ro LOGIN PASSWORD '${pw}'; GRANT pg_monitor TO signals_ro;" >/dev/null 2>&1 || true
      server_version="$(docker exec "${db}" psql -U postgres -tAc "SHOW server_version" 2>/dev/null | tr -d '[:space:]')"
      ;;
    mysql)
      if [ "${engine}" = singlestore ]; then
        docker run -d --name "${db}" --network "${net}" -e ROOT_PASSWORD="${pw}" "${image}" >/dev/null || return 1
      elif [ "${engine}" = mariadb ]; then
        docker run -d --name "${db}" --network "${net}" -e MARIADB_ROOT_PASSWORD="${pw}" -e MYSQL_ROOT_PASSWORD="${pw}" -e MYSQL_DATABASE=app "${image}" >/dev/null || return 1
      else
        docker run -d --name "${db}" --network "${net}" -e MYSQL_ROOT_PASSWORD="${pw}" -e MYSQL_DATABASE=app "${image}" >/dev/null || return 1
      fi
      local ready=""
      # SingleStore dev image is multi-GB and slow to boot; give it longer.
      local tries=60; [ "${engine}" = singlestore ] && tries=150
      for _ in $(seq 1 "${tries}"); do
        if docker exec "${db}" sh -c "mariadb-admin ping -uroot -p'${pw}' 2>/dev/null || mysqladmin ping -uroot -p'${pw}' 2>/dev/null" >/dev/null 2>&1; then ready=1; break; fi
        sleep 2
      done
      [ -n "${ready}" ] || { echo "G3 producer: ${engine} ${label} not ready" >&2; return 1; }
      docker exec "${db}" sh -c "mysql -uroot -p'${pw}' -e \"CREATE USER IF NOT EXISTS 'signals_ro'@'%' IDENTIFIED BY '${pw}'; GRANT PROCESS, SELECT ON *.* TO 'signals_ro'@'%';\" 2>/dev/null || mariadb -uroot -p'${pw}' -e \"CREATE USER IF NOT EXISTS 'signals_ro'@'%' IDENTIFIED BY '${pw}'; GRANT PROCESS, SELECT ON *.* TO 'signals_ro'@'%';\"" >/dev/null 2>&1 || true
      server_version="$(docker exec "${db}" sh -c "mysql -uroot -p'${pw}' -N -e 'SELECT VERSION()' 2>/dev/null || mariadb -uroot -p'${pw}' -N -e 'SELECT VERSION()' 2>/dev/null" | head -1 | tr -d '[:space:]')"
      ;;
    ch)
      docker run -d --name "${db}" --network "${net}" \
        -e CLICKHOUSE_USER=signals_ro -e CLICKHOUSE_PASSWORD="${pw}" \
        -e CLICKHOUSE_DEFAULT_ACCESS_MANAGEMENT=1 "${image}" >/dev/null || return 1
      local ready=""
      for _ in $(seq 1 45); do docker exec "${db}" clickhouse-client --user signals_ro --password "${pw}" --query "SELECT 1" >/dev/null 2>&1 && { ready=1; break; }; sleep 2; done
      [ -n "${ready}" ] || { echo "G3 producer: ${engine} ${label} not ready" >&2; return 1; }
      server_version="$(docker exec "${db}" clickhouse-client --user signals_ro --password "${pw}" --query "SELECT version()" 2>/dev/null | tr -d '[:space:]')"
      ;;
  esac

  local dbname=postgres
  [ "${fam}" = mysql ] && dbname=app
  [ "${fam}" = ch ] && dbname=default
  cat > "${work}/signals.yaml" <<YAML
signals:
  poll_interval: 30s
  export_on_collect: true
  export_dest: /exports
targets:
  - name: g3-target
    engine: ${cfg_engine}
    host: ${db}
    port: ${port}
    dbname: ${dbname}
    user: signals_ro
    sslmode: disable
    password_env: SIGNALS_TARGET_PW
    enabled: true
database:
  path: /data/signals.db
YAML

  run_candidate_collect "${work}" "${net}" "${pw}" || return 1
  write_evidence_record "${work}" "${cfg_engine}" "${server_version}" "${rec}" || return 1
}

# produce_replicated_clickhouse stands up the REAL replicated cluster (keeper +
# ch1 + ch2 with a ReplicatedMergeTree, via clickhouse-cluster-fixture.sh), runs
# the candidate against ch1, and writes evidence keyed clickhouse-replicated.
# FATAL: a single-node substitute is never accepted for this leg.
produce_replicated_clickhouse() {
  local label="24.8"
  local rec="${G3_EVIDENCE_DIR}/clickhouse-replicated-${label}.json"
  local work; work="$(mktemp -d)"
  local prefix="g3-ch-cluster"
  export CH_CLUSTER_PREFIX="${prefix}"
  # shellcheck disable=SC2064
  trap "bash '${repo_root}/scripts/clickhouse-cluster-fixture.sh' down >/dev/null 2>&1 || true; docker rm -f 'g3sig-$$' >/dev/null 2>&1 || true; rm -rf '${work}' || true" RETURN

  bash "${repo_root}/scripts/clickhouse-cluster-fixture.sh" up || { echo "G3 producer: replicated ClickHouse cluster failed to start" >&2; return 1; }
  bash "${repo_root}/scripts/clickhouse-cluster-fixture.sh" verify || { echo "G3 producer: replicated ClickHouse did not reach 2 replicas + ReplicatedMergeTree" >&2; return 1; }

  # The compose project network the keeper+ch1+ch2 share; attach the candidate to it.
  local net; net="$(docker inspect -f '{{range $k,$v := .NetworkSettings.Networks}}{{$k}}{{end}}' "${prefix}-ch1" 2>/dev/null | head -1)"
  [ -n "${net}" ] || { echo "G3 producer: could not resolve the replicated cluster network" >&2; return 1; }
  local server_version; server_version="$(docker exec "${prefix}-ch1" clickhouse-client --query "SELECT version()" 2>/dev/null | tr -d '[:space:]')"

  # init-cluster.sql seeds a read-only user signals_ro; collect from ch1.
  cat > "${work}/signals.yaml" <<YAML
signals:
  poll_interval: 30s
  export_on_collect: true
  export_dest: /exports
targets:
  - name: g3-ch-repl
    engine: clickhouse
    host: ${prefix}-ch1
    port: 9000
    dbname: default
    user: signals_ro
    sslmode: disable
    password_env: SIGNALS_TARGET_PW
    enabled: true
database:
  path: /data/signals.db
YAML
  run_candidate_collect "${work}" "${net}" "${SS_RO_PASSWORD:-signals_ro_pw}" || return 1
  write_evidence_record "${work}" "clickhouse" "${server_version}" "${rec}" || return 1
}

fail=0
for row in "${MATRIX[@]}"; do
  IFS='|' read -r engine label image port <<<"${row}"
  echo "=== G3 producer: ${engine} ${label} (${image}) against candidate ${CANDIDATE_IMAGE_DIGEST} ==="
  produce_leg "${engine}" "${label}" "${image}" "${port}" || { echo "G3 producer: FATAL — ${engine} ${label} could not be qualified" >&2; fail=1; }
done

echo "=== G3 producer: clickhouse-replicated 24.8 (real keeper+ch1+ch2 cluster) ==="
produce_replicated_clickhouse || { echo "G3 producer: FATAL — replicated ClickHouse could not be qualified" >&2; fail=1; }

[ "${fail}" = 0 ] || { echo "G3 producer: one or more required legs could not execute against the candidate" >&2; exit 1; }
echo "G3 producer: evidence written to ${G3_EVIDENCE_DIR} for all required legs (incl. replicated ClickHouse)"
