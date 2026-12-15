#!/usr/bin/env bash
#
# Post-build smoke against the BUILT container image (Release Protocol
# Gate A step 4: "smoke the built artifact, not only source").
#
# Umbrella: Elevarq/elevarq-website#529 (green CI != working deploy).
# Child:    Elevarq/Signals#421 (Control 3 — post-deploy smoke vs the
#           live built artifact). Spec: specifications/built-image-smoke.md.
#
# What this proves that source-level `go test` cannot: the actual image
# — its entrypoint, baked binaries, non-root user, /data volume perms and
# runtime config wiring — can connect to a real PostgreSQL, run a real
# collection cycle end to end, and produce a non-empty, well-formed
# snapshot ZIP. A broken Dockerfile/entrypoint/permission that every
# green source test misses fails HERE, before publish.
#
# Self-contained: no cloud, no AWS. Spins an ephemeral PostgreSQL with the
# repo's representative seed (examples/init.sql), runs the image against it,
# and asserts a snapshot is produced. Everything is torn down on exit.
#
# Usage:
#   SIGNALS_SMOKE_IMAGE=signals:smoke bash scripts/smoke-built-image.sh
#   bash scripts/smoke-built-image.sh signals:smoke
#
# The caller (CI/release) is responsible for building/loading the image
# and passing its reference; this script never builds the image itself, so
# it smokes exactly the artifact under test.

set -euo pipefail

IMAGE="${1:-${SIGNALS_SMOKE_IMAGE:-}}"
if [ -z "${IMAGE}" ]; then
  echo "smoke: no image reference given (set SIGNALS_SMOKE_IMAGE or pass as \$1)" >&2
  exit 2
fi

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
INIT_SQL="${REPO_ROOT}/examples/init.sql"
if [ ! -f "${INIT_SQL}" ]; then
  echo "smoke: representative seed not found at ${INIT_SQL}" >&2
  exit 2
fi

# Unique names so parallel/repeated runs never collide.
SUFFIX="$$"
NET="signals-smoke-net-${SUFFIX}"
PG="signals-smoke-pg-${SUFFIX}"
APP="signals-smoke-app-${SUFFIX}"
WORKDIR="$(mktemp -d)"

# Dev-only placeholder token: 39 chars, passes the #135 strength validator
# under SIGNALS_ENV=dev; obviously not a real secret.
TOKEN="dev-local-only-replace-in-prod-32chars"
PG_PASSWORD="monitor_pass"   # matches the `signals` role in examples/init.sql

cleanup() {
  local ec=$?
  echo "----- signals container logs (tail) -----"
  docker logs "${APP}" 2>&1 | tail -40 || true
  docker rm -f "${APP}" "${PG}" >/dev/null 2>&1 || true
  docker network rm "${NET}" >/dev/null 2>&1 || true
  rm -rf "${WORKDIR}" || true
  exit "${ec}"
}
trap cleanup EXIT

echo "smoke: image under test = ${IMAGE}"
docker network create "${NET}" >/dev/null

# --- Ephemeral PostgreSQL with the representative seed --------------------
# pg_stat_statements is preloaded so init.sql's CREATE EXTENSION works and
# the pgss collectors have a view to read (mirrors examples/docker-compose.yml).
echo "smoke: starting PostgreSQL"
docker run -d --name "${PG}" --network "${NET}" \
  -e POSTGRES_PASSWORD=postgres_pass \
  -e POSTGRES_DB=postgres \
  -v "${INIT_SQL}:/docker-entrypoint-initdb.d/init.sql:ro" \
  "${SIGNALS_SMOKE_PG_IMAGE:-postgres:16-alpine}" \
  -c shared_preload_libraries=pg_stat_statements >/dev/null

echo "smoke: waiting for PostgreSQL to accept connections"
for i in $(seq 1 60); do
  if docker exec "${PG}" pg_isready -U postgres >/dev/null 2>&1; then
    break
  fi
  [ "${i}" -eq 60 ] && { echo "smoke: PostgreSQL never became ready" >&2; exit 1; }
  sleep 2
