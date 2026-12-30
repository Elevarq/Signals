#!/usr/bin/env bash
# installer-e2e.sh — #1021 native-Linux end-to-end acceptance for the customer
# install mechanism (customer-install-mechanism.md, #1016), executing
# TC-CIM-01..07 from specifications/customer-install-mechanism.acceptance.md
# against a LOCALLY BUILT Signals image on a native-Linux Docker Engine.
#
# Why native Linux is mandatory: Docker Desktop for Mac maps bind-mount
# ownership and MASKS the exact permission reality this spec exists for (a
# non-root uid-10001 container cannot read a root/customer-owned 0600 bind
# mount, nor write a root-owned directory). The prior install acceptance
# falsely passed on macOS; this harness therefore refuses to run anywhere but
# Linux.
#
# What is driven: the REAL customer artifacts, exactly as a customer uses them —
# `deploy/standalone/signals-install.sh` copied into an install directory with a
# customer-authored `config.yaml` (customer-config-facade.md schema) next to it.
# The "customer" issues NO chown and NO chmod at any point. Steps that require
# root are strictly TEST-INFRASTRUCTURE (fixture TLS key ownership for the
# database containers; constructing the root-owned NEGATIVE fixtures of
# TC-CIM-04/05) and are labelled as such — they are never part of the customer
# install flow under test.
#
# Scenario: 2 PostgreSQL + 1 MySQL TLS-enabled fixture targets with a private
# CA (the facade defaults every target to sslmode=verify-full, so those
# fixtures MUST speak TLS with a certificate whose SAN covers the configured
# host), PLUS 1 plaintext PostgreSQL fixture configured with the explicit
# per-target `tls: false` opt-out (CCF-R009, #1028) — the mixed TLS/non-TLS
# customer config. The opt-out leg additionally asserts the daemon's startup
# security warning, and a dedicated no-downgrade leg proves a DEFAULT
# (verify-full) target pointed at the plaintext fixture FAILS collection.
# Networking: the installer's generated Compose project defines no network, so
# the fixtures publish their ports on the HOST's primary IP and config.yaml
# addresses them as <host-ip>:<high-port>; the server certificate carries that
# IP as a SAN. High host ports only — never 8080/8443.
#
# Leg order: the NEGATIVES run FIRST against a pristine environment (TC-CIM-04,
# TC-CIM-05 — a failed preflight must stop BEFORE anything is started or
# provisioned), then the happy path (TC-CIM-01/02/03), then day-2 operations
# (TC-CIM-06), the CCF-R009 no-downgrade negative (TC-CCF-11: a verify-full
# target against the plaintext fixture must FAIL collection), and the
# cross-uid consumer (TC-CIM-07).
#
# WAVE 2 (#1039, epic #1014) — the multi-identity matrix, appended after the
# default-identity flow (database fixtures are reused; the default deployment
# and its volumes are torn down first):
#   TC-RID-E2E-PlainCompose   — the SHIPPED no-installer compose path
#     (deploy/standalone/docker-compose.yml + .env, RID-R008/#1038): customer
#     artifacts + the DOCUMENTED commands only (credential one-shots + the
#     `--profile init` exchange-init one-shot ARE the storage setup; the
#     exchange starts UNPREPARED as a plain `mkdir`), init idempotence proven
#     by a second run over a marker file, default identity 10001+2000,
#     clean collections for all 4 targets, ZIP 0640 group 2000, cross-uid
#     consumer read via group_add only.
#   TC-RID-E2E-CustomIdentity — the WHOLE install flow at CUSTOM knobs
#     (SIGNALS_UID=4242 SIGNALS_GID=4250 ELEVARQ_SHARE_GID=7700, RID-R002/
#     R005/R007). Storage starts UNPREPARED; the ONLY preparation is the
#     DOCUMENTED new-directory procedure (install -d -m 2770 -g <share-gid>).
#     No [TEST-INFRA] chown/chmod of the exchange — the docs are the literal
#     input. Asserts: uid 4242 process, /data + credentials provisioned for
#     4242, ZIP 0640 group 7700, consumer (uid 12345, group_add 7700) reads,
#     unzips AND rename-retires (directory group-write, RID-R003).
#   TC-RID-E2E-ExistingDir    — PRE-EXISTING customer storage owned by a
#     fixture service account (3000:3000, creating it IS the test-infra Given)
#     granted via the DOCUMENTED zero-ownership-touch ACL procedure
#     (setfacl -m/-dm g:<share-gid>:rwx); collection + export + consumer read
#     proven with ownership UNCHANGED (stat before/after).
#   TC-RID-E2E-PersistenceCustom — container recreation (up --force-recreate)
#     AND a Docker ENGINE restart under the CUSTOM identity: unattended
#     return, anchored clean collections, same instance identity, exports +
#     credentials persisted (empty-stdin re-up, no re-prompt).
# Check the actual daemon umask in /proc and verify published modes.
#
# Usage on a disposable Linux VM only: SIGNALS_DISPOSABLE_HOST=true installer-e2e.sh [IMAGE_REF]     (or SIGNALS_IMAGE=<ref>)
# The image is the locally built, source-traceable candidate (ci.yml builds it
# with `docker build` exactly like built-image-smoke). Fail-closed if missing.
#
# Contract facts verified against the repo at this commit:
#   - installer verbs / preflight / provisioning: deploy/standalone/
#     signals-install.sh (SIGNALS_IMAGE override; selected-identity preflight
#     probes -u ${SIGNALS_UID}:${SIGNALS_GID} --group-add ${ELEVARQ_SHARE_GID},
#     defaults 10001:10001 + 2000;
#     per-missing-credential prompt via `IFS= read -r` on stdin — in a non-tty
#     the stty calls are best-effort no-ops, so passwords are fed by piping
#     one line per prompt; credentials volume `signals-credentials`;
#     generated ${install_dir}/.signals/docker-compose.yml publishing
#     127.0.0.1:8081 and running the image's own non-root uid 10001).
#   - facade: internal/config/customer.go (credential ref defaults to the
#     database name -> /run/signals/credentials/<ref>; sslmode pinned
#     verify-full; export_directory -> scheduled per-cycle export).
#   - scheduled export: internal/export/scheduled.go (one
#     `<instance>-t<targetID>-<ts>.zip` per target per cycle, forced 0640 —
#     group-read via the share group inherited from the setgid exchange dir
#     (revised SAR-R002 / RID-R003, #1036); unbounded by default).
#   - logs: SIGNALS_LOG_JSON=true -> slog JSON; per-target audit event
#     `collection_completed` carries target/status/collectors_failed
#     (internal/collector/collector.go, internal/safety/audit.go); the
#     collector-start line carries the effective interval.
#   - /readyz is auth-exempt; /status requires the (auto-generated, unknown to
#     the harness) bearer token — so collection coverage is asserted from the
#     CUSTOMER-OBSERVABLE surfaces: per-target export ZIPs in the customer's
#     export_directory + the daemon's JSON logs. IMPORTANT scope note: "no
#     collection => no export ZIP" holds ONLY for a target's FIRST-EVER
#     snapshot (TC-CIM-01). Once a snapshot is stored, the exporter re-delivers
#     the LATEST STORED snapshot after every cycle — even a failed one — under
#     a fresh export-time filename (internal/export/scheduled.go ExportLatest;
#     cmd/signals/main.go afterCycle). So ZIP growth is exporter LIVENESS, not
#     collection proof; collection proof is the anchored audit-log assert.
#   - db fixture readiness/provisioning: the #934 helpers in
#     jkl-db-readiness.sh (authenticated-TCP readiness; fail-loud
#     least-privilege provisioning: pg_monitor / SELECT,PROCESS).

set -euo pipefail

# ---------------------------------------------------------------------------
# Environment guards — native Linux + passwordless sudo (test infra only).
# ---------------------------------------------------------------------------
# This test restarts the Docker daemon. Never run on a shared workstation.
if [ "${SIGNALS_DISPOSABLE_HOST:-}" != true ]; then
  printf 'FAIL: installer-e2e restarts Docker and requires a dedicated disposable host (SIGNALS_DISPOSABLE_HOST=true).\n' >&2
  exit 1
fi
if [ "$(uname -s)" != "Linux" ]; then
  printf 'FAIL: installer-e2e requires a native-Linux Docker Engine (got %s).\n' "$(uname -s)" >&2
  printf 'macOS Docker Desktop masks the bind-mount ownership semantics under test.\n' >&2
  exit 1
fi

IMAGE="${1:-${SIGNALS_IMAGE:-}}"
if [ -z "${IMAGE}" ]; then
  printf 'FAIL: image ref required (arg 1 or SIGNALS_IMAGE) — the locally built candidate.\n' >&2
  exit 1
fi

if ! sudo -n true 2>/dev/null; then
  printf 'FAIL: passwordless sudo required (TEST INFRASTRUCTURE ONLY: fixture TLS key ownership + the root-owned negative fixtures of TC-CIM-04/05; never a customer step).\n' >&2
  exit 1
fi

# setfacl drives the DOCUMENTED existing-directory procedure of
# TC-RID-E2E-ExistingDir (INSTALL.md zero-ownership-touch path, #1039).
if ! command -v setfacl >/dev/null 2>&1; then
  printf 'FAIL: setfacl required (documented existing-storage ACL procedure under test). Install the acl package.\n' >&2
  exit 1
fi

# Reuse the #934-proven authenticated-TCP readiness + fail-loud provisioning
# helpers (same code path the mandatory jkl-db-readiness-selftest proves).
# shellcheck source=scripts/release-gates/ci-infra/jkl-db-readiness.sh
# shellcheck disable=SC1091
. "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/jkl-db-readiness.sh"

# ---------------------------------------------------------------------------
# Constants. High host ports only (never 8080/8443). The Signals API port
# (127.0.0.1:8081) is fixed by the artifact under test (the generated compose).
# ---------------------------------------------------------------------------
readonly PG1_PORT="35432"
readonly PG2_PORT="35433"
readonly PGL_PORT="35434"
readonly MYSQL_PORT="33306"
readonly API_BASE="http://127.0.0.1:8081"
readonly RUNTIME_UID="10001"
# The ONE configurable share group of the shared-storage contract
# (runtime-identity.md RID-R003, #1036) — the installer default.
readonly SHARE_GID="2000"
# Wave-2 (#1039) custom knobs: a customer-selected identity and share group
# that exist NOWHERE in the image or defaults — proving RID-R002/R007 at
# non-default values. The consumer uid is a third, unrelated identity.
readonly CUSTOM_UID="4242"
readonly CUSTOM_GID="4250"
readonly CUSTOM_SHARE_GID="7700"
readonly CONSUMER_UID="12345"
# The fixture "customer service account" that owns the PRE-EXISTING storage
# of TC-RID-E2E-ExistingDir (creating that dir IS the test-infra Given).
readonly FIXTURE_OWNER_UID="3000"
readonly CRED_VOLUME="signals-credentials"
readonly DATA_VOLUME="signals-data"
readonly PG1_C="sie2e-db-pg1"
readonly PG2_C="sie2e-db-pg2"
readonly PGL_C="sie2e-db-pglegacy"
readonly MYSQL_C="sie2e-db-mysql"
readonly BUSYBOX="busybox:1.37"

# Throwaway CI-only fixture credentials. The four MONITORING passwords are the
# TC-CIM-02 sweep subjects: unique per run so a grep hit is unambiguous, never
# echoed by this harness, and fed to the installer ONLY via stdin.
SUFFIX="$(date +%s)$$"
readonly PG_SUPER_PW="sie2e-super-${SUFFIX}"
readonly MYSQL_ROOT_PW="sie2e-root-${SUFFIX}"
readonly PW_PG1="tc-cim-secret-pg-primary-${SUFFIX}"
readonly PW_PG2="tc-cim-secret-pg-analytics-${SUFFIX}"
readonly PW_PGL="tc-cim-secret-pg-legacy-${SUFFIX}"
readonly PW_MYSQL="tc-cim-secret-mysql-reporting-${SUFFIX}"
readonly PW_PG1_ROTATED="tc-cim-rotated-pg-primary-${SUFFIX}"

WORK="$(mktemp -d)"
readonly WORK
readonly INSTALL_DIR="${WORK}/install"
readonly EXPORT_DIR="${WORK}/exports"
readonly CA_DIR="${WORK}/customer-ca"
readonly CA_FILE="${CA_DIR}/db-ca.pem"
readonly TLS_DIR="${WORK}/fixture-tls"
readonly TSCRIPT_DIR="${WORK}/transcripts"
readonly LOCKED_EXPORT_DIR="${WORK}/exports-locked"
readonly LOCKED_CA="${WORK}/ca-locked.pem"
readonly COMPOSE="${INSTALL_DIR}/.signals/docker-compose.yml"
readonly CONFIG="${INSTALL_DIR}/config.yaml"
# Wave-2 (#1039) storage + project locations.
readonly PLAIN_DIR="${WORK}/plain-compose"
readonly PLAIN_EXCHANGE="${WORK}/plain-exchange"
readonly PLAIN_PROJECT="sie2e-plain"
readonly CUSTOM_EXPORT_DIR="${WORK}/exports-custom"
readonly EXISTING_DIR="${WORK}/exports-existing"

# ACTIVE_EXPORT_DIR is the exchange directory the CURRENT leg delivers to —
# the default-identity flow uses EXPORT_DIR; wave-2 legs repoint it. All ZIP
# helpers read it (via sudo: the existing-dir fixture is 0750 service-account
# owned, so harness OBSERVATION needs root — the product/consumer never does).
ACTIVE_EXPORT_DIR="${EXPORT_DIR}"

