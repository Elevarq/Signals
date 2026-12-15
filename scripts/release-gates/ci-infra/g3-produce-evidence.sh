#!/usr/bin/env bash
#
# G3 evidence PRODUCER (#904/#903) — owner-side CI execution harness.
#
# For every REQUIRED leg, this stands up a REAL server of that exact version,
# creates a least-privilege monitoring role (verified non-admin against the
# approved grants), runs the EXACT candidate image (CANDIDATE_IMAGE_DIGEST) as the
# collector against it, performs one collect + one export, and lays the evidence
# out per EVIDENCE-CONTRACT.md for the independent verifier g3-verify.py:
#   G3_EVIDENCE_DIR/<engine>-<label>/  = the UNTOUCHED extracted export (manifest
#     .json + manifest.json.sig + metadata.json + collector_status.json + every
#     data file — signed files are never modified, so g3-verify.py recomputes the
#     hashes + verifies the Ed25519 signature itself) PLUS a SIGNED binding
#     sidecar (evidence-contract v2): binding.json + binding.json.sig, written by
#     g3-sign-binding.py and signed with the trusted QUALIFICATION key
#     (G3_QUAL_SIGNING_KEY; fail-closed if absent). binding.json carries the
#     execution facts that cannot live in the signed metadata.json (image_digest,
#     execution_timestamp, qualification_run_id, fixture_id, replica_count) plus
#     the snapshot-manifest hash tying it to THIS snapshot. The .zip + daemon/
#     collect logs are preserved under G3_EVIDENCE_DIR/raw/<leg>/.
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

# Resolve our own dir via BASH_SOURCE (NOT $0) so the function library can be
# SOURCED by the behavioural self-test, which drives the REAL admin_sql +
# verify_least_priv against the pinned fixtures (#931 req 4 — no reimplemented
# equivalent). A direct `bash g3-produce-evidence.sh` run still performs a full
# qualification via main() (guarded at the foot of this file). The run-time env
# requirements (CANDIDATE_IMAGE_DIGEST, G3_EVIDENCE_DIR) are asserted in main(),
# so sourcing the library has no side effects.
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo_root="$(cd "${here}/../../.." && pwd)"

# #943: shared #934 DB-fixture readiness helpers. PostgreSQL legs reuse
# pg_server_ready (authenticated TCP SELECT 1 as the role — no pg_isready-only
# race). The MySQL family (mysql/mariadb/singlestore) and ClickHouse authenticate
# over TCP via admin_sql (defined below), the single engine->client resolver, with
# client authentication via MYSQL_PWD/PGPASSWORD/CLICKHOUSE_PASSWORD (the #942
# credential class). admin_sql is why SingleStore now resolves to the `singlestore`
# client in EVERY step (the singlestoredb-dev image ships no mysql/mariadb client).
# shellcheck source=scripts/release-gates/ci-infra/jkl-db-readiness.sh
. "${here}/jkl-db-readiness.sh"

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

# admin_sql ENGINE DB PW SQL
#   THE single source of truth for G3 DB-client selection (#970). Every
#   SQL-executing qualification step — authenticated readiness, least-privilege
#   role creation, server-version capture, and privilege verification — runs
#   through this one resolver, so no step can independently pick a client that is
#   incompatible with the engine's image. That independent per-step selection was
#   the defect class: #962 switched SingleStore readiness + role creation to the
#   `singlestore` client but MISSED verify_least_priv, which kept selecting
#   mysql/mariadb by family — and the singlestoredb-dev image ships NEITHER of
#   those clients (verified: only `singlestore`/`memsql`), so the grants query
#   exited 127 and `|| return 1` FATAL'd the leg before the candidate ever ran.
#
#   Client per engine, each verified present in that engine's image:
#     postgresql / timescaledb  -> psql (-U postgres)
#     mysql                     -> mysql client   (mariadb fallback)
#     mariadb                   -> mariadb client (mysql fallback)
#     singlestore               -> singlestore client (image has NO mysql/mariadb)
#     clickhouse(-replicated)   -> clickhouse-client (as signals_ro)
#   Client authentication uses the environment (#942):
#   PGPASSWORD / MYSQL_PWD — the singlestore client honours MYSQL_PWD too
#   (verified against the pinned fixture), so it needs no `-p` on argv either —
#   and ClickHouse 24.8 reads CLICKHOUSE_PASSWORD (#972).
#
#   Query stdout is returned on stdout; the client's stderr is PRESERVED on our
#   stderr with credentials redacted (#970 req 2 — mandatory operations fail
#   LOUD, never behind `2>/dev/null`). The singlestore client prints a benign
#   `getopt: command not found` wrapper line to stderr on every call — proven
#   harmless (the wrapper falls back to defaults; queries succeed; verified by
#   local repro against the pinned fixture). It is left VISIBLE, not swallowed.
#   Returns the client's exit status.
admin_sql() {
  local engine="$1" db="$2" pw="$3" sql="$4" rc=0 errf
  errf="$(mktemp "${g3_active_work:-${TMPDIR:-/tmp}}/client.XXXXXXXXXX")" || return 1
  case "${engine}" in
    postgresql|timescaledb)
      docker exec -e PGPASSWORD="${pw}" "${db}" \
        psql -U postgres -v ON_ERROR_STOP=1 -tAc "${sql}" 2>"${errf}" || rc=$? ;;
    mysql)
      docker exec -e MYSQL_PWD="${pw}" "${db}" sh -c \
        'mysql --protocol=TCP -h127.0.0.1 -P3306 -uroot -N -e "$1" || mariadb --protocol=TCP -h127.0.0.1 -P3306 -uroot -N -e "$1"' _ "${sql}" 2>"${errf}" || rc=$? ;;
    mariadb)
      docker exec -e MYSQL_PWD="${pw}" "${db}" sh -c \
        'mariadb --protocol=TCP -h127.0.0.1 -P3306 -uroot -N -e "$1" || mysql --protocol=TCP -h127.0.0.1 -P3306 -uroot -N -e "$1"' _ "${sql}" 2>"${errf}" || rc=$? ;;
    singlestore)
      docker exec -e MYSQL_PWD="${pw}" "${db}" \
        singlestore -u root -N -e "${sql}" 2>"${errf}" || rc=$? ;;
    clickhouse|clickhouse-replicated)
      CLICKHOUSE_PASSWORD="${pw}" docker exec -e CLICKHOUSE_PASSWORD "${db}" \
        clickhouse-client --user signals_ro --query "${sql}" 2>"${errf}" || rc=$? ;;
    *) rm -f "${errf}"; echo "admin_sql: unknown engine ${engine}" >&2; return 2 ;;
  esac
  # Preserve client diagnostics (fail-loud) with credentials redacted: the plain
  # fixture password AND SingleStore's `IDENTIFIED BY PASSWORD '*<hash>'` echo.
  if [ -s "${errf}" ]; then
    local line
    while IFS= read -r line || [ -n "${line}" ]; do
      printf '%s\n' "${line//"${pw}"/***REDACTED***}"
    done < "${errf}" | sed -e "s/IDENTIFIED BY PASSWORD '[^']*'/IDENTIFIED BY PASSWORD '***REDACTED***'/g" >&2
  fi
  rm -f "${errf}"
  return "${rc}"
}