done
# init.sql runs asynchronously on first boot; wait until the monitoring role
# it creates actually exists before pointing the collector at it.
for i in $(seq 1 30); do
  if docker exec "${PG}" psql -U postgres -tAc \
       "SELECT 1 FROM pg_roles WHERE rolname='signals'" 2>/dev/null | grep -q 1; then
    break
  fi
  [ "${i}" -eq 30 ] && { echo "smoke: seed role 'signals' never appeared" >&2; exit 1; }
  sleep 2
done

# --- The built image, pointed at that PostgreSQL -------------------------
echo "smoke: starting Signals from the built image"
docker run -d --name "${APP}" --network "${NET}" \
  -e SIGNALS_ENV=dev \
  -e SIGNALS_TARGET_HOST="${PG}" \
  -e SIGNALS_TARGET_PORT=5432 \
  -e SIGNALS_TARGET_USER=signals \
  -e SIGNALS_TARGET_DBNAME=postgres \
  -e SIGNALS_TARGET_PASSWORD_ENV=PG_PASSWORD \
  -e PG_PASSWORD="${PG_PASSWORD}" \
  -e SIGNALS_API_TOKEN="${TOKEN}" \
  -e SIGNALS_LISTEN_ADDR=0.0.0.0:8081 \
  -e SIGNALS_ALLOW_INSECURE_PG_TLS=true \
  -e SIGNALS_POLL_INTERVAL=1m \
  "${IMAGE}" >/dev/null

echo "smoke: waiting for the collector API /health"
for i in $(seq 1 60); do
  if docker exec "${APP}" wget -qO /dev/null http://127.0.0.1:8081/health 2>/dev/null; then
    break
  fi
  if [ "$(docker inspect -f '{{.State.Running}}' "${APP}" 2>/dev/null)" != "true" ]; then
    echo "smoke: container exited before becoming healthy" >&2; exit 1
  fi
  [ "${i}" -eq 60 ] && { echo "smoke: /health never became ready" >&2; exit 1; }
  sleep 2
done

# --- #951 release-identity gate: the BUILT image must report the INJECTED
# version, not the un-injected `dev`/`unknown` fallback. This is the assertion
# candidate #7 lacked: the staged build dropped the VERSION build-arg, so the
# baked binary reported `dev` across the CLI, /readyz and the SIGNED manifest,
# and nothing caught it before promotion. `signalsctl version` prints
# "signalsctl <version> (<commit>) built <date>" (cmd/signalsctl/main.go:81).
echo "smoke: verifying built-image release identity"
ver_out="$(docker exec "${APP}" signalsctl version)"
echo "smoke: ${ver_out}"
reported="$(printf '%s' "${ver_out}" | awk '{print $2}')"
if [ -z "${reported}" ] || [ "${reported}" = "dev" ] || [ "${reported}" = "unknown" ]; then
  echo "smoke: FAIL - built image reports un-injected version '${reported}' (#951: VERSION build-arg not baked)" >&2
  exit 1
fi
if [ -n "${SIGNALS_SMOKE_EXPECT_VERSION:-}" ] && [ "${reported}" != "${SIGNALS_SMOKE_EXPECT_VERSION}" ]; then
  echo "smoke: FAIL - built image version '${reported}' != expected '${SIGNALS_SMOKE_EXPECT_VERSION}'" >&2
  exit 1
fi
echo "smoke: release identity OK - reports '${reported}' (not dev/unknown)"