# The compose project the observability helpers address (signals_cid, logs).
# Default: the installer's generated project; the plain-compose leg repoints
# it to the shipped deploy/standalone project and restores it afterwards.
SIGNALS_COMPOSE_ARGS=(-f "${COMPOSE}")

# Identity env the installer is invoked with. Empty = the installer defaults
# (10001:10001 + 2000); the wave-2 custom legs set the non-default knobs.
E2E_IDENTITY_ENV=()

HOST_IP="$(hostname -I | awk '{print $1}')"
readonly HOST_IP
if [ -z "${HOST_IP}" ]; then
  printf 'FAIL: could not determine the host primary IP (hostname -I).\n' >&2
  exit 1
fi

# ---------------------------------------------------------------------------
# Logging / assertions — fail loud with the failing TC id, never fake success.
# ---------------------------------------------------------------------------
log()  { printf '\n=== %s ===\n' "$*"; }
info() { printf '  %s\n' "$*"; }
die()  { printf '\nFAIL: %s\n' "$*" >&2; exit 1; }

assert_eq() {
  # assert_eq <actual> <expected> <message>
  if [ "$1" != "$2" ]; then
    die "$3 (got '$1', want '$2')"
  fi
  info "OK: $3 ('$1')"
}

assert_ge() {
  # assert_ge <actual> <min> <message>
  if [ "$1" -lt "$2" ]; then
    die "$3 (got '$1', want >= '$2')"
  fi
  info "OK: $3 ('$1' >= '$2')"
}

assert_grep() {
  # assert_grep <pattern(fixed)> <file> <message>
  # `--` ends option parsing: a pattern starting with `-` (e.g. a YAML list
  # item like `- "7700"`) is otherwise read as grep OPTIONS (rc=2, reported as
  # not-found) — exactly how the first CI run of the identity matrix failed.
  if ! grep -qF -- "$1" "$2"; then
    die "$3 (pattern '$1' not found in $2)"
  fi
  info "OK: $3"
}

assert_not_grep() {
  # assert_not_grep <pattern(fixed)> <file> <message>
  if grep -qF "$1" "$2"; then
    die "$3 (pattern '$1' FOUND in $2)"
  fi
}

owner_mode() { stat -c '%u:%g:%a' "$1"; }

# ---------------------------------------------------------------------------
# Cleanup — diagnostics on failure first, then leave nothing behind.
# ---------------------------------------------------------------------------
cleanup() {
  local rc=$?
  log "Cleanup (rc=${rc})"
  if [ "${rc}" -ne 0 ]; then
    echo "=== diagnostics: Signals daemon log (tail) ===" >&2
    if [ -f "${COMPOSE}" ]; then
      docker compose -f "${COMPOSE}" logs --no-color --tail 120 signals >&2 2>&1 || true
    fi
    echo "=== diagnostics: containers ===" >&2
    docker ps -a >&2 2>&1 || true
    echo "=== diagnostics: fixture logs (tail) ===" >&2
    docker logs --tail 40 "${PG1_C}" >&2 2>&1 || true
    docker logs --tail 40 "${MYSQL_C}" >&2 2>&1 || true
  fi
  if [ -f "${COMPOSE}" ]; then
    docker compose -f "${COMPOSE}" down >/dev/null 2>&1 || true
  fi
  if [ -f "${PLAIN_DIR}/docker-compose.yml" ] && [ -f "${PLAIN_DIR}/compose.bind.yaml" ]; then
    docker compose -p "${PLAIN_PROJECT}" --project-directory "${PLAIN_DIR}" \
      -f "${PLAIN_DIR}/docker-compose.yml" -f "${PLAIN_DIR}/compose.bind.yaml" down -v >/dev/null 2>&1 || true
  fi
  docker rm -f "${PG1_C}" "${PG2_C}" "${PGL_C}" "${MYSQL_C}" >/dev/null 2>&1 || true
  docker volume rm "${CRED_VOLUME}" "${DATA_VOLUME}" >/dev/null 2>&1 || true
  docker volume rm "${PLAIN_PROJECT}_signals-data" "${PLAIN_PROJECT}_signals-exchange" "${PLAIN_PROJECT}_signals-config" >/dev/null 2>&1 || true
  sudo rm -rf "${WORK:?}" >/dev/null 2>&1 || true
  if [ "${rc}" -ne 0 ]; then
    printf '\ninstaller-e2e.sh FAILED (rc=%s)\n' "${rc}" >&2
  fi
  exit "${rc}"
}

# ---------------------------------------------------------------------------
# Pristine-environment guard: the installer uses FIXED named volumes; a
# leftover from a previous run would contaminate the credential assertions.
# ---------------------------------------------------------------------------
assert_pristine() {
  local v existing
  # List once, fail on daemon errors and compare exact names. Include stopped
  # containers and project labels so "down" cannot adopt unrelated projects.
  unset COMPOSE_PROJECT_NAME COMPOSE_FILE
  existing="$(docker volume ls -q)"
  for v in "${CRED_VOLUME}" "${DATA_VOLUME}" "${PLAIN_PROJECT}_signals-data" "${PLAIN_PROJECT}_signals-exchange" "${PLAIN_PROJECT}_signals-config"; do
    if grep -Fxq -- "$v" <<<"$existing"; then
      die "pre-existing Docker volume $v — refusing to run on a non-pristine engine"
    fi
  done
  existing="$(docker ps -a --format '{{.Names}}\n{{.Label "com.docker.compose.project"}}')"
  existing+=$'\n'"$(docker network ls --format '{{.Name}}\n{{.Label "com.docker.compose.project"}}')"
  for v in "${PG1_C}" "${PG2_C}" "${PGL_C}" "${MYSQL_C}" "${PLAIN_PROJECT}" signals signals_default "${PLAIN_PROJECT}_default"; do
    if grep -Fxq -- "$v" <<<"$existing"; then
      die "pre-existing Docker resource $v — refusing to run on a non-pristine engine"
    fi
  done
}

# ---------------------------------------------------------------------------
# TEST INFRASTRUCTURE: private CA + TLS server certs for the fixtures.
# The facade pins sslmode=verify-full, so the server certificate must carry
# the configured host (the host IP) as a SAN.
# ---------------------------------------------------------------------------
make_tls_fixtures() {
  log "TEST INFRA: generate private CA + fixture server certs (SAN IP:${HOST_IP})"
  mkdir -p "${TLS_DIR}" "${CA_DIR}"
  openssl req -x509 -newkey rsa:2048 -nodes -days 2 \
    -keyout "${TLS_DIR}/ca.key" -out "${TLS_DIR}/ca.crt" \
    -subj "/CN=Signals installer-e2e test CA" >/dev/null 2>&1
  openssl req -newkey rsa:2048 -nodes \
    -keyout "${TLS_DIR}/server.key" -out "${TLS_DIR}/server.csr" \
    -subj "/CN=${HOST_IP}" >/dev/null 2>&1
  printf 'subjectAltName=IP:%s,DNS:localhost\n' "${HOST_IP}" > "${TLS_DIR}/san.ext"
  openssl x509 -req -in "${TLS_DIR}/server.csr" \
    -CA "${TLS_DIR}/ca.crt" -CAkey "${TLS_DIR}/ca.key" -CAcreateserial \
    -out "${TLS_DIR}/server.crt" -days 2 -extfile "${TLS_DIR}/san.ext" >/dev/null 2>&1

  # Per-engine key copies with the ownership each server process demands —
  # TEST INFRASTRUCTURE on fixture files (postgres:16-alpine runs as uid 70,
  # mysql:8.0 as uid 999), never a customer path.
  cp "${TLS_DIR}/server.key" "${TLS_DIR}/pg-server.key"
  cp "${TLS_DIR}/server.key" "${TLS_DIR}/mysql-server.key"
  sudo chown 70:70 "${TLS_DIR}/pg-server.key"
  sudo chmod 600 "${TLS_DIR}/pg-server.key"
  sudo chown 999:999 "${TLS_DIR}/mysql-server.key"
  sudo chmod 600 "${TLS_DIR}/mysql-server.key"

  # The CUSTOMER's CA file: a plain customer-owned, world-readable copy — the
  # TC-CIM-01 Given. The customer issues no chown/chmod; 0644 is the umask
  # default for a copied cert.
  cp "${TLS_DIR}/ca.crt" "${CA_FILE}"
  info "customer CA at ${CA_FILE} ($(owner_mode "${CA_FILE}"))"
}

# ---------------------------------------------------------------------------
# Fixtures: 2 PostgreSQL + 1 MySQL, TLS-enabled, least-privilege monitoring
# roles, published on the HOST IP at high ports (reachable from the installer's
# Compose network via host routing).
# ---------------------------------------------------------------------------
start_databases() {
  log "Stand up fixture databases (2x TLS PostgreSQL + 1x TLS MySQL + 1x PLAINTEXT PostgreSQL)"
  docker run -d --name "${PG1_C}" \
    -e POSTGRES_PASSWORD="${PG_SUPER_PW}" -e POSTGRES_DB=postgres \
    -p "${HOST_IP}:${PG1_PORT}:5432" \
    -v "${TLS_DIR}/server.crt:/fixture-tls/server.crt:ro" \
    -v "${TLS_DIR}/pg-server.key:/fixture-tls/server.key:ro" \
    postgres:16-alpine \
    postgres -c shared_preload_libraries=pg_stat_statements \
      -c ssl=on -c ssl_cert_file=/fixture-tls/server.crt \
      -c ssl_key_file=/fixture-tls/server.key >/dev/null
  docker run -d --name "${PG2_C}" \
    -e POSTGRES_PASSWORD="${PG_SUPER_PW}" -e POSTGRES_DB=postgres \
    -p "${HOST_IP}:${PG2_PORT}:5432" \
    -v "${TLS_DIR}/server.crt:/fixture-tls/server.crt:ro" \
    -v "${TLS_DIR}/pg-server.key:/fixture-tls/server.key:ro" \
    postgres:16-alpine \
    postgres -c shared_preload_libraries=pg_stat_statements \
      -c ssl=on -c ssl_cert_file=/fixture-tls/server.crt \
      -c ssl_key_file=/fixture-tls/server.key >/dev/null
  # The PLAINTEXT legacy fixture (CCF-R009 opt-out target): NO ssl flags, NO
  # TLS mounts — postgres with ssl=off cannot negotiate TLS at all, which is
  # exactly what the no-downgrade leg needs on the other side.
  docker run -d --name "${PGL_C}" \
    -e POSTGRES_PASSWORD="${PG_SUPER_PW}" -e POSTGRES_DB=postgres \
    -p "${HOST_IP}:${PGL_PORT}:5432" \
    postgres:16-alpine \
    postgres -c shared_preload_libraries=pg_stat_statements -c ssl=off >/dev/null
  docker run -d --name "${MYSQL_C}" \
    -e MYSQL_ROOT_PASSWORD="${MYSQL_ROOT_PW}" \
    -p "${HOST_IP}:${MYSQL_PORT}:3306" \
    -v "${TLS_DIR}/ca.crt:/fixture-tls/ca.crt:ro" \
    -v "${TLS_DIR}/server.crt:/fixture-tls/server.crt:ro" \
    -v "${TLS_DIR}/mysql-server.key:/fixture-tls/server.key:ro" \
    mysql:8.0 \
    --ssl-ca=/fixture-tls/ca.crt --ssl-cert=/fixture-tls/server.crt \
    --ssl-key=/fixture-tls/server.key >/dev/null

  # #934 readiness: authenticated SQL over the real networked server.
  pg_server_ready "${PG1_C}" postgres "${PG_SUPER_PW}" 60 \
    || die "fixture ${PG1_C} never became ready"
  pg_server_ready "${PG2_C}" postgres "${PG_SUPER_PW}" 60 \
    || die "fixture ${PG2_C} never became ready"
  pg_server_ready "${PGL_C}" postgres "${PG_SUPER_PW}" 60 \
    || die "fixture ${PGL_C} never became ready"
  mysql_server_ready "${MYSQL_C}" root "${MYSQL_ROOT_PW}" 90 \
    || die "fixture ${MYSQL_C} never became ready"

  # #1040. Only database infrastructure exists at this point. The test
  # extracts the actual grant and Compose commands from the customer guide.
  # Freeze one internal kit independently of the guide test. The local image
  # is checked by image ID and is never pushed or presented as a release.
  export SIGNALS_TEST_KIT="${WORK}/standalone"
  mkdir "${SIGNALS_TEST_KIT}"
  (
    cd "${SIGNALS_TEST_KIT}"
    # CIM-R010 (#1182): the bundle is built from the canonical kit MANIFEST,
    # never an ad-hoc list — beta.7 shipped without DATABASES.md and
    # CONFIGURATION.md because assemblers restated the inventory by hand.
    # CHECKSUMS.txt coverage comes from the same read, so every member is
    # integrity-covered.
    # `|| [ -n ... ]` keeps a final unterminated MANIFEST line from being
    # silently dropped (read -r returns non-zero on it, so the last member
    # would vanish from both the bundle and its checksum).
    while IFS= read -r kit_file || [ -n "${kit_file}" ]; do
      case "${kit_file}" in ''|'#'*) continue ;; esac
      if [ "${kit_file}" = ".env.example" ]; then
        sed "s|^SIGNALS_IMAGE=.*|SIGNALS_IMAGE=${IMAGE}|" "${REPO_ROOT}/deploy/standalone/.env.example" > .env.example
      else
        cp "${REPO_ROOT}/deploy/standalone/${kit_file}" .
      fi
      sha256sum "${kit_file}" >> CHECKSUMS.txt
    done < "${REPO_ROOT}/deploy/standalone/MANIFEST"
  )
  python3 "${REPO_ROOT}/scripts/release-gates/ci-infra/customer-guide-test.py" \
    "${WORK}" "${IMAGE}" "${HOST_IP}" "${PG1_C}" "${PG2_C}" "${MYSQL_C}" \
    "${PG1_PORT}" "${PG2_PORT}" "${MYSQL_PORT}" "${TLS_DIR}/ca.crt"

  log "Provision least-privilege monitoring roles (#934 fail-loud helpers)"
  pg_provision_ro "${PG1_C}" postgres "${PG_SUPER_PW}" signals "${PW_PG1}" \
    || die "could not provision pg monitoring role on ${PG1_C}"
  pg_provision_ro "${PG2_C}" postgres "${PG_SUPER_PW}" signals "${PW_PG2}" \
    || die "could not provision pg monitoring role on ${PG2_C}"
  pg_provision_ro "${PGL_C}" postgres "${PG_SUPER_PW}" signals "${PW_PGL}" \
    || die "could not provision pg monitoring role on ${PGL_C}"
  mysql_provision_ro "${MYSQL_C}" root "${MYSQL_ROOT_PW}" signals_ro "${PW_MYSQL}" \
    || die "could not provision mysql monitoring account on ${MYSQL_C}"
  pg_verify_ro "${PG1_C}" signals "${PW_PG1}" postgres \
    || die "pg monitoring role cannot authenticate on ${PG1_C}"
  pg_verify_ro "${PG2_C}" signals "${PW_PG2}" postgres \
    || die "pg monitoring role cannot authenticate on ${PG2_C}"
  pg_verify_ro "${PGL_C}" signals "${PW_PGL}" postgres \
    || die "pg monitoring role cannot authenticate on ${PGL_C}"

  # Fixture content: pg_stat_statements + a small schema (lifted from the #947
  # clean-room), MySQL fixture db + table. Fail loud, never swallowed.
  local pg_sql
  pg_sql='CREATE EXTENSION IF NOT EXISTS pg_stat_statements;
