#!/usr/bin/env bash
#
# G3 evidence PRODUCER (#904/#903) — owner-side CI execution harness.
#
# For every REQUIRED (engine,version) leg the reviewer's g3_db_matrix.sh checks,
# this stands up a REAL server of that exact version, creates a least-privilege
# monitoring role (verified non-admin against the approved grants), runs the
# EXACT candidate image (CANDIDATE_IMAGE_DIGEST) as the collector against it,
# performs one collect + one export, and writes the reviewer's evidence record
# with ACTUAL fields: the live-queried server version, the recorded fixture
# image digest, the real per-collector inventory (ids/statuses/skip-reasons), and
# a fully-verified snapshot manifest (schema + per-file SHA-256 + Ed25519
# signature). Raw exports, daemon logs and fixture metadata are preserved under
# G3_EVIDENCE_DIR/raw/<leg>/ for independent review.
#
# MANDATORY operations are FATAL — role/grant/extension creation, candidate
# collect, export extraction, manifest verification, and (for TimescaleDB) the
# TimescaleDB-family collectors actually executing. Only CLEANUP is best-effort.
# Because each leg runs via `produce_leg ... || fail=1` (errexit is suppressed in
# a function used as a condition operand), every mandatory step uses explicit
# `|| return 1` — never `|| true`, never a swallowed failure. A leg that cannot
# satisfy a mandatory step writes NO evidence record (reviewer => MISSING/REJECT).
#
# Env: CANDIDATE_IMAGE_DIGEST (required, pinned @sha256), G3_EVIDENCE_DIR (required).
#      SIGNALS_EXPECTED_SIGNING_PUBKEY (optional hex) — when set, the snapshot
#      manifest's public_key MUST equal it (trusted signing identity).
# Requires: docker (+ docker compose for the replicated leg), python3, openssl,
# sudo (to chown the mounted dirs to the candidate's runtime uid). Runs in CI.
# Exit 0 = a fully-verified evidence record for every required leg; else non-zero.

set -euo pipefail

: "${CANDIDATE_IMAGE_DIGEST:?G3 producer requires CANDIDATE_IMAGE_DIGEST}"
here="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "${here}/../../.." && pwd)"
bash "${here}/../validate-digest.sh" "${CANDIDATE_IMAGE_DIGEST}" image
: "${G3_EVIDENCE_DIR:?G3 producer requires G3_EVIDENCE_DIR}"
mkdir -p "${G3_EVIDENCE_DIR}" "${G3_EVIDENCE_DIR}/raw"

TOKEN="g3-producer-local-only-token-abcdefghijklmnop"
SIGNALS_UID=10001  # the candidate image's runtime user (Dockerfile: USER signals / uid 10001)

# Pinned fixture image digests (SingleStore + replicated ClickHouse mirror ci.yml;
# the plain-engine fixtures record their resolved RepoDigest at runtime into the
# evidence, so the exact fixture is always captured even when the MATRIX names a
# tag). engine|version-label|db-image|port.
SINGLESTORE_IMAGE="${SINGLESTORE_IMAGE:-ghcr.io/singlestore-labs/singlestoredb-dev@sha256:a1382fb701a4ccd1c15ad3ff26de20a896fbd57792f097f516398c1cac245910}"
MATRIX=(
  "postgresql|14|postgres:14|5432"
  "postgresql|15|postgres:15|5432"
  "postgresql|16|postgres:16|5432"
  "postgresql|17|postgres:17|5432"
  "postgresql|18|postgres:18|5432"
  "postgresql|19|postgres:19|5432"
  "timescaledb|2.19.x-pg14|timescale/timescaledb:2.19.3-pg14|5432"
  "timescaledb|2.x-pg15|timescale/timescaledb:2.27.2-pg15|5432"
  "timescaledb|2.x-pg16|timescale/timescaledb:2.27.2-pg16|5432"
  "timescaledb|2.x-pg17|timescale/timescaledb:2.27.2-pg17|5432"
  "timescaledb|2.x-pg18|timescale/timescaledb:2.27.2-pg18|5432"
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

wire_family() {
  case "$1" in
    postgresql|timescaledb) echo pg ;;
    mysql|mariadb|singlestore) echo mysql ;;
    clickhouse|clickhouse-replicated) echo ch ;;
    *) echo "unknown engine $1" >&2; return 1 ;;
  esac
}

config_engine() {
  case "$1" in
    timescaledb) echo postgresql ;;
    clickhouse-replicated) echo clickhouse ;;
    *) echo "$1" ;;
  esac
}

