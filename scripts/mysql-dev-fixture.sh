#!/usr/bin/env bash
#
# mysql-dev-fixture.sh — the reproducible, version-controlled MySQL test
# environment for the MySQL live qualification.
#
# Brings up a REAL MySQL server: the PINNED official MySQL Dev Image (by digest,
# never a float tag) seeded by examples/mysql-init.sql (read-only signals_ro with
# SELECT,PROCESS per specifications/mysql-grants.md + deterministic schema +
# workload). Environment bring-up ONLY (up/down); collection + export
# qualification is driven by the NORMAL cmd/signals daemon via
# scripts/mysql-live-qual.sh.
#
#   bash scripts/mysql-dev-fixture.sh up     # start pinned image + seed
#   bash scripts/mysql-dev-fixture.sh down   # tear down
#
# Prerequisites: docker. No cloud, no AWS.

set -euo pipefail

# --- Pinned Dev Image (NEVER float a tag) ------------------------------------
# mysql:8.4; pinned by digest so a clean machine pulls the exact same bytes.
# #647: MYSQL_IMAGE + EXPECTED_VERSION_PREFIX may be overridden so the CI matrix
# can drive this fixture per pinned MySQL line (mirrors the MariaDB fixture).
MYSQL_IMAGE="${MYSQL_IMAGE:-mysql@sha256:76f0358884cb92d9a086d24e5671c38048d3fef40f2588703d73eb55392d6b69}"
EXPECTED_VERSION_PREFIX="${EXPECTED_VERSION_PREFIX:-8.}"

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
INIT_SQL="${REPO_ROOT}/examples/mysql-init.sql"

# Dedicated container name so a developer's own MySQL container is never touched.
CONTAINER="${MYSQL_FIXTURE_CONTAINER:-mysql-dev-fixture}"
ROOT_PW="dev-root-pw"
HOST_PORT="${MYSQL_FIXTURE_PORT:-3306}"

say() { printf '>> %s\n' "$*"; }
die() { printf 'ERROR: %s\n' "$*" >&2; exit 1; }

# The first-boot server can answer VERSION() over its temporary socket.
# Use the final TCP endpoint for both the probe and the single seed. Docker
# forwards the named variables from the environment, keeping them off argv.
mysql_tcp() {
  MYSQL_PWD="${ROOT_PW}" docker exec -i -e MYSQL_PWD "${CONTAINER}" \
    mysql --protocol=TCP -h127.0.0.1 -P3306 -uroot "$@"
}

cmd_up() {
  [ -f "${INIT_SQL}" ] || die "seed not found: ${INIT_SQL}"
  # #588: never silently remove a container this script did not create. If the
  # dedicated name is taken, refuse and tell the operator to run `down` — we only
  # ever delete it from cmd_down (explicit teardown).
  if [ -n "$(docker ps -aq -f "name=^${CONTAINER}$" 2>/dev/null)" ]; then
    die "container ${CONTAINER} already exists — run '$0 down' first (refusing to remove a container this script did not create)"
  fi
  say "starting pinned MySQL Dev Image"
  # #647: raise the server digest-length caps above Signals' 4096-byte cap so the
  # long adversarial statement produces a DIGEST_TEXT that actually exceeds the
  # cap, exercising Signals' truncation live (the server otherwise caps DIGEST_TEXT
  # at performance_schema_max_digest_length, default 1024).
  MYSQL_ROOT_PASSWORD="${ROOT_PW}" docker run -d --name "${CONTAINER}" -e MYSQL_ROOT_PASSWORD \
    -p "127.0.0.1:${HOST_PORT}:3306" "${MYSQL_IMAGE}" \
    --max-digest-length=8192 --performance-schema-max-digest-length=8192 >/dev/null
  say "waiting for MySQL to accept connections"
  local ok="" ver=""
  for _ in $(seq 1 90); do
    if ver="$(mysql_tcp -N -B -e "SELECT VERSION()" </dev/null 2>/dev/null | tr -d '[:space:]')" && [ -n "${ver}" ]; then
      ok=1
      break
    fi
    sleep 2
  done
  [ -n "${ok}" ] || { docker logs "${CONTAINER}" 2>&1 | tail -30; die "MySQL did not become ready"; }
  case "${ver}" in
    ${EXPECTED_VERSION_PREFIX}*) say "MySQL ready: VERSION()=${ver}" ;;
    *) die "unexpected MySQL version '${ver}' (want ${EXPECTED_VERSION_PREFIX}x from the pinned image)" ;;
  esac
  say "applying deterministic seed (user + grants + schema + seed + workload)"
  if ! mysql_tcp < "${INIT_SQL}"; then
    die "seed failed — required setup SQL did not apply cleanly (see errors above)"
  fi
  say "seed applied — MySQL ${ver} ready on 127.0.0.1:${HOST_PORT}"
}

cmd_down() {
  say "tearing down ${CONTAINER}"
  docker rm -f "${CONTAINER}" >/dev/null 2>&1 || true
}

case "${1:-}" in
  up)   cmd_up ;;
  down) cmd_down ;;
  *)    die "usage: $0 {up|down}" ;;
esac