CREATE TABLE IF NOT EXISTS customers (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  email text NOT NULL UNIQUE
);
INSERT INTO customers (email) VALUES ('"'"'a@example.com'"'"') ON CONFLICT DO NOTHING;'
  printf '%s\n' "${pg_sql}" | docker exec -i -e PGPASSWORD="${PG_SUPER_PW}" "${PG1_C}" \
    psql -h127.0.0.1 -p5432 -Upostgres -v ON_ERROR_STOP=1 >/dev/null
  printf '%s\n' "${pg_sql}" | docker exec -i -e PGPASSWORD="${PG_SUPER_PW}" "${PG2_C}" \
    psql -h127.0.0.1 -p5432 -Upostgres -v ON_ERROR_STOP=1 >/dev/null
  printf '%s\n' "${pg_sql}" | docker exec -i -e PGPASSWORD="${PG_SUPER_PW}" "${PGL_C}" \
    psql -h127.0.0.1 -p5432 -Upostgres -v ON_ERROR_STOP=1 >/dev/null
  printf '%s\n' \
    'CREATE DATABASE IF NOT EXISTS signals_fixture;' \
    'USE signals_fixture;' \
    'CREATE TABLE IF NOT EXISTS widgets (id INT PRIMARY KEY, name VARCHAR(64));' \
    "INSERT IGNORE INTO widgets (id, name) VALUES (1, 'alpha');" \
    | docker exec -i -e MYSQL_PWD="${MYSQL_ROOT_PW}" "${MYSQL_C}" mysql -uroot >/dev/null
  mysql_verify_ro "${MYSQL_C}" signals_ro "${PW_MYSQL}" signals_fixture \
    || die "mysql monitoring account cannot authenticate against signals_fixture"

  # TEST-INFRA sanity: prove each fixture is reachable FROM A CONTAINER at
  # ${HOST_IP}:<port> with verify-full/VERIFY_IDENTITY against the private CA
  # BEFORE blaming the product for a TLS/SAN/routing defect.
  log "TEST INFRA: verify fixture TLS endpoints (verify-full, container -> host IP)"
  docker run --rm -e PGPASSWORD="${PW_PG1}" \
    -v "${TLS_DIR}/ca.crt:/ca/ca.crt:ro" postgres:16-alpine \
    psql "host=${HOST_IP} port=${PG1_PORT} dbname=postgres user=signals sslmode=verify-full sslrootcert=/ca/ca.crt" \
    -tAc 'SELECT 1' >/dev/null \
    || die "fixture sanity: pg1 not reachable with verify-full at ${HOST_IP}:${PG1_PORT}"
  docker run --rm -e PGPASSWORD="${PW_PG2}" \
    -v "${TLS_DIR}/ca.crt:/ca/ca.crt:ro" postgres:16-alpine \
    psql "host=${HOST_IP} port=${PG2_PORT} dbname=postgres user=signals sslmode=verify-full sslrootcert=/ca/ca.crt" \
    -tAc 'SELECT 1' >/dev/null \
    || die "fixture sanity: pg2 not reachable with verify-full at ${HOST_IP}:${PG2_PORT}"
  docker run --rm -e MYSQL_PWD="${PW_MYSQL}" \
    -v "${TLS_DIR}/ca.crt:/ca/ca.crt:ro" mysql:8.0 \
    mysql -h"${HOST_IP}" -P"${MYSQL_PORT}" -usignals_ro \
    --ssl-mode=VERIFY_IDENTITY --ssl-ca=/ca/ca.crt \
    -D signals_fixture -N -e 'SELECT 1' >/dev/null \
    || die "fixture sanity: mysql not reachable with VERIFY_IDENTITY at ${HOST_IP}:${MYSQL_PORT}"
  # The legacy fixture must be reachable PLAINTEXT-ONLY: sslmode=disable
  # succeeds, sslmode=require fails (the server genuinely cannot speak TLS —
  # the precondition the CCF-R009 no-downgrade leg relies on).
  docker run --rm -e PGPASSWORD="${PW_PGL}" postgres:16-alpine \
    psql "host=${HOST_IP} port=${PGL_PORT} dbname=postgres user=signals sslmode=disable" \
    -tAc 'SELECT 1' >/dev/null \
    || die "fixture sanity: pg-legacy not reachable plaintext at ${HOST_IP}:${PGL_PORT}"
  if docker run --rm -e PGPASSWORD="${PW_PGL}" postgres:16-alpine \
    psql "host=${HOST_IP} port=${PGL_PORT} dbname=postgres user=signals sslmode=require" \
    -tAc 'SELECT 1' >/dev/null 2>&1; then
    die "fixture sanity: pg-legacy accepted a TLS connection — it must be plaintext-only"
  fi
  info "all three TLS fixtures + the plaintext-only legacy fixture verified from a container via ${HOST_IP}"
}

# ---------------------------------------------------------------------------
# The customer artifacts: the REAL installer + a facade config.yaml next to it.
# ---------------------------------------------------------------------------
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
readonly REPO_ROOT

setup_install_dir() {
  log "Set up the customer install directory (the REAL installer artifact)"
  mkdir -p "${INSTALL_DIR}" "${TSCRIPT_DIR}"
  cp "${REPO_ROOT}/deploy/standalone/signals-install.sh" "${INSTALL_DIR}/signals-install.sh"
  chmod +x "${INSTALL_DIR}/signals-install.sh"
  info "installer: ${INSTALL_DIR}/signals-install.sh (image under test: ${IMAGE})"
}

# write_config <export_directory> <ca_file> <collection_interval>
# The customer-config-facade.md schema, verbatim: defaults.ca_file,
# export_directory, databases[] (credential refs default to the names) —
# including the explicit per-target `tls: false` opt-out on pg-legacy
# (CCF-R009, #1028): mixed TLS and non-TLS targets in ONE config.yaml. The
# global defaults.ca_file deliberately coexists with the opted-out target
# (it must simply not apply to it — never a contradiction).
write_config() {
  local export_dir="$1" ca="$2" interval="$3" probe="${4:-}"
  cat >"${CONFIG}" <<EOF
defaults:
  ca_file: ${ca}
  collection_interval: ${interval}

export_directory: ${export_dir}

databases:
  - name: pg-primary
    engine: postgresql
    host: ${HOST_IP}
    port: ${PG1_PORT}
    database: postgres
    username: signals
  - name: pg-analytics
    engine: postgresql
    host: ${HOST_IP}
    port: ${PG2_PORT}
    database: postgres
    username: signals
  - name: mysql-reporting
    engine: mysql
    host: ${HOST_IP}
    port: ${MYSQL_PORT}
    database: signals_fixture
    username: signals_ro
  - name: pg-legacy
    engine: postgresql
    host: ${HOST_IP}
    port: ${PGL_PORT}
    database: postgres
    username: signals
    tls: false
EOF
  # The TEMPORARY no-downgrade probe (CCF-R009 negative): a DEFAULT target —
  # tls omitted, so the facade pins sslmode=verify-full — pointed at the
  # PLAINTEXT-ONLY fixture. Its collection MUST fail; a success would mean a
  # silent TLS->plaintext downgrade.
  if [ "${probe}" = "probe" ]; then
    cat >>"${CONFIG}" <<EOF
  - name: pg-downgrade-probe
    engine: postgresql
    host: ${HOST_IP}
    port: ${PGL_PORT}
    database: postgres
    username: signals
EOF
  fi
}

# The CCF-R009 security warning the daemon must log for the opted-out target —
# non-blocking: the daemon keeps starting and collecting. Keep this literal in
# sync with ValidateStrict (internal/config/config.go).
readonly TLS_OPTOUT_WARNING="TLS is explicitly disabled (tls: false in config.yaml)"

# run_installer <transcript> <verb...>  — run the installer AS THE CUSTOMER
# (no sudo, no chown, no chmod), capturing combined stdout+stderr. Stdin is the
# caller's (passwords are piped in by the caller; </dev/null elsewhere).
# Returns the installer's exit code.
run_installer() {
  local transcript="$1"
  shift
  local rc=0
  ( cd "${INSTALL_DIR}" && env SIGNALS_IMAGE="${IMAGE}" "${E2E_IDENTITY_ENV[@]}" ./signals-install.sh "$@" ) \
    >"${transcript}" 2>&1 || rc=$?
  return "${rc}"
}

# assert_nothing_started <tc>  — INV-CIM-04: a failed validation stops before
# starting and changes nothing: no generated state dir, no named volumes, no
# Signals container.
assert_nothing_started() {
  local tc="$1"
  if [ -e "${INSTALL_DIR}/.signals" ]; then
    die "${tc}: installer created ${INSTALL_DIR}/.signals despite a failed preflight"
  fi
  local v
  for v in "${CRED_VOLUME}" "${DATA_VOLUME}"; do
    if docker volume inspect "${v}" >/dev/null 2>&1; then
      die "${tc}: volume ${v} was created despite a failed preflight"
    fi
  done
  if [ -n "$(docker ps -aq --filter "name=signals")" ]; then
    die "${tc}: a Signals container exists despite a failed preflight"
  fi
  info "OK: ${tc}: nothing started, nothing provisioned, no state created"
}

# ---------------------------------------------------------------------------
# TC-CIM-04 (negative, FIRST): root-owned non-writable export_directory.
# ---------------------------------------------------------------------------
tc_cim_04() {
  log "TC-CIM-04: unwritable export_directory stops before start (CIM-R005, INV-CIM-04)"
  # TEST INFRASTRUCTURE: construct the Given — a root-owned dir uid 10001
  # cannot write. Not a customer step.
  sudo install -d -o root -g root -m 0700 "${LOCKED_EXPORT_DIR}"
  write_config "${LOCKED_EXPORT_DIR}" "${CA_FILE}" "30s"
  local before after rc=0 t="${TSCRIPT_DIR}/tc-cim-04.log"
  before="$(owner_mode "${LOCKED_EXPORT_DIR}")"
  run_installer "${t}" up </dev/null || rc=$?
  sed 's/^/  | /' "${t}"
  assert_ge "${rc}" 1 "TC-CIM-04: up exits nonzero on unwritable export_directory"
  assert_grep "${LOCKED_EXPORT_DIR}" "${t}" "TC-CIM-04: error names the export_directory path"
  assert_grep "${RUNTIME_UID}" "${t}" "TC-CIM-04: error names the runtime uid ${RUNTIME_UID}"
  assert_not_grep "Password for" "${t}" \
    "TC-CIM-04: no credential was prompted (stop happened BEFORE provisioning)"
  assert_nothing_started "TC-CIM-04"
  after="$(owner_mode "${LOCKED_EXPORT_DIR}")"
  assert_eq "${after}" "${before}" "TC-CIM-04: export_directory owner/mode untouched (never chowned)"
}

# ---------------------------------------------------------------------------
# TC-CIM-05 (negative): CA file unreadable by uid 10001.
# ---------------------------------------------------------------------------
tc_cim_05() {
  log "TC-CIM-05: unreadable CA stops before start (CIM-R005)"
  # TEST INFRASTRUCTURE: the Given — a root-owned 0600 CA file.
  sudo install -m 0600 -o root -g root "${TLS_DIR}/ca.crt" "${LOCKED_CA}"
  write_config "${EXPORT_DIR}" "${LOCKED_CA}" "30s"
  local before after rc=0 t="${TSCRIPT_DIR}/tc-cim-05.log"
  before="$(sudo stat -c '%u:%g:%a' "${LOCKED_CA}")"
  run_installer "${t}" up </dev/null || rc=$?
  sed 's/^/  | /' "${t}"
  assert_ge "${rc}" 1 "TC-CIM-05: up exits nonzero on a CA unreadable by uid ${RUNTIME_UID}"
  assert_grep "${LOCKED_CA}" "${t}" "TC-CIM-05: error names the CA path"
  assert_grep "${RUNTIME_UID}" "${t}" "TC-CIM-05: error names the runtime uid ${RUNTIME_UID}"
  assert_not_grep "Password for" "${t}" \
    "TC-CIM-05: no credential was prompted (stop happened BEFORE provisioning)"
  assert_nothing_started "TC-CIM-05"
  after="$(sudo stat -c '%u:%g:%a' "${LOCKED_CA}")"
  assert_eq "${after}" "${before}" "TC-CIM-05: CA source owner/mode untouched (never chmodded)"
}