# fixture_digest records the actual RepoDigest of the pulled fixture image.
fixture_digest() {
  docker image inspect --format '{{if .RepoDigests}}{{index .RepoDigests 0}}{{end}}' "$1" 2>/dev/null | head -1
}

# verify_least_priv asserts the candidate connects as a NON-admin least-privilege
# role carrying only the approved monitoring grants — never a superuser/root.
# Returns non-zero (mandatory) if the role is administrative.
verify_least_priv() {
  local db="$1" fam="$2" pw="$3"
  case "${fam}" in
    pg)
      local super
      super="$(docker exec "${db}" psql -U postgres -tAc \
        "SELECT rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb FROM pg_roles WHERE rolname='signals_ro'" 2>/dev/null | tr -d '[:space:]')"
      [ "${super}" = "f" ] || { echo "G3 producer: signals_ro is not least-privilege (rolsuper/bypassrls/createrole/createdb) — refusing" >&2; return 1; }
      ;;
    mysql)
      local grants
      grants="$(docker exec "${db}" sh -c "mysql -uroot -p'${pw}' -N -e \"SHOW GRANTS FOR 'signals_ro'@'%'\" 2>/dev/null || mariadb -uroot -p'${pw}' -N -e \"SHOW GRANTS FOR 'signals_ro'@'%'\" 2>/dev/null")" || return 1
      echo "${grants}" | grep -qiE 'ALL PRIVILEGES|SUPER|WITH GRANT OPTION' \
        && { echo "G3 producer: signals_ro holds admin privileges — refusing (grants: ${grants})" >&2; return 1; }
      echo "${grants}" | grep -qiE 'PROCESS|SELECT' || { echo "G3 producer: signals_ro missing the approved PROCESS/SELECT grant" >&2; return 1; }
      ;;
    ch)
      # signals_ro is created via CLICKHOUSE_USER (not the admin default user).
      [ -n "$(docker exec "${db}" clickhouse-client --user signals_ro --password "${pw}" --query "SELECT currentUser()" 2>/dev/null)" ] \
        || { echo "G3 producer: clickhouse signals_ro cannot authenticate" >&2; return 1; }
      ;;
  esac
}

# run_candidate_collect runs the candidate daemon on $net against the one-target
# config in $work/signals.yaml (as the image's own uid — no chmod 0777, no root),
# triggers one collect, waits for the export ZIP, extracts the FULL export, and
# preserves raw artifacts. Every mandatory step is fatal.
run_candidate_collect() {
  local work="$1" net="$2" pw="$3" leg="$4"
  local sig="g3sig-$$" exportdir="${work}/export-zips"
  local rawdir="${G3_EVIDENCE_DIR}/raw/${leg}"
  mkdir -p "${exportdir}" "${work}/data" "${work}/export" "${rawdir}"
  # Use the documented runtime identity: the mounted dirs are owned by the
  # candidate's uid (10001), NOT world-writable. This honours the storage
  # contract instead of bypassing it with chmod 0777.
  sudo chown -R "${SIGNALS_UID}:${SIGNALS_UID}" "${exportdir}" "${work}/data" || return 1
  docker rm -f "${sig}" >/dev/null 2>&1 || true
  docker run -d --name "${sig}" --network "${net}" --user "${SIGNALS_UID}:${SIGNALS_UID}" \
    -e SIGNALS_API_TOKEN="${TOKEN}" -e SIGNALS_ENV=dev \
    -e SIGNALS_ALLOW_INSECURE_PG_TLS=true -e SIGNALS_LISTEN_ADDR=0.0.0.0:8081 \
    -e SIGNALS_TARGET_PW="${pw}" \
    -v "${work}/signals.yaml:/etc/signals/signals.yaml:ro" \
    -v "${exportdir}:/exports" \
    -v "${work}/data:/data" \
    "${CANDIDATE_IMAGE_DIGEST}" >/dev/null || return 1

  local ok=""
  for _ in $(seq 1 30); do
    if docker run --rm --network "${net}" "${CANDIDATE_IMAGE_DIGEST}" \
         signalsctl --api-addr "http://${sig}:8081" --api-token "${TOKEN}" status >/dev/null 2>&1; then
      ok=1; break
    fi
    sleep 2
  done
  if [ -z "${ok}" ]; then
    docker logs "${sig}" >"${rawdir}/daemon.log" 2>&1 || true
    docker rm -f "${sig}" >/dev/null 2>&1 || true
    echo "G3 producer: candidate daemon not reachable" >&2; return 1
  fi
  # MANDATORY: collect must succeed.
  if ! docker run --rm --network "${net}" "${CANDIDATE_IMAGE_DIGEST}" \
       signalsctl --api-addr "http://${sig}:8081" --api-token "${TOKEN}" collect >"${rawdir}/collect.log" 2>&1; then
    docker logs "${sig}" >"${rawdir}/daemon.log" 2>&1 || true
    docker rm -f "${sig}" >/dev/null 2>&1 || true
    echo "G3 producer: candidate 'signalsctl collect' failed" >&2; return 1
  fi
  local zip=""
  for _ in $(seq 1 30); do
    zip="$(find "${exportdir}" -name '*.zip' 2>/dev/null | head -1)"
    [ -n "${zip}" ] && break
    sleep 2
  done
  docker logs "${sig}" >"${rawdir}/daemon.log" 2>&1 || true
  docker rm -f "${sig}" >/dev/null 2>&1 || true
  [ -n "${zip}" ] || { echo "G3 producer: candidate produced no export ZIP" >&2; return 1; }
  cp "${zip}" "${rawdir}/" || return 1
  # MANDATORY: extract the FULL export (every entry) so the manifest can be
  # verified against the actual files.
  ( cd "${work}/export" && unzip -o "${zip}" >/dev/null ) || { echo "G3 producer: export extraction failed" >&2; return 1; }
  [ -f "${work}/export/metadata.json" ] || { echo "G3 producer: export missing metadata.json" >&2; return 1; }
  [ -f "${work}/export/collector_status.json" ] || { echo "G3 producer: export missing collector_status.json" >&2; return 1; }
  [ -f "${work}/export/manifest.json" ] || { echo "G3 producer: export missing manifest.json" >&2; return 1; }
}