# redact_grants scrubs a SHOW GRANTS line of any credential material before it is
# echoed into a (mandatory, fail-loud) diagnostic — SingleStore renders
# `IDENTIFIED BY PASSWORD '*<hash>'`.
redact_grants() {
  printf '%s' "$1" | sed -e "s/IDENTIFIED BY PASSWORD '[^']*'/IDENTIFIED BY PASSWORD '***REDACTED***'/g"
}

# verify_least_priv asserts the candidate connects as a NON-admin least-privilege
# role carrying only the approved monitoring grants — never a superuser/root.
# Returns non-zero (mandatory) if the role is administrative.
verify_least_priv() {
  # Keyed on ENGINE (not family) and routed through admin_sql, so SingleStore
  # resolves to the singlestore client here exactly as it does for readiness and
  # role creation — the inconsistency that FATAL'd the leg in #962/#970 cannot
  # recur. No output suppression: a failed assertion surfaces redacted client
  # diagnostics + exit status.
  local db="$1" engine="$2" pw="$3" fam
  fam="$(wire_family "${engine}")" || return 1
  case "${fam}" in
    pg)
      local super
      if ! super="$(admin_sql "${engine}" "${db}" "${pw}" \
            "SELECT rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb FROM pg_roles WHERE rolname='signals_ro'" | tr -d '[:space:]')"; then
        echo "G3 producer: ${engine} signals_ro privilege query failed" >&2; return 1
      fi
      [ "${super}" = "f" ] || { echo "G3 producer: signals_ro is not least-privilege (rolsuper/bypassrls/createrole/createdb=${super}) — refusing" >&2; return 1; }
      ;;
    mysql)
      # mysql / mariadb / singlestore all answer SHOW GRANTS; admin_sql selects
      # the engine-correct client (the singlestoredb image ships NO mysql/mariadb
      # client — #970). SingleStore's actual privilege model (verified against the
      # pinned fixture): least-priv renders "SELECT, PROCESS, CLUSTER" (CLUSTER is
      # a legitimate monitoring grant, not admin); an over-grant renders
      # "ALL PRIVILEGES" — so the admin-reject + required-grant greps below hold.
      local grants
      if ! grants="$(admin_sql "${engine}" "${db}" "${pw}" "SHOW GRANTS FOR 'signals_ro'@'%'")"; then
        echo "G3 producer: ${engine} could not read signals_ro grants (SHOW GRANTS failed)" >&2; return 1
      fi
      if printf '%s\n' "${grants}" | grep -qiE 'ALL PRIVILEGES|SUPER|WITH GRANT OPTION'; then
        echo "G3 producer: signals_ro holds admin privileges — refusing (grants: $(redact_grants "${grants}"))" >&2; return 1
      fi
      printf '%s\n' "${grants}" | grep -qiE 'PROCESS|SELECT' \
        || { echo "G3 producer: signals_ro missing the approved PROCESS/SELECT grant (grants: $(redact_grants "${grants}"))" >&2; return 1; }
      ;;
    ch)
      # signals_ro is created via CLICKHOUSE_USER (not the admin default user).
      local who
      if ! who="$(admin_sql "${engine}" "${db}" "${pw}" "SELECT currentUser()")" || [ -z "${who}" ]; then
        echo "G3 producer: clickhouse signals_ro cannot authenticate" >&2; return 1
      fi
      ;;
  esac
}