# ---------------------------------------------------------------------------
# Observability helpers over CUSTOMER-VISIBLE surfaces.
# ---------------------------------------------------------------------------
signals_cid() { docker compose "${SIGNALS_COMPOSE_ARGS[@]}" ps -q signals; }

wait_ready() {
  # /readyz is auth-exempt on the published 127.0.0.1:8081.
  local i code
  for i in $(seq 1 60); do
    code="$(curl -s -o /dev/null -w '%{http_code}' "${API_BASE}/readyz" || true)"
    if [ "${code}" = "200" ]; then
      info "ready after ~${i} polls (/readyz 200)"
      return 0
    fi
    sleep 2
  done
  die "deployment never reached Ready (/readyz on ${API_BASE})"
}

distinct_target_ids() {
  # Scheduled handoff ZIPs are <instance>-t<targetID>-<ts>.zip; print the
  # distinct target ids present in the ACTIVE export dir, one per line.
  # sudo = harness OBSERVATION only (the existing-dir fixture is 0750).
  sudo find "${ACTIVE_EXPORT_DIR}" -maxdepth 1 -type f -name '*.zip' -printf '%f\n' 2>/dev/null \
    | sed -nE 's/^.*-t([0-9]+)-.*\.zip$/\1/p' | sort -u
}

zips_for_id() {
  # zips_for_id <target-id> — count of export ZIPs for one target id.
  sudo find "${ACTIVE_EXPORT_DIR}" -maxdepth 1 -type f -name "*-t$1-*.zip" 2>/dev/null | wc -l | tr -d '[:space:]'
}

instance_token_of_zips() {
  # The <instance> filename component (identical across this instance's ZIPs).
  sudo find "${ACTIVE_EXPORT_DIR}" -maxdepth 1 -type f -name '*.zip' -printf '%f\n' 2>/dev/null \
    | sed -nE 's/^(.*)-t[0-9]+-.*\.zip$/\1/p' | sort -u
}

newest_zip_name() {
  # The most recently delivered handoff ZIP in the ACTIVE export dir.
  sudo find "${ACTIVE_EXPORT_DIR}" -maxdepth 1 -type f -name '*.zip' -printf '%T@ %f\n' \
    | sort -n | tail -n1 | cut -d' ' -f2
}

count_zips() {
  sudo find "${ACTIVE_EXPORT_DIR}" -maxdepth 1 -type f -name '*.zip' | wc -l | tr -d '[:space:]'
}

wait_distinct_ids() {
  # wait_distinct_ids <n> <tc> — poll until the export dir holds scheduled
  # exports for <n> DISTINCT targets. Valid as collection coverage ONLY for a
  # target's FIRST-EVER snapshot (TC-CIM-01: no stored snapshot => nothing to
  # export => no ZIP). After that, the exporter re-delivers the latest STORED
  # snapshot per cycle regardless of the cycle's outcome.
  local want="$1" tc="$2" i n
  for i in $(seq 1 100); do
    n="$(distinct_target_ids | grep -c . || true)"
    if [ "${n}" -ge "${want}" ]; then
      info "OK: ${tc}: scheduled exports present for ${n} distinct target(s) after ~$((i * 3))s"
      return 0
    fi
    sleep 3
  done
  die "${tc}: export_directory never held scheduled exports for ${want} distinct targets (got ${n})"
}

assert_collections_clean() {
  # assert_collections_clean <tc> — from the daemon's JSON logs: the LATEST
  # collection_completed audit event per target is a genuine clean success for
  # all four configured targets (incl. the plaintext tls:false pg-legacy —
  # CCF-R009: the opt-out target must COLLECT, not merely be tolerated).
  #
  # POLLING, not one-shot: after a container recreate/restart the fresh log
  # legitimately holds no collection_completed yet — the daemon's R091
  # min_snapshot_interval floor (60s) SKIPS early ticks (audit_event
  # collection_skipped), so the first completed cycle can take up to
  # floor + interval. Deadline 180s covers 60s floor + 45s interval + margin.
  # (The first CI run of TC-CIM-06c grepped at ~46s and failed on exactly
  # this race.)
  #
  # STRONG success predicate: a wrong-credential cycle emits
  # collection_completed with status=failed, collectors_total=0 AND
  # collectors_failed=0 (observed in the first CI run), so checking
  # collectors_failed alone would pass a dead connection. Require
  # status == "success" (cycleStatus's only clean value — "partial" means a
  # collector failed or the budget ran out), at least one success, zero
  # failures and a complete accounting of successes and skips (#1042).
  #
  # ANCHORING: an optional second arg is a UTC instant; only events at/after
  # it count (docker logs --since). REQUIRED after a restart: `docker compose
  # restart` keeps the container, so unanchored logs include PRE-restart
  # history and a stale clean event could satisfy the predicate vacuously —
  # the rotation proof (TC-CIM-06c) must count post-rotation events only.
  local tc="$1" since="${2:-}" cid i out
  local -a logargs=()
  [ -n "${since}" ] && logargs=(--since "${since}")
  for i in $(seq 1 36); do
    cid="$(signals_cid)"
    [ -n "${cid}" ] || die "${tc}: no running signals container to read logs from"
    if out="$(docker logs "${logargs[@]}" "${cid}" 2>&1 | python3 -c '
import json, sys
last = {}
for line in sys.stdin:
    line = line.strip()
    if not line.startswith("{"):
        continue
    try:
        d = json.loads(line)
    except Exception:
        continue
    if d.get("audit_event") != "collection_completed":
        continue
    last[d.get("target", "")] = d
want = ["pg-primary", "pg-analytics", "mysql-reporting", "pg-legacy"]
missing = [t for t in want if t not in last]
if missing:
    print("missing collection_completed for: %s" % ", ".join(missing))
    sys.exit(1)
def clean(d):
    total, success, failed, skipped = (d.get("collectors_" + k)
                                      for k in ("total", "success", "failed", "skipped"))
    return (d.get("status") == "success"
            and all(type(n) is int and n >= 0 for n in (total, success, failed, skipped))
            and success > 0 and failed == 0 and success + skipped == total)
bad = [t for t in want if not clean(last[t])]
if bad:
    for t in bad:
        print("target %s: status=%s collectors_total=%s collectors_success=%s collectors_failed=%s collectors_skipped=%s" % (
            t, last[t].get("status"), last[t].get("collectors_total"),
            last[t].get("collectors_success"), last[t].get("collectors_failed"),
            last[t].get("collectors_skipped")))
    sys.exit(1)
print("all 4 targets: latest cycle clean (status ok, collectors ran, 0 failed)")
')"; then
      info "OK: ${tc}: all 4 targets collected cleanly (daemon audit log, after ~$((i * 5))s)"
      return 0
    fi
    sleep 5
  done
  printf '%s\n' "${out}"
  die "${tc}: per-target collection evidence in the daemon logs is not clean (after 180s)"
}

# assert_target_failed <tc> <target> <since> — anchored audit evidence that
# the LATEST collection_completed event for <target> (at/after <since>) is
# status=failed. The CCF-R009 no-downgrade proof: a verify-full target against
# the plaintext-only fixture must FAIL collection, never silently downgrade.
assert_target_failed() {
  local tc="$1" target="$2" since="$3" cid i out
  for i in $(seq 1 36); do
    cid="$(signals_cid)"
    [ -n "${cid}" ] || die "${tc}: no running signals container to read logs from"
    if out="$(docker logs --since "${since}" "${cid}" 2>&1 | python3 -c '
import json, sys
target = sys.argv[1]
last = None
for line in sys.stdin:
    line = line.strip()
    if not line.startswith("{"):
        continue
    try:
        d = json.loads(line)
    except Exception:
        continue
    if d.get("audit_event") != "collection_completed" or d.get("target") != target:
        continue
    last = d
if last is None:
    print("no collection_completed for %s yet" % target)
    sys.exit(1)
if last.get("status") != "failed":
    print("target %s: status=%s (want failed)" % (target, last.get("status")))
    sys.exit(1)
print("target %s: latest cycle FAILED as required" % target)
' "${target}")"; then
      info "OK: ${tc}: ${target} collection failed loud (anchored audit log, after ~$((i * 5))s)"
      return 0
    fi
    sleep 5
  done
  printf '%s\n' "${out}"
  die "${tc}: ${target} never recorded an anchored FAILED collection — a verify-full target against a plaintext server must fail (no silent downgrade)"
}

# ---------------------------------------------------------------------------
# TC-CIM-01 + TC-CIM-02 + TC-CIM-03: the clean customer install.
# ---------------------------------------------------------------------------
CFG_STAT_BEFORE=""
CA_STAT_BEFORE=""
EXP_STAT_BEFORE=""