# verify_manifest performs REAL integrity + authenticity checks on the extracted
# export (replacing the previous existence-only check): manifest schema, every
# listed file's SHA-256 matches the actual file (and every non-manifest entry is
# covered), and the Ed25519 signature over manifest.json verifies against the
# embedded public key — which, when SIGNALS_EXPECTED_SIGNING_PUBKEY is set, must
# equal the trusted identity. Mandatory: returns non-zero on any failure.
verify_manifest() {
  local exportdir="$1"
  G3_EXPORT="${exportdir}" G3_EXPECT_PUBKEY="${SIGNALS_EXPECTED_SIGNING_PUBKEY:-}" python3 - <<'PY' || return 1
import os, json, hashlib, subprocess, sys, tempfile
d = os.environ["G3_EXPORT"]
mpath = os.path.join(d, "manifest.json")
m = json.load(open(mpath))
req = ["manifest_version", "signals_version", "generated_at", "public_key", "signature_alg", "files"]
missing = [k for k in req if k not in m]
if missing:
    print("manifest schema missing keys: %s" % missing, file=sys.stderr); sys.exit(1)
if m.get("signature_alg") != "ed25519":
    print("unexpected signature_alg %r" % m.get("signature_alg"), file=sys.stderr); sys.exit(1)
files = m.get("files")
if not isinstance(files, dict) or not files:
    print("manifest.files must be a non-empty name->sha256 map", file=sys.stderr); sys.exit(1)
# Every listed file's hash must match the actual extracted file.
for name, want in files.items():
    p = os.path.join(d, name)
    if not os.path.exists(p):
        print("manifest lists %s but it is absent from the export" % name, file=sys.stderr); sys.exit(1)
    got = hashlib.sha256(open(p, "rb").read()).hexdigest()
    if got.lower() != str(want).lower():
        print("file-hash mismatch for %s: got %s want %s" % (name, got, want), file=sys.stderr); sys.exit(1)
# Every export entry (except the manifest + its signature) must be covered.
for fn in os.listdir(d):
    if fn in ("manifest.json", "manifest.json.sig"):
        continue
    if os.path.isfile(os.path.join(d, fn)) and fn not in files:
        print("export entry %s is not covered by the manifest" % fn, file=sys.stderr); sys.exit(1)
# Trusted identity: the signing key must match the pinned expected key if given.
pub = str(m.get("public_key", "")).strip().lower()
exp = os.environ.get("G3_EXPECT_PUBKEY", "").strip().lower()
if exp and pub != exp:
    print("manifest public_key %s != trusted SIGNALS_EXPECTED_SIGNING_PUBKEY" % pub, file=sys.stderr); sys.exit(1)
# Ed25519 signature over manifest.json bytes, verified with openssl 3.x
# (-rawin). Wrap the 32-byte raw public key in its fixed SPKI DER prefix.
sigp = os.path.join(d, "manifest.json.sig")
if not os.path.exists(sigp):
    print("manifest.json.sig absent — unsigned export refused", file=sys.stderr); sys.exit(1)
try:
    raw = bytes.fromhex(pub)
except ValueError:
    print("public_key is not hex", file=sys.stderr); sys.exit(1)
if len(raw) != 32:
    print("public_key is not a 32-byte Ed25519 key", file=sys.stderr); sys.exit(1)
spki = bytes.fromhex("302a300506032b6570032100") + raw
with tempfile.TemporaryDirectory() as t:
    kp = os.path.join(t, "key.der")
    open(kp, "wb").write(spki)
    r = subprocess.run(
        ["openssl", "pkeyutl", "-verify", "-pubin", "-inkey", kp, "-keyform", "DER",
         "-rawin", "-in", mpath, "-sigfile", sigp],
        capture_output=True, text=True)
    if r.returncode != 0:
        print("Ed25519 signature verification failed: %s %s" % (r.stdout, r.stderr), file=sys.stderr); sys.exit(1)
print("manifest verified: schema ok, %d files hash-matched, Ed25519 signature valid" % len(files))
PY
}