# The runner owns its exchange. The candidate joins the runner group and
# its 0640 ZIP inherits that group through the setgid directory.
prepare_g3_exchange() {
  local uid gid
  uid="$(id -u)" || return 1
  [ "$uid" -gt 0 ] && [ "$uid" -ne "$SIGNALS_UID" ] ||
    { echo "G3 runner must have a non-root UID distinct from the candidate" >&2; return 1; }
  gid="$(id -g)" || return 1
  [ "$gid" -gt 0 ] || { echo "G3 producer requires a non-root runner group" >&2; return 1; }
  chgrp "$gid" "$1" && chmod 2770 "$1"
}

# run_candidate_collect runs the candidate daemon on $net against the one-target
# config in $work/signals.yaml (as the image's own uid — no chmod 0777, no root),
# triggers one collect, waits for the export ZIP, extracts the FULL export, and
# preserves raw artifacts. Every mandatory step is fatal.
run_candidate_collect() {
  local work="$1" net="$2" pw="$3" leg="$4"
  local sig="g3sig-${g3_run_key:?}" exportdir="${work}/export-zips"
  local rawdir="${G3_EVIDENCE_DIR}/raw/${leg}"
  mkdir -p "${exportdir}" "${work}/data" "${work}/export" "${rawdir}" || return 1
  prepare_g3_exchange "${exportdir}" || return 1
  # #943: the per-leg config was written by the caller; ensure it is readable by
  # the candidate's runtime uid (10001) regardless of the ambient umask — there is
  # NO secret in it (the DB password is supplied via SIGNALS_TARGET_PW env). This
  # makes consecutive legs robust to any restrictive umask. Mirrors #950 (G5).
  chmod 0644 "${work}/signals.yaml" || return 1
  # Pin the candidate's snapshot-signing identity to a KNOWN key so the
  # independent verifier can pin --pubkey (SIGNALS_EXPECTED_SIGNING_PUBKEY). The
  # 32-byte Ed25519 seed (hex) comes from the SIGNALS_SNAPSHOT_SIGNING_SEED secret;
  # without it the candidate would mint an ephemeral key per run and the manifest
  # public_key could not be pre-pinned, so fail-closed. The seed is written to a
  # 0600 file owned by the candidate uid and mounted read-only; SIGNALS_EXPORT_
  # SIGNING_KEY points the candidate at it (SAR-R005). The seed value is never
  # echoed.
  : "${SIGNALS_SNAPSHOT_SIGNING_SEED:?G3 producer requires SIGNALS_SNAPSHOT_SIGNING_SEED (hex 32-byte Ed25519 seed) — the candidate must sign with the pinned key so --pubkey is verifiable}"
  # Scope the restrictive umask to ONLY the secret seed file (subshell) so it does
  # NOT leak process-wide to subsequent legs' config writes. That leak made every
  # leg AFTER the first create signals.yaml at 0600 -> the candidate uid could not
  # read the mounted config -> "permission denied" -> "daemon not reachable"
  # (PG14 passed because its config was written before the leaked umask). The seed
  # file itself stays 0600 (it is the only secret).
  ( umask 077; printf '%s' "${SIGNALS_SNAPSHOT_SIGNING_SEED}" > "${work}/export-signing.key" ) || return 1
  sudo chown "${SIGNALS_UID}:${SIGNALS_UID}" "${work}/data" "${work}/export-signing.key" || return 1
  SIGNALS_TARGET_PW="${pw}" docker run -d --label "$g3_label" --name "${sig}" --network "${net}" \
    --user "${SIGNALS_UID}:${SIGNALS_UID}" --group-add "$(id -g)" \
    -e SIGNALS_API_TOKEN="${TOKEN}" -e SIGNALS_ENV=dev \
    -e SIGNALS_ALLOW_INSECURE_PG_TLS=true -e SIGNALS_LISTEN_ADDR=0.0.0.0:8081 \
    -e SIGNALS_TARGET_PW \
    -e SIGNALS_EXPORT_SIGNING_KEY=/etc/signals/export-signing.key \
    -v "${work}/signals.yaml:/etc/signals/signals.yaml:ro" \
    -v "${work}/export-signing.key:/etc/signals/export-signing.key:ro" \
    -v "${exportdir}:/exports" \
    -v "${work}/data:/data" \
    "${CANDIDATE_IMAGE_DIGEST}" >/dev/null || return 1

  local ok=""
  for _ in $(seq 1 30); do
    if docker run --rm --label "$g3_label" --network "${net}" "${CANDIDATE_IMAGE_DIGEST}" \
         signalsctl --api-addr "http://${sig}:8081" --api-token "${TOKEN}" status >/dev/null 2>&1; then
      ok=1; break
    fi
    sleep 2
  done
  if [ -z "${ok}" ]; then
    docker logs "${sig}" >"${rawdir}/daemon.log" 2>&1 || true
    echo "G3 producer: candidate daemon not reachable" >&2; return 1
  fi
  # MANDATORY: an EXPLICIT manual collection must succeed. #975: the verb is
  # `collect now` — bare `collect` is a cobra command-group (no Run) that prints
  # help and exits 0, so it was a silent no-op and this step only passed because the
  # daemon's autonomous scheduler collected. `collect now` actually triggers a cycle
  # (POST /collect/now), so manual collection is genuinely exercised here and
  # scheduled collection does not substitute for it.
  if ! docker run --rm --label "$g3_label" --network "${net}" "${CANDIDATE_IMAGE_DIGEST}" \
       signalsctl --api-addr "http://${sig}:8081" --api-token "${TOKEN}" collect now >"${rawdir}/collect.log" 2>&1; then
    docker logs "${sig}" >"${rawdir}/daemon.log" 2>&1 || true
    echo "G3 producer: candidate 'signalsctl collect now' failed" >&2; return 1
  fi
  local zip=""
  for _ in $(seq 1 30); do
    zip="$(find "${exportdir}" -name '*.zip' 2>/dev/null | head -1)"
    [ -n "${zip}" ] && break
    sleep 2
  done
  docker logs "${sig}" >"${rawdir}/daemon.log" 2>&1 || true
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
# #955: manifest.json.sig is a HEX-encoded 64-byte Ed25519 signature (same encoding
# as public_key). openssl pkeyutl -verify -sigfile expects the RAW 64 bytes, so
# feeding the 128-char hex file directly was a FALSE "signature verification failed"
# on a VALID signature (confirmed via an independent cryptography verify; g3-verify.py
# already hex-decodes). Decode to raw before verifying.
try:
    sigraw = bytes.fromhex(open(sigp).read().strip())
except ValueError:
    print("manifest.json.sig is not hex", file=sys.stderr); sys.exit(1)
if len(sigraw) != 64:
    print("manifest.json.sig is not a 64-byte Ed25519 signature (got %d bytes)" % len(sigraw), file=sys.stderr); sys.exit(1)
with tempfile.TemporaryDirectory() as t:
    kp = os.path.join(t, "key.der")
    open(kp, "wb").write(spki)
    sp = os.path.join(t, "sig.raw")
    open(sp, "wb").write(sigraw)
    r = subprocess.run(
        ["openssl", "pkeyutl", "-verify", "-pubin", "-inkey", kp, "-keyform", "DER",
         "-rawin", "-in", mpath, "-sigfile", sp],
        capture_output=True, text=True)
    if r.returncode != 0:
        print("Ed25519 signature verification failed: %s %s" % (r.stdout, r.stderr), file=sys.stderr); sys.exit(1)
print("manifest verified: schema ok, %d files hash-matched, Ed25519 signature valid" % len(files))
PY
}