tc_cim_01() {
  log "TC-CIM-01: clean native-Linux install, no customer chown/chmod (CIM-R001/R003/R005/R007, INV-CIM-01)"
  write_config "${EXPORT_DIR}" "${CA_FILE}" "30s"

  # TC-CIM-03 baseline: record the customer-owned paths' owner+mode.
  CFG_STAT_BEFORE="$(owner_mode "${CONFIG}")"
  CA_STAT_BEFORE="$(owner_mode "${CA_FILE}")"
  EXP_STAT_BEFORE="$(owner_mode "${EXPORT_DIR}")"
  info "customer paths before up: config=${CFG_STAT_BEFORE} ca=${CA_STAT_BEFORE} export=${EXP_STAT_BEFORE}"

  # The customer runs `up` and answers the four secure prompts — passwords
  # are fed one per line on stdin (non-tty: the installer's stty calls are
  # best-effort no-ops; `IFS= read -r` consumes one line per prompt). The
  # customer issues NO chown and NO chmod.
  #
  # PROMPT ORDER: the installer prompts in the plan's CredentialRefs order,
  # which is LEXICOGRAPHICALLY SORTED (internal/config/customer_plan.go
  # sortedKeys), NOT config order — here: mysql-reporting < pg-analytics
  # < pg-legacy < pg-primary. A human answers correctly in any order (each
  # prompt names its credential); a piped feed must match the sorted order.
  # The first CI run fed config order and mis-paired two of three
  # credentials (pg fixture logged the auth failures).
  local t="${TSCRIPT_DIR}/tc-cim-01-up.log"
  printf '%s\n%s\n%s\n%s\n' "${PW_MYSQL}" "${PW_PG2}" "${PW_PGL}" "${PW_PG1}" \
    | run_installer "${t}" up \
    || { sed 's/^/  | /' "${t}"; die "TC-CIM-01: signals-install.sh up failed"; }
  sed 's/^/  | /' "${t}"

  assert_grep "preflight OK" "${t}" "TC-CIM-01: CA + export_directory validated as uid ${RUNTIME_UID} (preflight)"
  local prompts
  prompts="$(grep -c 'Password for database credential' "${t}" || true)"
  assert_eq "${prompts}" "4" "TC-CIM-01: exactly one secure prompt per missing credential"
  # Guard the prompt SEQUENCE the feed above depends on: if the plan's
  # credential ordering ever changes, fail here with a clear message instead
  # of silently mis-pairing passwords downstream.
  local prompt_seq
  prompt_seq="$(grep -o 'Password for database credential "[^"]*"' "${t}" \
    | sed 's/.*"\(.*\)"/\1/' | paste -sd, -)"
  assert_eq "${prompt_seq}" "mysql-reporting,pg-analytics,pg-legacy,pg-primary" \
    "TC-CIM-01: prompt order matches the sorted CredentialRefs the feed assumes"

  # Container identity: runs as uid 10001, no added capabilities, image
  # entrypoint not overridden (CIM-R007 / INV-CIM-01).
  local cid uid caps centry ientry
  cid="$(signals_cid)"
  [ -n "${cid}" ] || die "TC-CIM-01: no signals container after up"
  uid="$(docker compose -f "${COMPOSE}" exec -T signals id -u | tr -d '[:space:]')"
  assert_eq "${uid}" "${RUNTIME_UID}" "TC-CIM-01: container process runs as uid ${RUNTIME_UID}"
  caps="$(docker inspect --format '{{.HostConfig.CapAdd}}' "${cid}")"
  if [ "${caps}" != "[]" ] && [ "${caps}" != "<no value>" ] && [ -n "${caps}" ]; then
    die "TC-CIM-01: container has added capabilities: ${caps}"
  fi
  info "OK: TC-CIM-01: no added capabilities"
  local priv
  priv="$(docker inspect --format '{{.HostConfig.Privileged}}' "${cid}")"
  assert_eq "${priv}" "false" "TC-CIM-01: container is not privileged"
  centry="$(docker inspect --format '{{json .Config.Entrypoint}}' "${cid}")"
  ientry="$(docker inspect --format '{{json .Config.Entrypoint}}' "${IMAGE}")"
  assert_eq "${centry}" "${ientry}" "TC-CIM-01: image entrypoint not overridden (no root entrypoint)"

  # Credentials provisioned 0600 uid-10001 in the Signals-owned volume
  # (CIM-R003). Reading the volume requires root — a TEST-INFRA one-shot, not
  # a customer step.
  local ref om
  for ref in pg-primary pg-analytics mysql-reporting pg-legacy; do
    om="$(docker run --rm -u 0 --entrypoint sh -v "${CRED_VOLUME}:/creds:ro" "${IMAGE}" \
      -c 'stat -c "%a %u" "/creds/$1"' _ "${ref}" | tr -d '\r')"
    assert_eq "${om}" "600 ${RUNTIME_UID}" "TC-CIM-01: credential '${ref}' is mode 0600 owned by uid ${RUNTIME_UID}"
  done

  wait_ready

  # CCF-R009: the tls:false target produces a clear, NON-BLOCKING security
  # warning at startup — present for pg-legacy, absent for every TLS target —
  # and the daemon is demonstrably past it (it reached Ready above).
  local cid_w warn_lines
  cid_w="$(signals_cid)"
  docker logs "${cid_w}" 2>&1 | grep -F "${TLS_OPTOUT_WARNING}" >"${WORK}/tls-warnings.txt" || true
  assert_grep "pg-legacy" "${WORK}/tls-warnings.txt" \
    "TC-CIM-01: startup security warning names the tls:false target (CCF-R009)"
  warn_lines="$(grep -c . "${WORK}/tls-warnings.txt" || true)"
  assert_eq "${warn_lines}" "1" "TC-CIM-01: exactly ONE TLS opt-out warning (only pg-legacy opted out)"
  for ref in pg-primary pg-analytics mysql-reporting; do
    assert_not_grep "(${ref})" "${WORK}/tls-warnings.txt" \
      "TC-CIM-01: no TLS opt-out warning for the verify-full target ${ref}"
  done

  # First collection covers ALL FOUR targets — the three verify-full ones AND
  # the plaintext opted-out one (mixed config works end-to-end): per-target
  # scheduled export ZIPs land in the CUSTOMER's export_directory (no
  # snapshot => no ZIP), and the daemon's audit log shows a clean cycle for
  # each target.
  wait_distinct_ids 4 "TC-CIM-01"
  assert_collections_clean "TC-CIM-01"

  # TC-DOC-14 (#1178): a BARE `signalsctl doctor --check C1` — no --config,
  # no SIGNALS_CONFIG — must resolve the shipped facade config exactly as the
  # daemon does (CCF-R001) and report the resolved path. This is the live
  # shipped-layout pin for the discovery behavior; the unit tests cover the
  # cwd leg of the same list.
  local doctor_out
  doctor_out="$(docker compose -f "${COMPOSE}" exec -T signals signalsctl doctor --check C1 2>&1)" \
    || { printf '%s\n' "${doctor_out}" | sed 's/^/  | /'; die "TC-DOC-14: bare signalsctl doctor --check C1 failed in the installed stack"; }
  printf '%s\n' "${doctor_out}" | grep -F "loaded /etc/signals/config.yaml" >/dev/null \
    || { printf '%s\n' "${doctor_out}" | sed 's/^/  | /'; die "TC-DOC-14: doctor C1 did not resolve /etc/signals/config.yaml via discovery"; }
  info "OK: TC-DOC-14: bare signalsctl doctor resolves the shipped config.yaml (#1178)"
}

tc_cim_02() {
  log "TC-CIM-02: the secrets leak NOWHERE (CIM-R001/R003, INV-CIM-03)"
  # Sweep every durable observable surface for the literal test passwords:
  # the full installer transcripts, config.yaml, the generated Compose file,
  # docker inspect of EVERY container (argv + env), and the daemon's logs.
  local cid sweep="${WORK}/sweep.txt"
  cid="$(signals_cid)"
  {
    cat "${TSCRIPT_DIR}"/*.log
    cat "${CONFIG}"
    cat "${COMPOSE}"
    docker inspect "${cid}" "${PG1_C}" "${PG2_C}" "${PGL_C}" "${MYSQL_C}"
    docker logs "${cid}" 2>&1
  } >"${sweep}"
  local pw
  for pw in "${PW_PG1}" "${PW_PG2}" "${PW_PGL}" "${PW_MYSQL}"; do
    assert_not_grep "${pw}" "${sweep}" \
      "TC-CIM-02: a provisioned password leaked into transcript/config/compose/inspect/logs"
  done
  info "OK: TC-CIM-02: zero hits for all 4 passwords across transcript, config.yaml, compose, docker inspect, daemon logs"
}

tc_cim_03() {
  log "TC-CIM-03: customer-owned paths never mutated (CIM-R004, INV-CIM-02)"
  assert_eq "$(owner_mode "${CONFIG}")" "${CFG_STAT_BEFORE}" "TC-CIM-03: config.yaml owner/mode unchanged"
  assert_eq "$(owner_mode "${CA_FILE}")" "${CA_STAT_BEFORE}" "TC-CIM-03: CA file owner/mode unchanged"
  assert_eq "$(owner_mode "${EXPORT_DIR}")" "${EXP_STAT_BEFORE}" "TC-CIM-03: export_directory owner/mode unchanged"
}

# ---------------------------------------------------------------------------
# TC-CIM-06: idempotent re-run, config edit, rotation, restart (CIM-R002/R006,
# INV-CIM-04).
# ---------------------------------------------------------------------------
tc_cim_06() {
  log "TC-CIM-06 (a): idempotent re-run — no re-prompt, same running container"
  local t cid_before cid_after rc=0
  cid_before="$(signals_cid)"
  t="${TSCRIPT_DIR}/tc-cim-06a.log"
  # Empty stdin: if the installer re-prompted, read would hit EOF -> empty
  # password -> hard failure. Success proves no re-prompt.
  run_installer "${t}" up </dev/null || rc=$?
  sed 's/^/  | /' "${t}"
  assert_eq "${rc}" "0" "TC-CIM-06a: no-change re-run of up succeeds with EMPTY stdin (no re-prompt)"
  local already
  already="$(grep -c 'already provisioned' "${t}" || true)"
  assert_eq "${already}" "4" "TC-CIM-06a: all 4 credentials recognized as already provisioned"
  cid_after="$(signals_cid)"
  assert_eq "${cid_after}" "${cid_before}" "TC-CIM-06a: unchanged config converges without recreating the container"

  log "TC-CIM-06 (b): config.yaml edit + up applies the new configuration"
  write_config "${EXPORT_DIR}" "${CA_FILE}" "45s"
  t="${TSCRIPT_DIR}/tc-cim-06b.log"
  rc=0
  run_installer "${t}" up </dev/null || rc=$?
  sed 's/^/  | /' "${t}"
  assert_eq "${rc}" "0" "TC-CIM-06b: up after a config edit succeeds with EMPTY stdin (credentials untouched)"
  cid_after="$(signals_cid)"
  if [ "${cid_after}" = "${cid_before}" ]; then
    die "TC-CIM-06b: container was not recreated after the config.yaml edit — new configuration not applied"
  fi
  wait_ready
  # The recreated daemon logs its effective interval at collector start.
  local _
  for _ in $(seq 1 30); do
    if docker logs "${cid_after}" 2>&1 | grep -F '"msg":"collector starting"' | grep -qF '"interval":"45s"'; then
      break
    fi
    sleep 2
  done
  if ! docker logs "${cid_after}" 2>&1 | grep -F '"msg":"collector starting"' | grep -qF '"interval":"45s"'; then
    die "TC-CIM-06b: recreated daemon does not run the edited collection_interval (45s)"
  fi
  info "OK: TC-CIM-06b: edited collection_interval (45s) is the live interval"

  log "TC-CIM-06 (c): set-credential rotates ONE credential and the next collection uses it"
  # Rotate the REAL database password first (fixture admin action — the #934
  # helper pipes SQL via stdin, the password never hits argv), so only the
  # rotated credential can collect afterwards.
  pg_provision_ro "${PG1_C}" postgres "${PG_SUPER_PW}" signals "${PW_PG1_ROTATED}" \
    || die "TC-CIM-06c: could not rotate the pg-primary database password on the fixture"
  local sha_before sha_after om
  sha_before="$(docker run --rm -u 0 --entrypoint sh -v "${CRED_VOLUME}:/creds:ro" "${IMAGE}" \
    -c 'sha256sum /creds/pg-primary' | cut -d' ' -f1)"
  t="${TSCRIPT_DIR}/tc-cim-06c.log"
  rc=0
  # Use the new process start time. A pre-restart event in the same second must never count.
  local rot_anchor prior_start
  prior_start="$(docker inspect --format '{{.State.StartedAt}}' "$(signals_cid)")"
  printf '%s\n' "${PW_PG1_ROTATED}" | run_installer "${t}" set-credential pg-primary || rc=$?
  sed 's/^/  | /' "${t}"
  assert_eq "${rc}" "0" "TC-CIM-06c: set-credential pg-primary succeeds"
  sha_after="$(docker run --rm -u 0 --entrypoint sh -v "${CRED_VOLUME}:/creds:ro" "${IMAGE}" \
    -c 'sha256sum /creds/pg-primary' | cut -d' ' -f1)"
  if [ "${sha_after}" = "${sha_before}" ]; then
    die "TC-CIM-06c: credential file content did not change after rotation"
  fi
  info "OK: TC-CIM-06c: credential file content rotated"
  om="$(docker run --rm -u 0 --entrypoint sh -v "${CRED_VOLUME}:/creds:ro" "${IMAGE}" \
    -c 'stat -c "%a %u" /creds/pg-primary' | tr -d '\r')"
  assert_eq "${om}" "600 ${RUNTIME_UID}" "TC-CIM-06c: rotated credential still mode 0600 owned by uid ${RUNTIME_UID}"
  wait_ready
  # ROTATION ATTRIBUTION: only a clean pg-primary collection recorded AT OR
  # AFTER the rotation can prove the rotated credential works — the DB-side
  # password was rotated first, so the old secret cannot succeed. Export-count
  # growth is NOT proof (the exporter re-delivers the latest STORED snapshot
  # after every cycle, even a failed one) and unanchored logs include
  # pre-restart history; the anchored clean assert below is the real gate.
  wait_all_ids_grow "TC-CIM-06c"
  rot_anchor="$(docker inspect --format '{{.State.StartedAt}}' "$(signals_cid)")"
  [ "${rot_anchor}" != "${prior_start}" ] || die "credential rotation did not restart the daemon"
  [ -n "${rot_anchor}" ] || die "missing post-restart process start time"
  assert_collections_clean "TC-CIM-06c" "${rot_anchor}"

  log "TC-CIM-06 (d): DOCKER ENGINE restart recovery — unattended return, same config/store/credentials"
  local inst_before inst_after zips_before zips_after eng_anchor
  inst_before="$(instance_token_of_zips)"
  assert_eq "$(printf '%s\n' "${inst_before}" | grep -c .)" "1" "TC-CIM-06d: a single instance identity in the export dir before restart"
  zips_before="$(count_zips)"
  # Restart the Docker ENGINE itself (the acceptance's host/engine-restart
  # semantics): the signals service must come back UNATTENDED via its
  # restart: unless-stopped policy — the customer runs nothing.
  local before_engine
  before_engine="$(docker inspect --format '{{.State.StartedAt}}' "$(signals_cid)")"
  sudo systemctl restart docker \
    || die "TC-CIM-06d: test infra could not restart the Docker engine"
  # TEST INFRA: the fixture databases are plain docker-run containers with no
  # restart policy, so the engine restart leaves them stopped; bring them back
  # (this is the datacenter's own database layer recovering, not a customer
  # action on Signals).
  docker start "${PG1_C}" "${PG2_C}" "${PGL_C}" "${MYSQL_C}" >/dev/null \
    || die "TC-CIM-06d: test infra could not restart the fixture databases"
  pg_server_ready "${PG1_C}" postgres "${PG_SUPER_PW}" 60 || die "TC-CIM-06d: pg1 fixture not ready after engine restart"
  pg_server_ready "${PG2_C}" postgres "${PG_SUPER_PW}" 60 || die "TC-CIM-06d: pg2 fixture not ready after engine restart"
  pg_server_ready "${PGL_C}" postgres "${PG_SUPER_PW}" 60 || die "TC-CIM-06d: pg-legacy fixture not ready after engine restart"
  mysql_server_ready "${MYSQL_C}" root "${MYSQL_ROOT_PW}" 90 || die "TC-CIM-06d: mysql fixture not ready after engine restart"
  # The signals container must ALREADY be returning on its own — assert the
  # unattended comeback (restart policy), then readiness.
  local i found=""
  for i in $(seq 1 30); do
    if [ -n "$(signals_cid)" ]; then found=yes; break; fi
    sleep 2
  done
  [ -n "${found}" ] || die "TC-CIM-06d: signals did not return unattended after the engine restart (restart: unless-stopped)"
  wait_ready
  # Post-engine-restart proof: anchored clean collections for all 4 targets
  # (same credentials, same config — nothing re-run by the customer), the same
  # instance identity (same internal store), and prior exports persisted.
  eng_anchor="$(docker inspect --format '{{.State.StartedAt}}' "$(signals_cid)")"
  [ "${eng_anchor}" != "${before_engine}" ] || die "engine restart retained old process"
  [ -n "${eng_anchor}" ] || die "missing post-restart process start time"
  assert_collections_clean "TC-CIM-06d" "${eng_anchor}"
  inst_after="$(instance_token_of_zips)"
  assert_eq "${inst_after}" "${inst_before}" "TC-CIM-06d: instance identity survived the engine restart (same internal store)"
  zips_after="$(count_zips)"
  assert_ge "${zips_after}" "${zips_before}" "TC-CIM-06d: prior export ZIPs persisted across the engine restart"
}

# wait_all_ids_grow <tc> — record the current per-target-id export counts and
# poll until EVERY known target id has produced at least one NEW export ZIP.
wait_all_ids_grow() {
  # LIVENESS ONLY: proves the exporter keeps delivering per-target ZIPs. It is
  # NOT collection proof — the exporter re-delivers the latest STORED snapshot
  # after every cycle, even a failed one. Collection proof is the anchored
  # assert_collections_clean.
  local tc="$1" id i grown
  local -a ids=()
  mapfile -t ids < <(distinct_target_ids)
  assert_eq "${#ids[@]}" "4" "${tc}: 4 distinct target ids present before waiting for growth"
  local -A base=()
  for id in "${ids[@]}"; do
    base["${id}"]="$(zips_for_id "${id}")"
  done
  for i in $(seq 1 120); do
    grown=1
    for id in "${ids[@]}"; do
      if [ "$(zips_for_id "${id}")" -le "${base[${id}]}" ]; then
        grown=0
      fi
    done
    if [ "${grown}" -eq 1 ]; then
      info "OK: ${tc}: every target produced a NEW scheduled export (after ~$((i * 3))s)"
      return 0
    fi
    sleep 3
  done
  die "${tc}: not every target produced a new scheduled export (collection broken for at least one target)"
}

# ---------------------------------------------------------------------------
# TC-CCF-11 (no-downgrade negative, CCF-R009/#1028): a DEFAULT (verify-full)
# target pointed at the PLAINTEXT-ONLY fixture must FAIL collection — anchored
# audit evidence status=failed — while the four real targets keep collecting.
# Test-infrastructure config exercise: the probe target is added, proven to
# fail, then removed.
# ---------------------------------------------------------------------------
tc_ccf_no_downgrade() {
  log "TC-CCF-11: verify-full vs plaintext server fails loud (no silent downgrade)"
  local t rc=0 anchor prompt_seq
  anchor="$(date -u +%Y-%m-%dT%H:%M:%S.%NZ)"
  write_config "${EXPORT_DIR}" "${CA_FILE}" "45s" probe
  t="${TSCRIPT_DIR}/tc-ccf-no-downgrade-up.log"
  # One NEW credential prompt (pg-downgrade-probe); the other four are
  # provisioned. The fed password is the REAL one for the plaintext fixture,
  # so the only possible failure cause is the TLS posture — not auth.
  printf '%s\n' "${PW_PGL}" | run_installer "${t}" up || rc=$?
  sed 's/^/  | /' "${t}"
  assert_eq "${rc}" "0" "TC-CCF-11: up with the probe target succeeds (config is valid; failure is a RUNTIME refusal)"
  prompt_seq="$(grep -o 'Password for database credential "[^"]*"' "${t}" \
    | sed 's/.*"\(.*\)"/\1/' | paste -sd, -)"
  assert_eq "${prompt_seq}" "pg-downgrade-probe" "TC-CCF-11: only the new probe credential is prompted"
  wait_ready

  # The anchored proof: the probe's latest cycle FAILED, the four real targets
  # (incl. the plaintext tls:false pg-legacy) stay clean, and the failed
  # first-ever snapshot produced NO export ZIP (ids stay 4).
  assert_target_failed "TC-CCF-11" "pg-downgrade-probe" "${anchor}"
  assert_collections_clean "TC-CCF-11" "${anchor}"
  assert_eq "$(distinct_target_ids | grep -c .)" "4" \
    "TC-CCF-11: the failed probe produced NO export (no first snapshot => no ZIP)"

  # Remove the probe: restore the real 4-target customer config.
  write_config "${EXPORT_DIR}" "${CA_FILE}" "45s"
  t="${TSCRIPT_DIR}/tc-ccf-no-downgrade-restore.log"
  rc=0
  run_installer "${t}" up </dev/null || rc=$?
  sed 's/^/  | /' "${t}"
  assert_eq "${rc}" "0" "TC-CCF-11: restoring the 4-target config succeeds with EMPTY stdin"
  wait_ready
}

# ---------------------------------------------------------------------------
# TC-CIM-07: a different-uid non-root consumer reads + unzips an export.
# ---------------------------------------------------------------------------
tc_cim_07() {
  log "TC-CIM-07: different-uid consumer IN THE SHARE GROUP reads + unzips a scheduled export (RID-R003, revised SAR-R002)"
  local newest mode grp
  newest="$(newest_zip_name)"
  [ -n "${newest}" ] || die "TC-CIM-07: no scheduled export ZIP to hand off"
  mode="$(stat -c '%a' "${EXPORT_DIR}/${newest}")"
  assert_eq "${mode}" "640" "TC-CIM-07: handoff ZIP is group-read 0640 (revised SAR-R002, never world-read)"
  grp="$(stat -c '%g' "${EXPORT_DIR}/${newest}")"
  assert_eq "${grp}" "${SHARE_GID}" "TC-CIM-07: handoff ZIP group inherited from the setgid exchange dir (share group ${SHARE_GID})"
  # The consumer is a DIFFERENT uid whose ONLY route to the ZIP is its
  # supplementary membership of the share group (group_add) — the contract's
  # access mechanism, never uid matching, never world-read.
  docker run --rm --user 12345:12345 --group-add "${SHARE_GID}" -v "${EXPORT_DIR}:/in:ro" "${BUSYBOX}" sh -c '
    set -e
    id
    cp "/in/$1" /tmp/handoff.zip
    mkdir -p /tmp/out
    unzip -o /tmp/handoff.zip -d /tmp/out >/dev/null
    n="$(find /tmp/out -type f | wc -l)"
    [ "$n" -ge 1 ] || { echo "unzip produced no files"; exit 1; }
    echo "consumer (uid $(id -u)) read and unzipped $1 ($n files)"
  ' _ "${newest}" || die "TC-CIM-07: different-uid consumer could not read + unzip the export ZIP"
  info "OK: TC-CIM-07: cross-uid shared-storage handoff works end-to-end"
}

# ---------------------------------------------------------------------------
# WAVE 2 (#1039, epic #1014): the multi-identity matrix. The database fixtures
# are reused; the default-identity deployment and its named volumes are torn
# down first so every leg starts from unprovisioned Signals state.
# ---------------------------------------------------------------------------
wave2_teardown_default() {
  log "Wave 2: tear down the default-identity deployment (fixture databases stay)"
  docker compose -f "${COMPOSE}" down >/dev/null 2>&1 || true
  docker volume rm "${CRED_VOLUME}" "${DATA_VOLUME}" >/dev/null
  rm -rf "${INSTALL_DIR}/.signals"
  info "OK: default deployment, credentials and data volumes removed"
}

# plain_compose — drive the SHIPPED deploy/standalone compose project. The
# project directory is PLAIN_DIR (its .env is loaded by compose), the project
# name is fixed so cleanup can always find it.
plain_compose() {
  docker compose -p "${PLAIN_PROJECT}" --project-directory "${PLAIN_DIR}" \
    -f "${PLAIN_DIR}/docker-compose.yml" -f "${PLAIN_DIR}/compose.bind.yaml" "$@"
}

# plain_provision_credential <ref> <password> — the DOCUMENTED no-host-root
# credential one-shot from INSTALL.md (password via stdin, never argv; file
# 0600 owned by the selected identity; NEVER share-group readable).
plain_provision_credential() {
  local ref="$1" pw="$2"
  (umask 077; printf '%s' "${pw}" > "${PLAIN_DIR}/credentials/${ref}")
}

# ---------------------------------------------------------------------------
# TC-RID-E2E-PlainCompose (#1038, RID-R008): the shipped no-installer compose
# path, driven with the DOCUMENTED customer commands ONLY. The exchange starts
# UNPREPARED. The admin creates a dedicated bind. Init only manages project volumes.
# ---------------------------------------------------------------------------
tc_rid_plain_compose() {
  log "TC-RID-E2E-PlainCompose: shipped docker-compose.yml, no installer, documented commands only (RID-R008, #1038)"
  mkdir -p "${PLAIN_DIR}/credentials" "${PLAIN_DIR}/ca"
  cp "${REPO_ROOT}/deploy/standalone/docker-compose.yml" "${PLAIN_DIR}/docker-compose.yml"
  sed "s|/srv/elevarq/exchange|${PLAIN_EXCHANGE}|g" "${REPO_ROOT}/deploy/standalone/compose.bind.yaml" > "${PLAIN_DIR}/compose.bind.yaml"
  cp "${TLS_DIR}/ca.crt" "${PLAIN_DIR}/ca/db-ca.pem"
  # The customer's .env: the shipped .env.example with the documented edits
  # (image under test; the exchange as a host directory the consumer reads).
  sed -e "s|^SIGNALS_IMAGE=.*|SIGNALS_IMAGE=${IMAGE}|" \
      "${REPO_ROOT}/deploy/standalone/.env.example" > "${PLAIN_DIR}/.env"
  # The customer config.yaml: same 4 fixture databases; the CA at its
  # container mount path; export_directory == SIGNALS_EXPORT_DIR (documented).
  cat >"${PLAIN_DIR}/config.yaml" <<EOF
defaults:
  ca_file: /etc/signals/ca/db-ca.pem
  collection_interval: 30s

export_directory: /srv/signals/exchange

databases:
  - name: pg-primary
    engine: postgresql
    host: ${HOST_IP}
    port: ${PG1_PORT}
    database: postgres
    username: signals
  - name: pg-analytics
    engine: postgresql
    host: ${HOST_IP}
    port: ${PG2_PORT}
    database: postgres
    username: signals
  - name: mysql-reporting
    engine: mysql
    host: ${HOST_IP}
    port: ${MYSQL_PORT}
    database: signals_fixture
    username: signals_ro
  - name: pg-legacy
    engine: postgresql
    host: ${HOST_IP}
    port: ${PGL_PORT}
    database: postgres
    username: signals
    tls: false
EOF
  # The admin creates this NEW bind directory. Init never modifies binds.
  sudo install -d -m 2770 -o "$(id -u)" -g "${SHARE_GID}" "${PLAIN_EXCHANGE}"
  local bind_before
  bind_before="$(stat -c '%u:%g:%a' "${PLAIN_EXCHANGE}")"

  local root_log="${TSCRIPT_DIR}/tc-rid-root.log"
  if docker run --rm -u 0:0 -e SIGNALS_ENV=prod "${IMAGE}" signals --config /missing >"${root_log}" 2>&1; then
    die "TC-RID: root daemon accepted"
  fi
  assert_grep "refusing to run as root" "${root_log}" "TC-RID: root refused before reading config"
  # The shipped file must render (the cheapest artifact validation).
  plain_compose config -q || die "TC-RID-PLAIN: shipped docker-compose.yml does not render (docker compose config)"
  info "OK: TC-RID-PLAIN: shipped compose file renders"

  # Credentials created under umask 077 (pg-primary uses
  # the rotated fixture password from TC-CIM-06c).
  plain_provision_credential pg-primary "${PW_PG1_ROTATED}"
  plain_provision_credential pg-analytics "${PW_PG2}"
  plain_provision_credential mysql-reporting "${PW_MYSQL}"
  plain_provision_credential pg-legacy "${PW_PGL}"

  # Test private source modes without letting init modify them.
  chmod 600 "${PLAIN_DIR}/config.yaml" "${PLAIN_DIR}/ca/db-ca.pem"
  chmod 700 "${PLAIN_DIR}/ca"
  # The DOCUMENTED administrative init one-shot IS the storage setup.
  local t="${TSCRIPT_DIR}/tc-rid-plain-init.log"
  plain_compose --profile init run --rm exchange-init >"${t}" 2>&1 \
    || { sed 's/^/  | /' "${t}"; die "TC-RID-PLAIN: exchange-init one-shot failed"; }
  assert_eq "$(stat -c %a "${PLAIN_DIR}/config.yaml")" "600" "config source unchanged"
  assert_eq "$(stat -c %a "${PLAIN_DIR}/ca/db-ca.pem")" "600" "CA source unchanged"
  assert_grep "BIND-UNCHANGED" "${t}" "TC-RID-PLAIN: exchange-init reports BIND-UNCHANGED"
  assert_eq "$(stat -c '%u:%g:%a' "${PLAIN_EXCHANGE}")" "${bind_before}" "TC-RID-PLAIN: init preserved bind ownership and mode"
  assert_eq "$(stat -c '%g:%a' "${PLAIN_EXCHANGE}")" "${SHARE_GID}:2770" \
    "TC-RID-PLAIN: admin provisioned the exchange setgid 2770, group ${SHARE_GID}"

  # Idempotence + non-destructiveness: a marker file placed by the customer
  # must be owner/mode/mtime/size-identical after a SECOND init run.
  printf 'customer-data\n' > "${PLAIN_EXCHANGE}/marker.txt"
  local marker_before marker_after
  marker_before="$(stat -c '%u:%g:%a:%Y:%s' "${PLAIN_EXCHANGE}/marker.txt")"
  plain_compose --profile init run --rm exchange-init >"${t}.rerun" 2>&1 \
    || { sed 's/^/  | /' "${t}.rerun"; die "TC-RID-PLAIN: exchange-init re-run failed (must be idempotent)"; }
  assert_grep "BIND-UNCHANGED" "${t}.rerun" "TC-RID-PLAIN: exchange-init re-run reports BIND-UNCHANGED"
  marker_after="$(stat -c '%u:%g:%a:%Y:%s' "${PLAIN_EXCHANGE}/marker.txt")"
  assert_eq "${marker_after}" "${marker_before}" \
    "TC-RID-PLAIN: re-run touched NO existing data (test-before-set is idempotent)"
  rm -f "${PLAIN_EXCHANGE}/marker.txt"

  plain_compose run --rm --no-deps signals signalsctl doctor --check C1,C7
  # Expand in the selected runtime container.
  # shellcheck disable=SC2016
  plain_compose run --rm --no-deps signals sh -ec 'f=$(mktemp /srv/signals/exchange/.probe.XXXXXX); rm "$f"'
  # Start the daemon from the shipped file; observe via the plain project.
  plain_compose up -d signals >"${TSCRIPT_DIR}/tc-rid-plain-up.log" 2>&1 \
    || die "TC-RID-PLAIN: docker compose up -d signals failed"
  SIGNALS_COMPOSE_ARGS=(-p "${PLAIN_PROJECT}" --project-directory "${PLAIN_DIR}" -f "${PLAIN_DIR}/docker-compose.yml" -f "${PLAIN_DIR}/compose.bind.yaml")
  ACTIVE_EXPORT_DIR="${PLAIN_EXCHANGE}"
  wait_ready

  assert_eq "$(plain_compose exec -T signals grep '^Umask:' "/proc/$(plain_compose exec -T signals pidof signals | tr -d '\r')/status" | cut -f2 | tr -d '\r')" "0077" "TC-RID: actual daemon umask"
  # Expand in the selected runtime container.
  # shellcheck disable=SC2016
  plain_compose exec -T signals sh -ec '
    for f in /run/signals/credentials/*; do
      test "$(stat -c %u:%a "$f")" = "$(id -u):600"
    done'
  # Identity posture: default non-root uid, share group carried, image
  # entrypoint not overridden (no root path).
  local cid uid groups centry ientry
  cid="$(signals_cid)"
  [ -n "${cid}" ] || die "TC-RID-PLAIN: no signals container after up"
  uid="$(plain_compose exec -T signals id -u | tr -d '[:space:]')"
  assert_eq "${uid}" "${RUNTIME_UID}" "TC-RID-PLAIN: container process runs as uid ${RUNTIME_UID}"
  groups="$(plain_compose exec -T signals id -G | tr -d '\r')"
  case " ${groups} " in
    *" ${SHARE_GID} "*) info "OK: TC-RID-PLAIN: process carries the share group ${SHARE_GID}" ;;
    *) die "TC-RID-PLAIN: process groups '${groups}' do not include the share group ${SHARE_GID}" ;;
  esac
  centry="$(docker inspect --format '{{json .Config.Entrypoint}}' "${cid}")"
  ientry="$(docker inspect --format '{{json .Config.Entrypoint}}' "${IMAGE}")"
  assert_eq "${centry}" "${ientry}" "TC-RID-PLAIN: image entrypoint not overridden (no root entrypoint)"

  # All four targets collect and export; the handoff contract holds exactly
  # (exact modes = the umask-proof observable, #1039 (c)).
  wait_distinct_ids 4 "TC-RID-PLAIN"
  assert_collections_clean "TC-RID-PLAIN"
  local newest
  newest="$(newest_zip_name)"
  assert_eq "$(sudo stat -c '%a:%g' "${ACTIVE_EXPORT_DIR}/${newest}")" "640:${SHARE_GID}" \
    "TC-RID-PLAIN: handoff ZIP is exactly 0640, group ${SHARE_GID}"
  # Cross-uid consumer: ONLY route is the share group.
  docker run --rm --user "${CONSUMER_UID}:${CONSUMER_UID}" --group-add "${SHARE_GID}" \
    -v "${PLAIN_EXCHANGE}:/in:ro" "${BUSYBOX}" sh -c '
    set -e
    cp "/in/$1" /tmp/handoff.zip
    mkdir -p /tmp/out
    unzip -o /tmp/handoff.zip -d /tmp/out >/dev/null
    [ "$(find /tmp/out -type f | wc -l)" -ge 1 ]
  ' _ "${newest}" || die "TC-RID-PLAIN: cross-uid consumer could not read + unzip via the share group"
  info "OK: TC-RID-PLAIN: cross-uid consumer read via group_add ${SHARE_GID} only"

  # Secret sweep over this leg's surfaces (credential FILES are 0600 secrets
  # by design and are excluded; everything observable must be clean).
  local sweep="${WORK}/sweep-plain.txt" pw
  {
    cat "${PLAIN_DIR}/.env" "${PLAIN_DIR}/config.yaml" "${PLAIN_DIR}/docker-compose.yml"
    cat "${TSCRIPT_DIR}/tc-rid-plain-init.log" "${TSCRIPT_DIR}/tc-rid-plain-init.log.rerun" "${TSCRIPT_DIR}/tc-rid-plain-up.log"
    docker inspect "${cid}"
    docker logs "${cid}" 2>&1
  } >"${sweep}"
  for pw in "${PW_PG1_ROTATED}" "${PW_PG2}" "${PW_PGL}" "${PW_MYSQL}"; do
    assert_not_grep "${pw}" "${sweep}" "TC-RID-PLAIN: a password leaked into env/config/compose/inspect/logs"
  done
  info "OK: TC-RID-PLAIN: zero password hits across every observable surface"

  # Leg teardown: free the API port and the project volumes for the next leg.
  plain_compose down -v >/dev/null 2>&1 || die "TC-RID-PLAIN: compose down failed"
  SIGNALS_COMPOSE_ARGS=(-f "${COMPOSE}")
  ACTIVE_EXPORT_DIR="${EXPORT_DIR}"
}

# ---------------------------------------------------------------------------
# TC-RID-E2E-CustomIdentity (#1039 (a), RID-R002/R005/R007): the WHOLE install
# flow at CUSTOM knobs, from UNPREPARED storage — the ONLY preparation is the
# DOCUMENTED new-directory procedure. No [TEST-INFRA] chown/chmod of the
# exchange.
# ---------------------------------------------------------------------------
tc_rid_custom_identity() {
  log "TC-RID-E2E-CustomIdentity: uid ${CUSTOM_UID}:${CUSTOM_GID}, share group ${CUSTOM_SHARE_GID} (RID-R002/R005/R007)"
  E2E_IDENTITY_ENV=("SIGNALS_UID=${CUSTOM_UID}" "SIGNALS_GID=${CUSTOM_GID}" "ELEVARQ_SHARE_GID=${CUSTOM_SHARE_GID}")

  # DOCUMENTED CUSTOMER PROCEDURE (kit INSTALL.md, new exchange directory):
  # one admin command, numeric share GID (the docs state the group NAME is a
  # convenience; the GID is the contract). <DIR_OWNER> is the harness user —
  # a documented replace-table value; the owner is irrelevant to Signals.
  sudo install -d -m 2770 -o "$(id -u)" -g "${CUSTOM_SHARE_GID}" "${CUSTOM_EXPORT_DIR}"
  local dir_before
  dir_before="$(sudo stat -c '%u:%g:%a' "${CUSTOM_EXPORT_DIR}")"

  write_config "${CUSTOM_EXPORT_DIR}" "${CA_FILE}" "30s"
  ACTIVE_EXPORT_DIR="${CUSTOM_EXPORT_DIR}"
  local t="${TSCRIPT_DIR}/tc-rid-custom-up.log"
  # Fresh volumes (wave2_teardown_default removed them): all 4 credentials
  # re-prompt in sorted order; pg-primary uses the rotated fixture password.
  printf '%s\n%s\n%s\n%s\n' "${PW_MYSQL}" "${PW_PG2}" "${PW_PGL}" "${PW_PG1_ROTATED}" \
    | run_installer "${t}" up \
    || { sed 's/^/  | /' "${t}"; die "TC-RID-E2E-CustomIdentity: up failed"; }
  sed 's/^/  | /' "${t}"
  local prompt_seq
  prompt_seq="$(grep -o 'Password for database credential "[^"]*"' "${t}" \
    | sed 's/.*"\(.*\)"/\1/' | paste -sd, -)"
  assert_eq "${prompt_seq}" "mysql-reporting,pg-analytics,pg-legacy,pg-primary" \
    "TC-RID-E2E-CustomIdentity: prompt order matches the sorted CredentialRefs the feed assumes"
  assert_grep "uid ${CUSTOM_UID} (share group ${CUSTOM_SHARE_GID})" "${t}" \
    "TC-RID-E2E-CustomIdentity: preflight probed AS the selected identity"

  # Generated compose carries the selected identity + share group (RID-R007).
  assert_grep "user: \"${CUSTOM_UID}:${CUSTOM_GID}\"" "${COMPOSE}" \
    "TC-RID-E2E-CustomIdentity: generated compose user: is the selected identity"
  assert_grep "- \"${CUSTOM_SHARE_GID}\"" "${COMPOSE}" \
    "TC-RID-E2E-CustomIdentity: generated compose group_add carries the share group"

  # Catch first-mount copy-up even if the daemon exits before exec.
  local provisioned
  provisioned="$(docker run --rm -u 0 --entrypoint sh -v "${DATA_VOLUME}:/d:ro" "${IMAGE}" \
    -c 'stat -c "%g:%a" /d')"
  assert_eq "${provisioned}" "${CUSTOM_SHARE_GID}:2770" "TC-RID: initialized group survives first mount"
  # The process IS the selected identity, carrying the share group.
  local uid groups
  uid="$(docker compose -f "${COMPOSE}" exec -T signals id -u | tr -d '[:space:]')"
  assert_eq "${uid}" "${CUSTOM_UID}" "TC-RID-E2E-CustomIdentity: container process runs as uid ${CUSTOM_UID}"
  groups="$(docker compose -f "${COMPOSE}" exec -T signals id -G | tr -d '\r')"
  case " ${groups} " in
    *" ${CUSTOM_SHARE_GID} "*) info "OK: TC-RID-E2E-CustomIdentity: process carries share group ${CUSTOM_SHARE_GID}" ;;
    *) die "TC-RID-E2E-CustomIdentity: process groups '${groups}' do not include ${CUSTOM_SHARE_GID}" ;;
  esac

  # Credentials: 0600, owned by the SELECTED identity, never share-group
  # readable (INV-RID-04 / CIM-R003).
  local ref om
  for ref in pg-primary pg-analytics mysql-reporting pg-legacy; do
    om="$(docker run --rm -u 0 --entrypoint sh -v "${CRED_VOLUME}:/creds:ro" "${IMAGE}" \
      -c 'stat -c "%a %u" "/creds/$1"' _ "${ref}" | tr -d '\r')"
    assert_eq "${om}" "600 ${CUSTOM_UID}" "TC-RID-E2E-CustomIdentity: credential '${ref}' is 0600 owned by uid ${CUSTOM_UID}"
  done
  # /data provisioned for the custom knobs by the installer's one-shot init
  # (RID-R005): group = the share group, setgid 2770.
  om="$(docker run --rm -u 0 --entrypoint sh -v "${DATA_VOLUME}:/d:ro" "${IMAGE}" \
    -c 'stat -c "%g:%a" /d' | tr -d '\r')"
  assert_eq "${om}" "${CUSTOM_SHARE_GID}:2770" "TC-RID-E2E-CustomIdentity: /data volume is setgid 2770, group ${CUSTOM_SHARE_GID} (RID-R005)"

  wait_ready
  wait_distinct_ids 4 "TC-RID-E2E-CustomIdentity"
  assert_collections_clean "TC-RID-E2E-CustomIdentity"

  # Exchange contract under the custom share group: dir untouched since the
  # documented procedure; ZIP exactly 0640 group 7700 (umask-proof exact-mode
  # observable, AC-RID-05's e2e face).
  assert_eq "$(sudo stat -c '%u:%g:%a' "${CUSTOM_EXPORT_DIR}")" "${dir_before}" \
    "TC-RID-E2E-CustomIdentity: exchange dir owner/group/mode untouched by Signals"
  local newest
  newest="$(newest_zip_name)"
  [ -n "${newest}" ] || die "TC-RID-E2E-CustomIdentity: no handoff ZIP delivered"
  assert_eq "$(sudo stat -c '%a:%g' "${CUSTOM_EXPORT_DIR}/${newest}")" "640:${CUSTOM_SHARE_GID}" \
    "TC-RID-E2E-CustomIdentity: handoff ZIP exactly 0640, group ${CUSTOM_SHARE_GID}"

  # Cross-uid consumer IN THE CUSTOM SHARE GROUP: read + unzip + RENAME-retire
  # (directory group-write is part of the RID-R003 contract) — rw mount, then
  # the retire is reverted so later legs see a stable dir.
  docker run --rm --user "${CONSUMER_UID}:${CONSUMER_UID}" --group-add "${CUSTOM_SHARE_GID}" \
    -v "${CUSTOM_EXPORT_DIR}:/in" "${BUSYBOX}" sh -c '
    set -e
    cp "/in/$1" /tmp/handoff.zip
    mkdir -p /tmp/out
    unzip -o /tmp/handoff.zip -d /tmp/out >/dev/null
    [ "$(find /tmp/out -type f | wc -l)" -ge 1 ]
    mv "/in/$1" "/in/$1.consumed"
    mv "/in/$1.consumed" "/in/$1"
  ' _ "${newest}" || die "TC-RID-E2E-CustomIdentity: consumer (uid ${CONSUMER_UID}, group ${CUSTOM_SHARE_GID}) could not read+unzip+rename-retire"
  info "OK: TC-RID-E2E-CustomIdentity: consumer read + rename-retire via the share group only"
}

# ---------------------------------------------------------------------------
# TC-RID-E2E-ExistingDir (#1039 (b)): PRE-EXISTING customer storage, granted
# via the DOCUMENTED zero-ownership-touch ACL procedure; ownership UNCHANGED.
# ---------------------------------------------------------------------------
tc_rid_existing_dir() {
  log "TC-RID-E2E-ExistingDir: existing ${FIXTURE_OWNER_UID}:${FIXTURE_OWNER_UID} storage via documented setfacl, ownership unchanged"
  # TEST INFRASTRUCTURE: the Given — storage that already belongs to a
  # customer service account, with NO world access. This creation IS the
  # pre-existing customer storage, not a setup step of the procedure.
  sudo install -d -m 0750 -o "${FIXTURE_OWNER_UID}" -g "${FIXTURE_OWNER_UID}" "${EXISTING_DIR}"
  local own_before
  own_before="$(sudo stat -c '%u:%g' "${EXISTING_DIR}")"

  # DOCUMENTED CUSTOMER PROCEDURE (kit INSTALL.md, existing directory — the
  # ACL path: ownership and base mode stay untouched):
  sudo setfacl -m "g:${CUSTOM_SHARE_GID}:rwx" -dm "g:${CUSTOM_SHARE_GID}:rwx" "${EXISTING_DIR}"
  # The documented validate step:
  sudo getfacl -n "${EXISTING_DIR}" 2>/dev/null | grep -q "group:${CUSTOM_SHARE_GID}:rwx" \
    || die "TC-RID-E2E-ExistingDir: documented getfacl validation failed"
  info "OK: TC-RID-E2E-ExistingDir: documented ACL grant applied + validated"

  # The customer repoints export_directory and re-runs up (no re-prompt).
  write_config "${EXISTING_DIR}" "${CA_FILE}" "30s"
  local t="${TSCRIPT_DIR}/tc-rid-existing-up.log" rc=0 anchor
  anchor="$(date -u +%Y-%m-%dT%H:%M:%S.%NZ)"
  run_installer "${t}" up </dev/null || rc=$?
  sed 's/^/  | /' "${t}"
  assert_eq "${rc}" "0" "TC-RID-E2E-ExistingDir: up against the ACL-granted existing dir succeeds with EMPTY stdin"
  wait_ready
  ACTIVE_EXPORT_DIR="${EXISTING_DIR}"
  wait_distinct_ids 4 "TC-RID-E2E-ExistingDir"
  assert_collections_clean "TC-RID-E2E-ExistingDir" "${anchor}"

  # The consumer reads via the share-group ACL (no world bits anywhere).
  local newest
  newest="$(newest_zip_name)"
  [ -n "${newest}" ] || die "TC-RID-E2E-ExistingDir: no handoff ZIP delivered"
  assert_eq "$(sudo stat -c '%a:%u' "${EXISTING_DIR}/${newest}")" "640:${CUSTOM_UID}" \
    "TC-RID-E2E-ExistingDir: handoff ZIP exactly 0640, written by the selected identity"
  docker run --rm --user "${CONSUMER_UID}:${CONSUMER_UID}" --group-add "${CUSTOM_SHARE_GID}" \
    -v "${EXISTING_DIR}:/in:ro" "${BUSYBOX}" sh -c '
    set -e
    cp "/in/$1" /tmp/handoff.zip
    mkdir -p /tmp/out
    unzip -o /tmp/handoff.zip -d /tmp/out >/dev/null
    [ "$(find /tmp/out -type f | wc -l)" -ge 1 ]
  ' _ "${newest}" || die "TC-RID-E2E-ExistingDir: consumer could not read+unzip via the ACL share-group grant"
  info "OK: TC-RID-E2E-ExistingDir: consumer read via the share-group ACL"

  # The whole point: the customer storage's OWNERSHIP is unchanged.
  assert_eq "$(sudo stat -c '%u:%g' "${EXISTING_DIR}")" "${own_before}" \
    "TC-RID-E2E-ExistingDir: existing storage ownership UNCHANGED (${own_before})"
}

# ---------------------------------------------------------------------------
# TC-RID-E2E-PersistenceCustom (#1039 (e)): container recreation + Docker
# ENGINE restart under the CUSTOM identity — unattended return, same store,
# same credentials, exports persisted.
# ---------------------------------------------------------------------------
tc_rid_persistence_custom() {
  log "TC-RID-E2E-PersistenceCustom (1/2): docker compose up --force-recreate under the custom identity"
  local cid_before cid_after anchor zips_before
  cid_before="$(signals_cid)"
  zips_before="$(count_zips)"
  anchor="$(date -u +%Y-%m-%dT%H:%M:%S.%NZ)"
  docker compose -f "${COMPOSE}" up -d --force-recreate signals >/dev/null 2>&1 \
    || die "TC-RID-E2E-PersistenceCustom: force-recreate failed"
  cid_after="$(signals_cid)"
  if [ "${cid_after}" = "${cid_before}" ]; then
    die "TC-RID-E2E-PersistenceCustom: container was not recreated"
  fi
  wait_ready
  assert_eq "$(docker compose -f "${COMPOSE}" exec -T signals id -u | tr -d '[:space:]')" "${CUSTOM_UID}" \
    "TC-RID-E2E-PersistenceCustom: recreated container still runs as uid ${CUSTOM_UID}"
  assert_collections_clean "TC-RID-E2E-PersistenceCustom(recreate)" "${anchor}"
  assert_ge "$(count_zips)" "${zips_before}" \
    "TC-RID-E2E-PersistenceCustom: exports persisted across the recreation"

  log "TC-RID-E2E-PersistenceCustom (2/2): Docker ENGINE restart — unattended return under the custom identity"
  local inst_before inst_after eng_anchor
  inst_before="$(instance_token_of_zips)"
  assert_eq "$(printf '%s\n' "${inst_before}" | grep -c .)" "1" \
    "TC-RID-E2E-PersistenceCustom: a single instance identity before the engine restart"
  zips_before="$(count_zips)"
  local before_engine
  before_engine="$(docker inspect --format '{{.State.StartedAt}}' "$(signals_cid)")"
  sudo systemctl restart docker \
    || die "TC-RID-E2E-PersistenceCustom: test infra could not restart the Docker engine"
  # TEST INFRA: the fixture databases have no restart policy — bring them back
  # (the datacenter's own database layer recovering, not a customer action).
  docker start "${PG1_C}" "${PG2_C}" "${PGL_C}" "${MYSQL_C}" >/dev/null \
    || die "TC-RID-E2E-PersistenceCustom: test infra could not restart the fixture databases"
  pg_server_ready "${PG1_C}" postgres "${PG_SUPER_PW}" 60 || die "TC-RID-E2E-PersistenceCustom: pg1 fixture not ready after engine restart"
  pg_server_ready "${PG2_C}" postgres "${PG_SUPER_PW}" 60 || die "TC-RID-E2E-PersistenceCustom: pg2 fixture not ready after engine restart"
  pg_server_ready "${PGL_C}" postgres "${PG_SUPER_PW}" 60 || die "TC-RID-E2E-PersistenceCustom: pg-legacy fixture not ready after engine restart"
  mysql_server_ready "${MYSQL_C}" root "${MYSQL_ROOT_PW}" 90 || die "TC-RID-E2E-PersistenceCustom: mysql fixture not ready after engine restart"
  local i found=""
  for i in $(seq 1 30); do
    if [ -n "$(signals_cid)" ]; then found=yes; break; fi
    sleep 2
  done
  [ -n "${found}" ] || die "TC-RID-E2E-PersistenceCustom: signals did not return unattended after the engine restart"
  wait_ready
  assert_eq "$(docker compose -f "${COMPOSE}" exec -T signals id -u | tr -d '[:space:]')" "${CUSTOM_UID}" \
    "TC-RID-E2E-PersistenceCustom: returned container still runs as uid ${CUSTOM_UID}"
  eng_anchor="$(docker inspect --format '{{.State.StartedAt}}' "$(signals_cid)")"
  [ "${eng_anchor}" != "${before_engine}" ] || die "engine restart retained old process"
  [ -n "${eng_anchor}" ] || die "missing post-restart process start time"
  assert_collections_clean "TC-RID-E2E-PersistenceCustom(engine)" "${eng_anchor}"
  inst_after="$(instance_token_of_zips)"
  assert_eq "${inst_after}" "${inst_before}" \
    "TC-RID-E2E-PersistenceCustom: instance identity survived the engine restart (same internal store)"
  assert_ge "$(count_zips)" "${zips_before}" \
    "TC-RID-E2E-PersistenceCustom: prior export ZIPs persisted across the engine restart"

  # Credentials + config persisted: an empty-stdin re-up converges with NO
  # re-prompt and recognizes all 4 credentials as provisioned.
  local t="${TSCRIPT_DIR}/tc-rid-persist-reup.log" rc=0
  run_installer "${t}" up </dev/null || rc=$?
  sed 's/^/  | /' "${t}"
  assert_eq "${rc}" "0" "TC-RID-E2E-PersistenceCustom: empty-stdin re-up succeeds (no re-prompt)"
  assert_eq "$(grep -c 'already provisioned' "${t}" || true)" "4" \
    "TC-RID-E2E-PersistenceCustom: all 4 credentials persisted across the engine restart"
}

# wave2_final_sweep — the INV-CIM-03 sweep across every wave-2 surface: all
# transcripts (incl. the wave-2 legs), the current config + generated compose,
# docker inspect, and the current daemon logs, for ALL FIVE passwords.
wave2_final_sweep() {
  log "Wave 2 final sweep: no password on any wave-2 surface"
  local cid sweep="${WORK}/sweep-wave2.txt" pw
  cid="$(signals_cid)"
  {
    cat "${TSCRIPT_DIR}"/*.log
    cat "${CONFIG}"
    cat "${COMPOSE}"
    docker inspect "${cid}" "${PG1_C}" "${PG2_C}" "${PGL_C}" "${MYSQL_C}"
    docker logs "${cid}" 2>&1
  } >"${sweep}"
  for pw in "${PW_PG1}" "${PW_PG2}" "${PW_PGL}" "${PW_MYSQL}" "${PW_PG1_ROTATED}"; do
    assert_not_grep "${pw}" "${sweep}" \
      "wave-2 sweep: a password leaked into a wave-2 surface (transcripts/config/compose/inspect/logs)"
  done
  info "OK: wave-2 sweep: zero hits for all 5 passwords across every surface"
}

# ---------------------------------------------------------------------------
# Main.
# ---------------------------------------------------------------------------
main() {
  log "installer-e2e (#1021): image=${IMAGE} host-ip=${HOST_IP} work=${WORK}"
  docker image inspect "${IMAGE}" >/dev/null 2>&1 \
    || die "image ${IMAGE} not present locally — build it first (ci.yml does)"
  assert_pristine
  trap cleanup EXIT
  make_tls_fixtures
  setup_install_dir
  # The TC-CIM-01 Given: an admin-prepared shared EXCHANGE directory per the
  # share-group contract (RID-R003, #1036) — setgid group-writable 2770, group
  # = the share group, NEVER 0777 (INV-RID-02). This IS the DOCUMENTED
  # new-directory procedure (kit INSTALL.md): one admin `install -d -m 2770
  # -g <share-gid>` command; <DIR_OWNER> = the harness user (a documented
  # replace-table value — the owner is irrelevant to Signals). The customer
  # install flow itself still issues no chown/chmod.
  sudo install -d -m 2770 -o "$(id -u)" -g "${SHARE_GID}" "${EXPORT_DIR}"
  start_databases

  # Negatives FIRST (pristine: nothing may have been started/provisioned).
  tc_cim_04
  tc_cim_05

  # Happy path + invariants.
  tc_cim_01
  tc_cim_02
  tc_cim_03

  # Day-2 operations, the CCF-R009 no-downgrade negative, then the cross-uid
  # consumer.
  tc_cim_06
  tc_ccf_no_downgrade
  tc_cim_07

  # Final leak sweep (INV-CIM-03 across day-2 surfaces too): after rotation
  # and the engine restart, re-sweep EVERY transcript, config, compose, the
  # current container's inspect + logs for ALL FIVE passwords — including the
  # rotated one, whose set-credential path was not yet provisioned when
  # TC-CIM-02 first swept.
  final_secret_sweep

  # WAVE 2 (#1039): the multi-identity matrix. The fixtures are reused; the
  # default deployment + volumes are torn down so each leg starts clean.
  wave2_teardown_default
  tc_rid_plain_compose
  tc_rid_custom_identity
  tc_rid_existing_dir
  tc_rid_persistence_custom
  wave2_final_sweep

  log "installer-e2e PASS — TC-CIM-01..07 + TC-CCF-11 + wave-2 identity matrix (PlainCompose, CustomIdentity, ExistingDir, PersistenceCustom) executed against ${IMAGE}"
}

final_secret_sweep() {
  log "TC-CIM-02 (final): no password — including the rotated one — on any surface after day-2 ops"
  local cid sweep="${WORK}/sweep-final.txt" pw
  cid="$(signals_cid)"
  {
    cat "${TSCRIPT_DIR}"/*.log
    cat "${CONFIG}"
    cat "${COMPOSE}"
    docker inspect "${cid}" "${PG1_C}" "${PG2_C}" "${PGL_C}" "${MYSQL_C}"
    docker logs "${cid}" 2>&1
  } >"${sweep}"
  for pw in "${PW_PG1}" "${PW_PG2}" "${PW_PGL}" "${PW_MYSQL}" "${PW_PG1_ROTATED}"; do
    assert_not_grep "${pw}" "${sweep}" \
      "TC-CIM-02 (final): a password leaked into a day-2 surface (transcripts/config/compose/inspect/logs)"
  done
  info "OK: TC-CIM-02 (final): zero hits for all 5 passwords across every surface post-rotation/post-restart"
}

main "$@"