# #951 identity surface - OCI image label (release build sets it via metadata-action;
# ci.yml BIS sets it on the local build). Asserted only when an expected version is
# pinned, so a bare local build without the label does not break the smoke.
if [ -n "${SIGNALS_SMOKE_EXPECT_VERSION:-}" ]; then
  label_ver="$(docker image inspect "${IMAGE}" --format '{{index .Config.Labels "org.opencontainers.image.version"}}' 2>/dev/null || true)"
  if [ "${label_ver}" != "${SIGNALS_SMOKE_EXPECT_VERSION}" ]; then
    echo "smoke: FAIL - OCI image label org.opencontainers.image.version='${label_ver}' != expected '${SIGNALS_SMOKE_EXPECT_VERSION}'" >&2
    exit 1
  fi
  echo "smoke: identity surface OCI label version='${label_ver}' OK"
fi

# --- Exercise the real collect -> export path ----------------------------
echo "smoke: forcing a collection cycle"
docker exec -e SIGNALS_API_TOKEN="${TOKEN}" "${APP}" signalsctl collect now --force

echo "smoke: collector status"
docker exec -e SIGNALS_API_TOKEN="${TOKEN}" "${APP}" signalsctl status

echo "smoke: exporting a snapshot"
docker exec -e SIGNALS_API_TOKEN="${TOKEN}" "${APP}" \
  signalsctl export --output /data/snapshot.zip

# --- Assert a non-empty, well-formed snapshot ----------------------------
docker exec "${APP}" sh -c 'test -s /data/snapshot.zip' \
  || { echo "smoke: snapshot.zip is missing or empty" >&2; exit 1; }

docker cp "${APP}:/data/snapshot.zip" "${WORKDIR}/snapshot.zip" >/dev/null
if command -v unzip >/dev/null 2>&1; then
  LISTING="$(unzip -l "${WORKDIR}/snapshot.zip")"
  echo "${LISTING}"
  echo "${LISTING}" | grep -q 'metadata.json' \
    || { echo "smoke: snapshot missing metadata.json" >&2; exit 1; }
  # R006/R125: every emitted ZIP carries a collector_status.json payload; its
  # presence is what distinguishes a real run from a false-clean export.
  echo "${LISTING}" | grep -q 'collector_status.json' \
    || { echo "smoke: snapshot missing collector_status.json" >&2; exit 1; }
  # #951 identity surfaces IN the snapshot: metadata.json AND the Ed25519-SIGNED
  # manifest.json must carry the SAME injected signals_version the binary reports —
  # never `dev`. The signed-manifest surface is the one that made candidate #7's
  # `dev` tamper-evident-but-wrong (export.go:757 metadata; export.go:399 manifest).
  snapx="$(mktemp -d)"
  unzip -o -q "${WORKDIR}/snapshot.zip" -d "${snapx}"
  for surface in metadata.json manifest.json; do
    sf="$(find "${snapx}" -name "${surface}" -print -quit)"
    [ -n "${sf}" ] || { echo "smoke: snapshot missing ${surface} (release-identity surface #951)" >&2; rm -rf "${snapx}"; exit 1; }
    sv="$(grep -oE '"signals_version"[[:space:]]*:[[:space:]]*"[^"]*"' "${sf}" | head -1 | sed -E 's/.*:[[:space:]]*"([^"]*)".*/\1/')"
    if [ -z "${sv}" ] || [ "${sv}" = "dev" ] || [ "${sv}" = "unknown" ]; then
      echo "smoke: FAIL - ${surface} signals_version='${sv}' is the un-injected fallback (#951)" >&2; rm -rf "${snapx}"; exit 1
    fi
    if [ "${sv}" != "${reported}" ]; then
      echo "smoke: FAIL - ${surface} signals_version='${sv}' != CLI-reported '${reported}' (identity-surface drift)" >&2; rm -rf "${snapx}"; exit 1
    fi
    echo "smoke: identity surface ${surface} signals_version='${sv}' OK (matches CLI, not dev)"
  done
  rm -rf "${snapx}"
else
  echo "smoke: unzip unavailable; asserted non-empty snapshot only"
fi

echo "smoke: PASSED — built image collected against real PostgreSQL and produced a snapshot"