# place_leg_evidence lays out the per-leg evidence per EVIDENCE-CONTRACT.md: the
# UNTOUCHED extracted export (manifest.json + manifest.json.sig + metadata.json +
# collector_status.json + every data file — the signed files are NOT modified, so
# g3-verify.py recomputes hashes + verifies the Ed25519 signature over them) PLUS a
# separate binding.json sidecar carrying the qualification-injected fields the
# verifier needs but that cannot live in the signed metadata.json (image_digest,
# server_version, fixture_id, execution_timestamp, extensions, replica_count).
# Producer-side fail-closed pre-checks (collectors_failed==0, TimescaleDB family
# present, snapshot_count present) still apply; the authoritative verdict is
# g3-verify.py.
place_leg_evidence() {
  local work="$1" cfg_engine="$2" leg_engine="$3" server_version="$4" fixture_image="$5" tsdb_version="$6" rec="$7"
  local fixture_id="${G3_FIXTURE_ID:-}" replica_count="${G3_REPLICA_COUNT:-}"
  [ -n "${server_version}" ] || { echo "G3 producer: no live server_version — refusing to record" >&2; return 1; }
  local legdir="${rec%.json}"   # G3_EVIDENCE_DIR/<engine>-<label>/
  mkdir -p "${legdir}"
  # Copy the extracted export VERBATIM (signed files untouched).
  cp -R "${work}/export/." "${legdir}/" || return 1
  for f in manifest.json manifest.json.sig metadata.json collector_status.json; do
    [ -f "${legdir}/${f}" ] || { echo "G3 producer: leg evidence missing ${f}" >&2; return 1; }
  done
  # Producer-side fail-closed pre-checks (the authoritative verdict is
  # g3-verify.py): no failed collector, at least one success, a snapshot_count
  # present, and — for a TimescaleDB leg — at least one timescaledb_* collector
  # actually succeeded (ordinary PostgreSQL cannot qualify as TimescaleDB).
  G3_META="${legdir}/metadata.json" G3_CS="${legdir}/collector_status.json" \
  G3_LEG_ENGINE="${leg_engine}" python3 - <<'PY' || return 1
import os, json, sys
meta = json.load(open(os.environ["G3_META"]))
cs = json.load(open(os.environ["G3_CS"]))
rows = cs if isinstance(cs, list) else cs.get("collectors", [])
status = [(r.get("collector") or r.get("id") or r.get("query_id"), r.get("status")) for r in rows]
failed = [i for i, s in status if s == "failed"]
succ = [i for i, s in status if s == "success"]
if failed:
    print("collectors failed: %s" % failed, file=sys.stderr); sys.exit(1)
if not succ:
    print("no successful collector — empty collection refused", file=sys.stderr); sys.exit(1)
if meta.get("snapshot_count") is None:
    print("metadata.json carries no snapshot_count — refusing to default", file=sys.stderr); sys.exit(1)
if os.environ["G3_LEG_ENGINE"] == "timescaledb" and not [i for i in succ if (i or "").startswith("timescaledb_")]:
    print("TimescaleDB leg ran NO timescaledb_* collector — ordinary PostgreSQL cannot qualify as TimescaleDB", file=sys.stderr); sys.exit(1)
PY

  # Emit the evidence-contract v2 SIGNED binding sidecar. The signed snapshot is
  # left untouched; the binding carries the execution facts and is signed with
  # the trusted QUALIFICATION key (fail-closed if the key / run id is absent).
  G3_DIGEST="${CANDIDATE_IMAGE_DIGEST}" \
  G3_QUALIFICATION_RUN_ID="${G3_QUALIFICATION_RUN_ID:-}" \
  G3_CFG_ENGINE="${cfg_engine}" G3_SERVER_VERSION="${server_version}" \
  G3_FIXTURE_IMAGE="${fixture_image}" G3_FIXTURE_ID="${fixture_id}" \
  G3_TSDB_VERSION="${tsdb_version}" G3_REPLICA_COUNT="${replica_count}" \
  python3 "${here}/g3-sign-binding.py" "${legdir}" || return 1
  echo "placed leg evidence: ${legdir} server=${server_version}"
}