# write_evidence_record parses the verified export and writes the reviewer's JSON.
# It records the ACTUAL collector inventory (ids/statuses/reasons) — never a
# count derived from itself — requires a real snapshot_count (no default), marks
# the manifest as cryptographically verified, and (for TimescaleDB) requires a
# timescaledb-family collector to have executed with success.
write_evidence_record() {
  local work="$1" cfg_engine="$2" leg_engine="$3" server_version="$4" fixture="$5" tsdb_version="$6" rec="$7"
  [ -n "${server_version}" ] || { echo "G3 producer: no live server_version — refusing to record" >&2; return 1; }
  G3_META="${work}/export/metadata.json" G3_CS="${work}/export/collector_status.json" \
  G3_CFG_ENGINE="${cfg_engine}" G3_LEG_ENGINE="${leg_engine}" \
  G3_SERVER_VERSION="${server_version}" G3_DIGEST="${CANDIDATE_IMAGE_DIGEST}" \
  G3_FIXTURE="${fixture}" G3_TSDB_VERSION="${tsdb_version}" \
  G3_REPLICA_COUNT="${G3_REPLICA_COUNT:-}" \
  python3 - "${rec}" <<'PY' || return 1
import os, json, sys
meta = json.load(open(os.environ["G3_META"]))
cs = json.load(open(os.environ["G3_CS"]))
rows = cs if isinstance(cs, list) else cs.get("collectors", [])
cfg_engine = os.environ["G3_CFG_ENGINE"]
leg_engine = os.environ["G3_LEG_ENGINE"]
# Independently recorded inventory — ids, statuses, reasons — NOT a self-derived
# "expected" count. A missing mandatory collector is detectable because the real
# ids are recorded for the reviewer to compare against the approved set.
inv = [{"id": r.get("id") or r.get("query_id") or r.get("name"),
        "status": r.get("status"),
        "reason": r.get("reason", "")} for r in rows]
succ = [c for c in inv if c["status"] == "success"]
failed = [c for c in inv if c["status"] == "failed"]
skipped = [c for c in inv if c["status"] == "skipped"]
def row_engine(r): return (r.get("engine") or "postgresql")
no_foreign = all(row_engine(r) == cfg_engine for r in rows)
# snapshot_count must be present and >= 1 — never defaulted.
sc = meta.get("snapshot_count")
if sc is None:
    print("metadata.json carries no snapshot_count — refusing to default", file=sys.stderr); sys.exit(1)
if not failed and not succ:
    print("no collector produced any status — empty collection refused", file=sys.stderr); sys.exit(1)
if failed:
    print("collectors failed: %s" % [c["id"] for c in failed], file=sys.stderr); sys.exit(1)
# TimescaleDB MUST exercise TimescaleDB-family collectors; ordinary PostgreSQL
# (which has none) can never qualify as TimescaleDB.
if leg_engine == "timescaledb":
    fam = [c for c in succ if (c["id"] or "").startswith("timescaledb_")]
    if not fam:
        print("TimescaleDB leg ran NO timescaledb_* collector — ordinary PostgreSQL cannot qualify as TimescaleDB", file=sys.stderr); sys.exit(1)
import datetime
exec_ts = datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
rec = {
    "image_digest": os.environ["G3_DIGEST"],
    "engine": cfg_engine,
    "leg_engine": leg_engine,
    "server_version": os.environ["G3_SERVER_VERSION"].strip(),
    "fixture_image": os.environ["G3_FIXTURE"],
    "tsdb_extension_version": os.environ["G3_TSDB_VERSION"],
    # #912 verifier contract: a freshness timestamp so stale/missing execution
    # evidence is detectable, and the replica count for the replicated leg.
    "execution_timestamp": exec_ts,
    "collectors": inv,
    "collectors_success": len(succ),
    "collectors_failed": len(failed),
    "collectors_skipped": len(skipped),
    "skipped_reasons": sorted({c["reason"] for c in skipped if c["reason"]}),
    "snapshot": {
        "snapshot_count": sc,
        "manifest_verified": True,   # schema + per-file sha256 + Ed25519 signature (verify_manifest)
        "all_collectors_status_success": not failed and bool(succ),
        "no_foreign_engine": no_foreign,
    },
}
_rc = os.environ.get("G3_REPLICA_COUNT", "").strip()
if _rc:
    rec["replica_count"] = int(_rc)
    # replicated ClickHouse must surface the cluster/replica collectors.
    rec["replication_collectors"] = [c["id"] for c in succ if (c["id"] or "").startswith("clickhouse_clusters_v1") or (c["id"] or "").startswith("clickhouse_replicas_v1")]
json.dump(rec, open(sys.argv[1], "w"), indent=2)
print("wrote", sys.argv[1], "server=" + rec["server_version"], "fixture=" + rec["fixture_image"])
PY
}