# The matrix is sequential within the G3 process. Keep the active fixture
# outside the call stack so even an early shell exit can release it.
g3_active_work=""
# Refuse an existing fixture before provisioning. Check again after teardown,
# including stopped containers and the replicated cluster's Compose network.
g3_verify_empty() {
  local filter containers networks
  for filter in "$@"; do
    if ! containers="$(docker ps -aq --filter "label=$filter")" ||
       ! networks="$(docker network ls -q --filter "label=$filter")"; then
      echo "G3 cannot verify fixture resources ($filter)" >&2
      return 1
    fi
    [ -z "$containers$networks" ] ||
      { echo "G3 fixture resources still present ($filter)" >&2; return 1; }
  done
}

g3_cleanup() {
  local work="$g3_active_work" ids id rc=0
  [ -n "$work" ] || return 0
  # Allocation can be interrupted while checking Docker. No resources
  # have been claimed, so only the empty workspace belongs to this run.
  if [ "$g3_claimed" = 0 ]; then
    rmdir -- "$work" || return 1
    g3_active_work=""
    return 0
  fi
  # A failed docker run can mean that a name belongs to somebody else.
  # Remove only IDs carrying this leg's label, never the requested names.
  if ids="$(docker ps -aq --no-trunc --filter "label=${g3_label:?}")"; then
    while IFS= read -r id; do
      [ -z "$id" ] || docker rm -fv "$id" >/dev/null || rc=1
    done <<< "$ids"
  else rc=1; fi
  if [ "$g3_kind" = replicated ]; then
    CH_CLUSTER_PREFIX="$g3_project" COMPOSE_PROJECT_NAME="$g3_project" \
      bash "${repo_root}/scripts/clickhouse-cluster-fixture.sh" down || rc=1
  elif ids="$(docker network ls -q --no-trunc --filter "label=$g3_label")"; then
    while IFS= read -r id; do
      [ -z "$id" ] || docker network rm "$id" >/dev/null || rc=1
    done <<< "$ids"
  else rc=1; fi
  g3_verify_empty "${g3_filters[@]}" || rc=1
  sudo rm -rf -- "${work:?}" || return 1
  g3_active_work=""
  if [ "$rc" != 0 ]; then echo "G3 fixture teardown failed ($g3_label)" >&2; fi
  return "$rc"
}

# Only install process-wide traps at the two entry points. Sourcing this
# library from the fixture self-tests must not replace their own cleanup.
g3_install_cleanup() {
  trap g3_cleanup EXIT
  trap 'exit 129' HUP
  trap 'exit 130' INT
  trap 'exit 143' TERM
}

g3_fixture() {
  local work rc=0
  [ -z "$g3_active_work" ] || { echo "G3 fixture cleanup incomplete" >&2; return 1; }
  g3_kind="$1"
  shift
  work="$(mktemp -d "${TMPDIR:-/tmp}/signals-g3.XXXXXXXXXX")" || return 1
  [ -d "$work" ] && [[ ${work##*/} =~ ^signals-g3\.[a-zA-Z0-9]{10}$ ]] ||
    { echo "G3 producer: invalid fixture workspace" >&2; return 1; }
  g3_claimed=0
  g3_active_work="$work"
  g3_run_key="$(printf '%s' "${work##*.}" | tr '[:upper:]' '[:lower:]')" || return 1
  g3_label="org.elevarq.signals.g3=$g3_run_key"
  g3_project="g3-cluster-$g3_run_key"
  g3_filters=("$g3_label")
  if [ "$g3_kind" = replicated ]; then
    g3_filters+=("com.docker.compose.project=$g3_project")
  fi
  if ! g3_verify_empty "${g3_filters[@]}"; then
    g3_cleanup || return 1
    return 1
  fi
  g3_claimed=1
  "$@" "$work" || rc=$?
  g3_cleanup || return 1
  return "$rc"
}

produce_leg() {
  g3_fixture single produce_single_fixture "$@"
}

produce_single_fixture() {
  local engine="$1" label="$2" image="$3" port="$4"
  local leg="${engine}-${label}"
  local rec="${G3_EVIDENCE_DIR}/${engine}-${label}.json"
  local work="$5" net db fam cfg_engine pw="pw" server_version="" fixture="" tsdb_version=""
  net="g3-net-$g3_run_key"
  db="g3db-$g3_run_key"
  fam="$(wire_family "${engine}")" || return 1
  cfg_engine="$(config_engine "${engine}")" || return 1
  docker network create --label "$g3_label" "${net}" >/dev/null || return 1

  case "${fam}" in
    pg)
      docker run -d --label "$g3_label" --name "${db}" --network "${net}" -e POSTGRES_PASSWORD="${pw}" "${image}" >/dev/null || return 1
      # #943: authenticated-TCP readiness (SELECT 1 as postgres over 127.0.0.1:5432),
      # not pg_isready alone — consistent with the #934 pre-start guard. Via the
      # shared #934 helper, which is psql-only (no client-selection ambiguity).
      pg_server_ready "${db}" postgres "${pw}" 45 || { echo "G3 producer: ${leg} not ready" >&2; return 1; }
      if [ "${engine}" = timescaledb ]; then
        # MANDATORY: create the extension and verify it is actually installed.
        admin_sql "${engine}" "${db}" "${pw}" "CREATE EXTENSION IF NOT EXISTS timescaledb;" >/dev/null \
          || { echo "G3 producer: ${leg} CREATE EXTENSION timescaledb failed" >&2; return 1; }
        tsdb_version="$(admin_sql "${engine}" "${db}" "${pw}" \
          "SELECT extversion FROM pg_extension WHERE extname='timescaledb'" | tr -d '[:space:]')"
        [ -n "${tsdb_version}" ] || { echo "G3 producer: ${leg} timescaledb extension not installed" >&2; return 1; }
      fi
      # MANDATORY: least-privilege monitoring role.
      admin_sql "${engine}" "${db}" "${pw}" \
        "CREATE ROLE signals_ro LOGIN PASSWORD '${pw}'; GRANT pg_monitor TO signals_ro;" >/dev/null \
        || { echo "G3 producer: ${leg} role/grant creation failed" >&2; return 1; }
      server_version="$(admin_sql "${engine}" "${db}" "${pw}" "SHOW server_version" | tr -d '[:space:]')"
      ;;
    mysql)
      if [ "${engine}" = singlestore ]; then
        docker run -d --label "$g3_label" --name "${db}" --network "${net}" -e ROOT_PASSWORD="${pw}" "${image}" >/dev/null || return 1
      elif [ "${engine}" = mariadb ]; then
        docker run -d --label "$g3_label" --name "${db}" --network "${net}" -e MARIADB_ROOT_PASSWORD="${pw}" -e MYSQL_ROOT_PASSWORD="${pw}" -e MYSQL_DATABASE=app "${image}" >/dev/null || return 1
      else
        docker run -d --label "$g3_label" --name "${db}" --network "${net}" -e MYSQL_ROOT_PASSWORD="${pw}" -e MYSQL_DATABASE=app "${image}" >/dev/null || return 1
      fi
      # #943/#934: authenticated-TCP readiness — an authenticated `SELECT 1` as root
      # over 127.0.0.1:3306 (admin_sql uses --protocol=TCP), never a socket ping, so
      # it cannot land on the mysql/mariadb image's transient socket-only init server
      # (-> candidate Error 1045). All SQL below goes through admin_sql, which selects
      # the engine-correct client: singlestore -> the singlestore client (its image
      # ships NO mysql/mariadb client — #962/#970); mysql/mariadb -> their own client.
      # Per-attempt output is quiet (the server is legitimately not up yet); on the
      # FINAL timeout a last attempt runs with diagnostics surfaced, so a real
      # readiness failure is never hidden. memsql boots slowly -> 150 x 2s.
      local ready="" tries=60
      [ "${engine}" = singlestore ] && tries=150
      for _ in $(seq 1 "${tries}"); do
        [ "$(admin_sql "${engine}" "${db}" "${pw}" "SELECT 1" 2>/dev/null)" = "1" ] && { ready=1; break; }
        sleep 2
      done
      if [ -z "${ready}" ]; then
        echo "G3 producer: ${leg} not ready (authenticated ${engine} handshake to 127.0.0.1:${port} never succeeded) — last-attempt diagnostics:" >&2
        admin_sql "${engine}" "${db}" "${pw}" "SELECT 1" >/dev/null || true
        return 1
      fi
      # MANDATORY least-privilege monitoring user. SingleStore additionally needs
      # CLUSTER (cluster-wide PROCESSLIST/metadata — a legitimate monitoring grant,
      # not admin, per the verified privilege model); mysql/mariadb take PROCESS +
      # SELECT only. verify_least_priv asserts the result is non-admin either way.
      if [ "${engine}" = singlestore ]; then
        admin_sql "${engine}" "${db}" "${pw}" \
          "CREATE USER IF NOT EXISTS 'signals_ro'@'%' IDENTIFIED BY '${pw}'; GRANT SELECT, PROCESS ON *.* TO 'signals_ro'@'%'; GRANT CLUSTER ON *.* TO 'signals_ro'@'%';" >/dev/null \
          || { echo "G3 producer: ${leg} user/grant creation failed" >&2; return 1; }
        # #974: the candidate connects with dbname=app (set for the whole mysql
        # family below). mysql/mariadb get `app` from `-e MYSQL_DATABASE=app`, but
        # SingleStore has no default user database and its image takes no such env,
        # so create it explicitly — else the candidate fails every cycle with
        # "Error 1049 Unknown database 'app'" and produces no export. Empty `app`
        # suffices (collectors read system/information_schema), matching the
        # mysql/mariadb legs which collect against an empty `app`.
        admin_sql "${engine}" "${db}" "${pw}" "CREATE DATABASE IF NOT EXISTS app" >/dev/null \
          || { echo "G3 producer: ${leg} could not create the 'app' database" >&2; return 1; }
        server_version="$(admin_sql "${engine}" "${db}" "${pw}" "SELECT @@memsql_version" | head -1 | tr -d '[:space:]')"
        [ -n "${server_version}" ] || server_version="$(admin_sql "${engine}" "${db}" "${pw}" "SELECT VERSION()" | head -1 | tr -d '[:space:]')"
      else
        admin_sql "${engine}" "${db}" "${pw}" \
          "CREATE USER IF NOT EXISTS 'signals_ro'@'%' IDENTIFIED BY '${pw}'; GRANT PROCESS, SELECT ON *.* TO 'signals_ro'@'%';" >/dev/null \
          || { echo "G3 producer: ${leg} user/grant creation failed" >&2; return 1; }
        server_version="$(admin_sql "${engine}" "${db}" "${pw}" "SELECT VERSION()" | head -1 | tr -d '[:space:]')"
      fi
      ;;
    ch)
      CLICKHOUSE_PASSWORD="${pw}" docker run -d --label "$g3_label" --name "${db}" --network "${net}" \
        -e CLICKHOUSE_USER=signals_ro -e CLICKHOUSE_PASSWORD \
        -e CLICKHOUSE_DEFAULT_ACCESS_MANAGEMENT=0 "${image}" >/dev/null || return 1
      local ready=""
      for _ in $(seq 1 45); do [ -n "$(admin_sql "${engine}" "${db}" "${pw}" "SELECT 1" 2>/dev/null)" ] && { ready=1; break; }; sleep 2; done
      if [ -z "${ready}" ]; then
        echo "G3 producer: ${leg} not ready (clickhouse-client authenticated SELECT 1 never succeeded) — last-attempt diagnostics:" >&2
        admin_sql "${engine}" "${db}" "${pw}" "SELECT 1" >/dev/null || true
        return 1
      fi
      server_version="$(admin_sql "${engine}" "${db}" "${pw}" "SELECT version()" | tr -d '[:space:]')"
      # #963: on a FRESH single-node ClickHouse, system.query_log / query_thread_log
      # are created LAZILY and do NOT exist until the first flush, so the candidate's
      # clickhouse_query_log_v1 / clickhouse_query_thread_log_v1 collectors hit
      # "Code 60 UNKNOWN_TABLE" — a hard failure by design (not a privilege skip, not
      # a zero-row result; CHC-R003). A real/used ClickHouse always has these tables.
      # Warm them: run a representative query (populates the thread log) then FLUSH so
      # both tables exist + carry rows before the candidate collects. Mirrors the
      # replicated leg, which seeds+queries. Fallback to the built-in default user if
      # signals_ro lacks SYSTEM FLUSH. Fail loud if the logs cannot be warmed.
      admin_sql "${engine}" "${db}" "${pw}" "SELECT count() FROM system.tables" >/dev/null || return 1
      admin_sql "${engine}" "${db}" "${pw}" "SYSTEM FLUSH LOGS" \
        || docker exec "${db}" clickhouse-client --query "SYSTEM FLUSH LOGS" \
        || { echo "G3 producer: ${leg} could not SYSTEM FLUSH LOGS to warm system.query_log" >&2; return 1; }
      ;;
  esac

  [ -n "${server_version}" ] || { echo "G3 producer: ${leg} server version query failed" >&2; return 1; }
  verify_least_priv "${db}" "${engine}" "${pw}" || return 1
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

  # #996 (B2): stamp the signed-binding fixture identity for the single-node
  # ClickHouse leg. The contract declares clickhouse:24.8 fixture="single-node"; the
  # replicated leg already stamps "replicated-keeper-ch1-ch2". Other engines declare
  # no fixture in the contract, so their binding fixture_id legitimately stays unset.
  local g3_fixture_id=""
  [ "${fam}" = ch ] && g3_fixture_id="single-node"
  run_candidate_collect "${work}" "${net}" "${pw}" "${leg}" || return 1
  verify_manifest "${work}/export" || return 1
  # #1000: the signed-binding fixture identity is read by place_leg_evidence (the
  # binding signer, which invokes g3-sign-binding.py), NOT run_candidate_collect.
  # Set G3_FIXTURE_ID on THIS call — mirroring produce_replicated_clickhouse — so
  # the single-node ClickHouse binding carries fixture_id="single-node". Other
  # engines declare no fixture in the contract, so their binding fixture_id stays unset.
  G3_FIXTURE_ID="${g3_fixture_id}" place_leg_evidence "${work}" "${cfg_engine}" "${engine}" "${server_version}" "${fixture}" "${tsdb_version}" "${rec}" || return 1
}

# produce_replicated_clickhouse stands up the REAL replicated cluster (keeper +
# ch1 + ch2 with a ReplicatedMergeTree) and runs the candidate against ch1.
# FATAL: a single-node substitute is never accepted.
produce_replicated_clickhouse() {
  g3_fixture replicated produce_replicated_fixture
}

produce_replicated_fixture() {
  local label="24.8"
  local rec="${G3_EVIDENCE_DIR}/clickhouse-replicated-${label}.json"
  local work="$1" prefix="$g3_project"
  local -x CH_CLUSTER_PREFIX="$prefix" COMPOSE_PROJECT_NAME="$prefix"

  bash "${repo_root}/scripts/clickhouse-cluster-fixture.sh" up || { echo "G3 producer: replicated ClickHouse cluster failed to start" >&2; return 1; }
  bash "${repo_root}/scripts/clickhouse-cluster-fixture.sh" verify || { echo "G3 producer: replicated ClickHouse did not reach 2 replicas + ReplicatedMergeTree" >&2; return 1; }

  local net; net="$(docker inspect -f '{{range $k,$v := .NetworkSettings.Networks}}{{$k}}{{end}}' "${prefix}-ch1" 2>/dev/null | head -1)"
  [ -n "${net}" ] || { echo "G3 producer: could not resolve the replicated cluster network" >&2; return 1; }
  # Mandatory version capture on the real cluster's ch1 (default user; single
  # clickhouse-client, no cross-engine ambiguity). stderr is NOT suppressed so a
  # failed query surfaces its reason (#970 req 2).
  local server_version; server_version="$(docker exec "${prefix}-ch1" clickhouse-client --query "SELECT version()" | tr -d '[:space:]')"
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
  G3_REPLICA_COUNT=2 G3_FIXTURE_ID="replicated-keeper-ch1-ch2" \
    place_leg_evidence "${work}" "clickhouse" "clickhouse-replicated" "${server_version}" "${fixture}" "" "${rec}" || return 1
}

# main — a full qualification run over the MATRIX. Only executed when this file is
# run directly (`bash g3-produce-evidence.sh`); sourcing the library (the
# behavioural self-test) does NOT trigger it, so the env requirements below are
# asserted here rather than at file scope.
main() {
  : "${CANDIDATE_IMAGE_DIGEST:?G3 producer requires CANDIDATE_IMAGE_DIGEST}"
  bash "${here}/../validate-digest.sh" "${CANDIDATE_IMAGE_DIGEST}" image
  : "${G3_EVIDENCE_DIR:?G3 producer requires G3_EVIDENCE_DIR}"
  mkdir -p "${G3_EVIDENCE_DIR}" "${G3_EVIDENCE_DIR}/raw"

  g3_install_cleanup
  local fail=0 row engine label image port
  for row in "${MATRIX[@]}"; do
    IFS='|' read -r engine label image port <<<"${row}"
    echo "=== G3 producer: ${engine} ${label} (${image}) against candidate ${CANDIDATE_IMAGE_DIGEST} ==="
    produce_leg "${engine}" "${label}" "${image}" "${port}" || { echo "G3 producer: FATAL — ${engine} ${label} could not be qualified" >&2; fail=1; }
  done

  echo "=== G3 producer: clickhouse-replicated 24.8 (real keeper+ch1+ch2 cluster) ==="
  produce_replicated_clickhouse || { echo "G3 producer: FATAL — replicated ClickHouse could not be qualified" >&2; fail=1; }

  [ "${fail}" = 0 ] || { echo "G3 producer: one or more required legs could not execute against the candidate" >&2; exit 1; }
  echo "G3 producer: fully-verified evidence written to ${G3_EVIDENCE_DIR} for all required legs (incl. replicated ClickHouse); raw artifacts under ${G3_EVIDENCE_DIR}/raw/"
}

# Run main only on direct execution; a sourced library defines functions only.
if [ "${BASH_SOURCE[0]}" = "${0}" ]; then
  main "$@"
fi