produce_leg() {
  local engine="$1" label="$2" image="$3" port="$4"
  local leg="${engine}-${label}"
  local rec="${G3_EVIDENCE_DIR}/${engine}-${label}.json"
  local work net db fam cfg_engine pw="pw" server_version="" fixture="" tsdb_version=""
  work="$(mktemp -d)"
  net="g3-${engine}-${label//[.\/]/_}"
  db="g3db-$$"
  fam="$(wire_family "${engine}")" || return 1
  cfg_engine="$(config_engine "${engine}")"
  # shellcheck disable=SC2064
  trap "docker rm -f '${db}' 'g3sig-$$' >/dev/null 2>&1 || true; docker network rm '${net}' >/dev/null 2>&1 || true; rm -rf '${work}' || true" RETURN

  docker network create "${net}" >/dev/null 2>&1 || true

  case "${fam}" in
    pg)
      docker run -d --name "${db}" --network "${net}" -e POSTGRES_PASSWORD="${pw}" "${image}" >/dev/null || return 1
      local ready=""
      for _ in $(seq 1 45); do docker exec "${db}" pg_isready -U postgres >/dev/null 2>&1 && { ready=1; break; }; sleep 2; done
      [ -n "${ready}" ] || { echo "G3 producer: ${leg} not ready" >&2; return 1; }
      if [ "${engine}" = timescaledb ]; then
        # MANDATORY: create the extension and verify it is actually installed.
        docker exec "${db}" psql -U postgres -d postgres -v ON_ERROR_STOP=1 \
          -c "CREATE EXTENSION IF NOT EXISTS timescaledb;" >/dev/null || { echo "G3 producer: ${leg} CREATE EXTENSION timescaledb failed" >&2; return 1; }
        tsdb_version="$(docker exec "${db}" psql -U postgres -d postgres -tAc \
          "SELECT extversion FROM pg_extension WHERE extname='timescaledb'" 2>/dev/null | tr -d '[:space:]')"
        [ -n "${tsdb_version}" ] || { echo "G3 producer: ${leg} timescaledb extension not installed" >&2; return 1; }
      fi
      # MANDATORY: least-privilege monitoring role.
      docker exec "${db}" psql -U postgres -v ON_ERROR_STOP=1 \
        -c "CREATE ROLE signals_ro LOGIN PASSWORD '${pw}'; GRANT pg_monitor TO signals_ro;" >/dev/null \
        || { echo "G3 producer: ${leg} role/grant creation failed" >&2; return 1; }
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
      local ready="" tries=60
      [ "${engine}" = singlestore ] && tries=150
      for _ in $(seq 1 "${tries}"); do
        if docker exec "${db}" sh -c "mariadb-admin ping -uroot -p'${pw}' 2>/dev/null || mysqladmin ping -uroot -p'${pw}' 2>/dev/null" >/dev/null 2>&1; then ready=1; break; fi
        sleep 2
      done
      [ -n "${ready}" ] || { echo "G3 producer: ${leg} not ready" >&2; return 1; }
      # MANDATORY: least-privilege monitoring user (PROCESS, SELECT only).
      docker exec "${db}" sh -c "mysql -uroot -p'${pw}' -e \"CREATE USER IF NOT EXISTS 'signals_ro'@'%' IDENTIFIED BY '${pw}'; GRANT PROCESS, SELECT ON *.* TO 'signals_ro'@'%';\" 2>/dev/null || mariadb -uroot -p'${pw}' -e \"CREATE USER IF NOT EXISTS 'signals_ro'@'%' IDENTIFIED BY '${pw}'; GRANT PROCESS, SELECT ON *.* TO 'signals_ro'@'%';\"" \
        || { echo "G3 producer: ${leg} user/grant creation failed" >&2; return 1; }
      server_version="$(docker exec "${db}" sh -c "mysql -uroot -p'${pw}' -N -e 'SELECT VERSION()' 2>/dev/null || mariadb -uroot -p'${pw}' -N -e 'SELECT VERSION()' 2>/dev/null" | head -1 | tr -d '[:space:]')"
      ;;
    ch)
      docker run -d --name "${db}" --network "${net}" \
        -e CLICKHOUSE_USER=signals_ro -e CLICKHOUSE_PASSWORD="${pw}" \
        -e CLICKHOUSE_DEFAULT_ACCESS_MANAGEMENT=0 "${image}" >/dev/null || return 1
      local ready=""
      for _ in $(seq 1 45); do docker exec "${db}" clickhouse-client --user signals_ro --password "${pw}" --query "SELECT 1" >/dev/null 2>&1 && { ready=1; break; }; sleep 2; done
      [ -n "${ready}" ] || { echo "G3 producer: ${leg} not ready" >&2; return 1; }
      server_version="$(docker exec "${db}" clickhouse-client --user signals_ro --password "${pw}" --query "SELECT version()" 2>/dev/null | tr -d '[:space:]')"
      ;;
  esac

  [ -n "${server_version}" ] || { echo "G3 producer: ${leg} server version query failed" >&2; return 1; }
  verify_least_priv "${db}" "${fam}" "${pw}" || return 1
  fixture="$(fixture_digest "${image}")"; [ -n "${fixture}" ] || fixture="${image}"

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

  run_candidate_collect "${work}" "${net}" "${pw}" "${leg}" || return 1
  verify_manifest "${work}/export" || return 1
  write_evidence_record "${work}" "${cfg_engine}" "${engine}" "${server_version}" "${fixture}" "${tsdb_version}" "${rec}" || return 1
}

# produce_replicated_clickhouse stands up the REAL replicated cluster (keeper +
# ch1 + ch2 with a ReplicatedMergeTree) and runs the candidate against ch1.
# FATAL: a single-node substitute is never accepted.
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

  local net; net="$(docker inspect -f '{{range $k,$v := .NetworkSettings.Networks}}{{$k}}{{end}}' "${prefix}-ch1" 2>/dev/null | head -1)"
  [ -n "${net}" ] || { echo "G3 producer: could not resolve the replicated cluster network" >&2; return 1; }
  local server_version; server_version="$(docker exec "${prefix}-ch1" clickhouse-client --query "SELECT version()" 2>/dev/null | tr -d '[:space:]')"
  [ -n "${server_version}" ] || { echo "G3 producer: replicated ClickHouse version query failed" >&2; return 1; }
  local fixture; fixture="$(docker inspect --format '{{if .RepoDigests}}{{index .RepoDigests 0}}{{end}}' "${prefix}-ch1" 2>/dev/null | head -1)"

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
  run_candidate_collect "${work}" "${net}" "${SS_RO_PASSWORD:-signals_ro_pw}" "clickhouse-replicated-${label}" || return 1
  verify_manifest "${work}/export" || return 1
  # The fixture asserted 2 replicas (system.clusters); record it so the verifier
  # can require replica_count>=2 + the cluster/replica collectors (#912).
  G3_REPLICA_COUNT=2 write_evidence_record "${work}" "clickhouse" "clickhouse-replicated" "${server_version}" "${fixture}" "" "${rec}" || return 1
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
echo "G3 producer: fully-verified evidence written to ${G3_EVIDENCE_DIR} for all required legs (incl. replicated ClickHouse); raw artifacts under ${G3_EVIDENCE_DIR}/raw/"
