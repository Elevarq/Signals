#!/usr/bin/env bash
# standalone-cleanroom.sh — #947 standalone clean-room acceptance for Elevarq
# Signals.
#
# PERMANENT BOUNDARY (authoritative): Signals is independent BSD-3 OSS. This
# clean-room MUST use NO commercial dependency — no Analyzer / Insight /
# Workbench, no commercial license, no Elevarq account, and NO
# registry.elevarq.com credentials. Standalone Signals installs by pulling the
# public image from GHCR. Private qualification reads the signed ECR candidate. (Issue #947's body mentions
# registry.elevarq.com onboarding; that is SUPERSEDED by this boundary.)
#
# What this proves, on a stock ubuntu-24.04 runner, from the PUBLISHED image
# only (never a source build of signals):
#   (a) documented install reaches Ready (authenticated /status 200 + /readyz
#       200) and a first collection covers ALL THREE targets;
#   (b) MANUAL collect + export via signalsctl works;
#   (c) GENUINELY SCHEDULED unattended collect + export produces a NEW export
#       ZIP with no manual trigger (ZIP count grows past the manual one);
#   (d) a separate NON-ROOT, DIFFERENT-UID consumer IN THE SHARE GROUP reads
#       the exported ZIP from the shared export dir with NO ownership change
#       (0640 share-group handoff — revised SAR-R002 / RID-R003, #1036);
#   (e) config / targets / collection-history / scheduling SURVIVE a restart on
#       the same volume (instance identity + all 3 targets + prior snapshots);
#   (f) ELAPSED install time recorded (before pull/install -> after Ready);
#   (g) NO commercial dependency: the config path and image/chart source are
#       asserted free of registry.elevarq.com / Analyzer / Workbench / Insight /
#       commercial license, candidate pulls authenticated, public pulls anonymous.
#
# MANDATORY scenario: ONE Signals instance (the candidate) SIMULTANEOUSLY
# managing 2 PostgreSQL targets + 1 MySQL target (JKL-representative).
#
# Usage:
#   standalone-cleanroom.sh docker  [IMAGE_DIGEST]
#   standalone-cleanroom.sh helm    [IMAGE_DIGEST]
#   standalone-cleanroom.sh native  [BUILD_RUN_ID] [VERSION]
#
# IMAGE_DIGEST defaults to the immutable candidate #8 digest below. The Helm
# path installs the CORRECTED #976 chart (per-target engine rendering) from the
# in-repo OSS source by default — the pre-#976 published tag cannot render a
# heterogeneous config; CLEANROOM_CHART_VERSION installs a published OCI chart
# tag instead (candidate #9's, once published). The runtime image is still the
# distributed candidate, loaded into kind by digest. The `native` mode runs
# the actual independently-distributed signals/signalsctl BINARY artifacts from
# the release inventory (the release-artifacts-<version> CI bundle of the build
# run) — VERIFIED against their distributed SHA-256 checksums, NOT binaries
# extracted from the container image. BUILD_RUN_ID / VERSION default to the
# immutable candidate #8 build run below. High host ports are used throughout
# (never 8080/8443).
#
# Contract facts verified against the repo (see the #947 branch commit):
#   - Config schema: internal/config/config.go (targets[].{name,host,port,
#     dbname,user,sslmode,engine,password_env,enabled}; signals.poll_interval;
#     signals.export_dest + signals.export_on_collect; database.path;
#     api.listen_addr). MySQL target => engine: mysql (SupportedEngines).
#   - Daemon default config path: /etc/signals/signals.yaml (config.go:679).
#   - Scheduled export: SignalsConfig.ScheduledExportEnabled() true when
#     export_dest set and export_on_collect != false; writes one ZIP per target
#     per cycle named <instance>-t<id>-<ts>.zip into export_dest
#     (internal/export/scheduled.go), handoff file forced 0640 (explicit
#     pre-rename chmod in scheduled.go exportOne) — group-read via the share
#     group inherited from the setgid exchange dir (revised SAR-R002, #1036).
#   - API: /status + /export require the bearer token; /readyz + /livez +
#     /health are auth-exempt (internal/api/server.go). CLI verbs status /
#     collect now / export against SIGNALS_API_TOKEN (cmd/signalsctl/main.go).
#   - Image entrypoint: tini -- signals; VOLUME /data; non-root USER;
#     SIGNALS_LISTEN_ADDR=0.0.0.0:8081 default (Dockerfile).
#   - MySQL least-priv role: GRANT SELECT, PROCESS ON *.* (specifications/
#     mysql-grants.md). PG least-priv role: GRANT pg_monitor (examples/init.sql).
#   - sslmode: disable on loopback requires SIGNALS_ALLOW_INSECURE_PG_TLS=true
#     (examples/mysql-daemon.yaml).

set -euo pipefail
. "$(dirname "$0")/kind-create-retry.sh"  # #983: bounded kind-create retry

# ---------------------------------------------------------------------------
# Image + chart under test (private qualification or public baseline).
# ---------------------------------------------------------------------------
# #991: NO candidate-specific image default. The caller MUST supply a
# digest-pinned image ref — pre-merge from the central approved test-artifact
# config (.github/pre-merge-test-image.env), release from the candidate
# inventory. resolve_image() fails closed if it is missing or not digest-pinned.
# Chart source for the Helm path. The corrected #976 chart (per-target `engine`
# rendering, fail-closed on an unsupported engine) is NOT yet published as an OCI
# tag — candidate #9's co-build publishes it. Until then the Helm clean-room
# installs the corrected chart from the in-repo OSS source (`deploy/helm/signals`),
# which is EXACTLY what candidate #9's published chart is built from; a pre-#976
# published tag (e.g. 2.0.0-beta.3) cannot render a heterogeneous config and is
# not a valid target. The RUNTIME IMAGE is still the distributed immutable
# candidate, pulled from the approved registry and loaded into kind by digest
# (pullPolicy Never), so what RUNS is the released artifact. A local OSS chart is
# NOT a commercial dependency. Set CLEANROOM_CHART_VERSION to a published chart
# tag (candidate #9's, once published) to install the published OCI chart instead.
readonly PUBLIC_CHART="oci://ghcr.io/elevarq/charts/signals"
readonly CLEANROOM_CHART_VERSION="${CLEANROOM_CHART_VERSION:-}"   # empty => in-repo corrected chart
# CLEANROOM_CHART: an explicit chart reference (a local .tgz/dir, or an OCI ref
# pinned by digest) that takes precedence over both the repo chart and
# CLEANROOM_CHART_VERSION. The release G_CLEANROOM gate sets this to the
# candidate chart pulled BY DIGEST, so the standalone Helm acceptance runs
# against the exact immutable released chart.
readonly CLEANROOM_CHART="${CLEANROOM_CHART:-}"
REPO_CHART="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)/deploy/helm/signals"
readonly REPO_CHART
# Local tag the candidate digest is loaded under in kind (never pulled at runtime).
readonly CLEANROOM_LOCAL_IMAGE="signals-cleanroom:candidate"
# The chart actually used by the current run (set by run_helm; checked by the
# no-commercial-dependency assertion). Empty in the docker/native paths.
ACTIVE_CHART=""
# PID of the Helm-path kubectl port-forward (set by run_helm). Killed by the
# EXIT cleanup — NOT a RETURN trap, which would re-fire on every later function
# return and reference this out-of-scope under set -u (that aborted the run with
# rc=1 AFTER the clean-room had already passed).
PF_PID=""

# Reuse the #934/#943-validated authenticated-TCP database readiness helpers
# (pg_server_ready / mysql_server_ready) rather than reimplement them — they are
# the same functions the mandatory `jkl-db-readiness-selftest` behaviourally
# proves REFUSE readiness on the mysql/postgres first-boot socket-only temp
# server. Readiness is proven by authenticated SQL over the networked endpoint,
# never pg_isready / a bare socket ping / an open port alone.
# shellcheck source=scripts/release-gates/ci-infra/jkl-db-readiness.sh
. "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/jkl-db-readiness.sh"

# High host ports only — NEVER 8080/8443 (conflict Frank's SSH forwards / CI
# ergonomics). The in-container API always binds 8081; we publish it high.
readonly HOST_API_PORT="38081"
readonly PG1_HOST_PORT="35432"
readonly PG2_HOST_PORT="35433"
readonly MYSQL_HOST_PORT="33306"

# A strong, LOCAL-ONLY, ephemeral API token (>=32 chars, >=8 distinct chars per
# #135). Not a secret of value — it authenticates a throwaway CI daemon.
readonly API_TOKEN="cleanroom947-local-ci-token-abcdefgh"

# Fixed credentials for the throwaway fixture databases (CI-only, ephemeral).
readonly PG_SUPER_PW="postgres_pass"
readonly PG_MON_PW="monitor_pass"
readonly MYSQL_ROOT_PW="root_pass"
readonly MYSQL_MON_PW="monitor_pass"

readonly NET="cleanroom947-net"
readonly WORK="${CLEANROOM_WORK:-$(mktemp -d)}"
readonly EXPORT_DIR="${WORK}/exports"
readonly CFG_DIR="${WORK}/etc-signals"
# The ONE configurable share group of the shared-storage contract
# (runtime-identity.md RID-R003, #1036) — the image/installer default GID. The
# docker flow provisions the exchange dir for it and the consumer joins it.
readonly SHARE_GID="2000"

# ---------------------------------------------------------------------------
# Logging / assertions — fail loud, never fake success.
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

# file_mode <path> — print a file's octal permission bits (e.g. 644),
# portably across GNU coreutils stat (CI's ubuntu-24.04: `stat -c %a`) and
# BSD stat (the local dev Mac: `stat -f %A`, which also prints the octal
# mode). The host running this harness varies; the in-CONTAINER stat calls
# (busybox / the pod shell) are GNU and are invoked separately, unaffected.
file_mode() {
  stat -c '%a' "$1" 2>/dev/null || stat -f '%A' "$1"
}

IMAGE_REF=""
# The frozen pre-merge artifact predates RID. Its published contract applies
# only to the exact baseline in CI. All candidate invocations require 0640.
handoff_mode=640

# ---------------------------------------------------------------------------
# Shared fixtures: 2 PostgreSQL + 1 MySQL, each with a least-privilege
# monitoring role. These are standard upstream OSS images — no Elevarq/
# commercial dependency.
# ---------------------------------------------------------------------------
PG_INIT_SQL='
CREATE ROLE signals WITH LOGIN PASSWORD '"'"'monitor_pass'"'"';
GRANT pg_monitor TO signals;
CREATE EXTENSION IF NOT EXISTS pg_stat_statements;
CREATE TABLE IF NOT EXISTS customers (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  email text NOT NULL UNIQUE
);
CREATE TABLE IF NOT EXISTS orders (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  customer_id bigint NOT NULL REFERENCES customers(id),
  amount_cents bigint NOT NULL CHECK (amount_cents >= 0)
);
INSERT INTO customers (email) VALUES ('"'"'a@example.com'"'"') ON CONFLICT DO NOTHING;
'

MYSQL_INIT_SQL="
CREATE DATABASE IF NOT EXISTS signals_fixture;
CREATE USER IF NOT EXISTS 'signals_ro'@'%' IDENTIFIED BY '${MYSQL_MON_PW}';
GRANT SELECT, PROCESS ON *.* TO 'signals_ro'@'%';
FLUSH PRIVILEGES;
USE signals_fixture;
CREATE TABLE IF NOT EXISTS widgets (id INT PRIMARY KEY, name VARCHAR(64));
INSERT IGNORE INTO widgets (id, name) VALUES (1, 'alpha');
"

wait_for_pg() {
  # wait_for_pg <container> — authenticated-TCP readiness via the #934 helper
  # (SELECT 1 as postgres over 127.0.0.1:5432), NOT pg_isready, so the postgres
  # first-boot temp server cannot be mistaken for ready. Bounded poll with a
  # credential-redacted diagnostic emitted by the helper on timeout.
  local c="$1"
  if pg_server_ready "$c" postgres "${PG_SUPER_PW}" 60; then
    info "postgres '$c' ready (authenticated TCP SELECT 1)"
    return 0
  fi
  docker logs --tail 80 "$c" || true
  die "postgres '$c' never accepted an authenticated TCP connection (#934)"
}

wait_for_mysql() {
  # wait_for_mysql <container> — authenticated readiness via the #934 helper:
  # an authenticated root SELECT AND a TCP 127.0.0.1:3306 handshake must BOTH
  # succeed. The mysql:8.0 first-boot init runs a temporary socket-only server
  # (port 0); the TCP handshake requirement means readiness is proven only
  # against the real networked server, so a later CREATE USER cannot race the
  # init restart (the ERROR 2002 class). Bounded poll; redacted diagnostic.
  local c="$1"
  if mysql_server_ready "$c" root "${MYSQL_ROOT_PW}" 90; then
    info "mysql '$c' ready (authenticated root SELECT + TCP 127.0.0.1:3306 handshake)"
    return 0
  fi
  docker logs --tail 80 "$c" || true
  die "mysql '$c' never became ready on the real networked server (#934)"
}

start_databases() {
  log "Stand up fixture databases (2x PostgreSQL + 1x MySQL)"
  docker network create "$NET" >/dev/null

  docker run -d --name cr947-pg1 --network "$NET" \
    -e POSTGRES_PASSWORD="$PG_SUPER_PW" -e POSTGRES_DB=postgres \
    -p "127.0.0.1:${PG1_HOST_PORT}:5432" \
    postgres:16-alpine \
    postgres -c shared_preload_libraries=pg_stat_statements >/dev/null
  docker run -d --name cr947-pg2 --network "$NET" \
    -e POSTGRES_PASSWORD="$PG_SUPER_PW" -e POSTGRES_DB=postgres \
    -p "127.0.0.1:${PG2_HOST_PORT}:5432" \
    postgres:16-alpine \
    postgres -c shared_preload_libraries=pg_stat_statements >/dev/null
  docker run -d --name cr947-mysql --network "$NET" \
    -e MYSQL_ROOT_PASSWORD="$MYSQL_ROOT_PW" \
    -p "127.0.0.1:${MYSQL_HOST_PORT}:3306" \
    mysql:8.0 >/dev/null

  wait_for_pg cr947-pg1
  wait_for_pg cr947-pg2
  wait_for_mysql cr947-mysql

  log "Create least-privilege monitoring roles"
  # Each fixture is already proven ready by authenticated SQL over its networked
  # endpoint (wait_for_pg / wait_for_mysql via the #934 helpers), so these grants
  # are deterministic — no blind retry, no sleep, no suppressed failure. Fail
  # loud (ON_ERROR_STOP for psql; MySQL propagates a non-zero exit under set -e).
  info "PG: CREATE ROLE signals + GRANT pg_monitor (examples/init.sql)"
  echo "$PG_INIT_SQL" | docker exec -i cr947-pg1 psql -U postgres -v ON_ERROR_STOP=1
  echo "$PG_INIT_SQL" | docker exec -i cr947-pg2 psql -U postgres -v ON_ERROR_STOP=1
  info "MySQL: CREATE USER signals_ro + GRANT SELECT, PROCESS (mysql-grants.md)"
  # MYSQL_PWD keeps the root password off the command line (never logged).
  echo "$MYSQL_INIT_SQL" | docker exec -i -e MYSQL_PWD="${MYSQL_ROOT_PW}" cr947-mysql mysql -uroot
}

# ---------------------------------------------------------------------------
# One Signals config (the documented schema) registering ALL THREE targets.
# ---------------------------------------------------------------------------
write_signals_config() {
  # write_signals_config <pg1-host> <pg2-host> <mysql-host> <export-dest>
  local pg1="$1" pg2="$2" my="$3" dest="$4"
  mkdir -p "$CFG_DIR"
  cat >"${CFG_DIR}/signals.yaml" <<EOF
env: dev
signals:
  # (c) GENUINELY SCHEDULED: short interval + export-on-collect to a local dir.
  poll_interval: 15s
  min_snapshot_interval: 5s
  retention_days: 7
  export_dest: /exports
  export_on_collect: true
database:
  path: /data/signals.db
  wal: true
api:
  listen_addr: "0.0.0.0:8081"
targets:
  - name: pg-primary
    engine: postgresql
    host: ${pg1}
    port: 5432
    dbname: postgres
    user: signals
    sslmode: disable
    password_env: PG1_PASSWORD
    enabled: true
  - name: pg-analytics
    engine: postgresql
    host: ${pg2}
    port: 5432
    dbname: postgres
    user: signals
    sslmode: disable
    password_env: PG2_PASSWORD
    enabled: true
  - name: mysql-reporting
    engine: mysql
    host: ${my}
    port: 3306
    dbname: signals_fixture
    user: signals_ro
    sslmode: disable
    password_env: MYSQL_PASSWORD
    enabled: true
EOF
  info "Rendered one config with 3 targets (2 postgres + 1 mysql) using the"
  info "documented targets[] schema -> ${dest}"
}

# write_native_config — the SAME documented targets[] schema as the Docker
# path, but tuned for the NATIVE distribution: the daemon is a host process
# (not a container), so the 3 fixtures are reached over 127.0.0.1 at their
# PUBLISHED high host ports, and database.path / export_dest are LOCAL-disk
# absolute paths owned by the running non-root user (no /data VOLUME, no
# /etc/signals mount). Everything else (the 3 targets, 2 PostgreSQL + 1 MySQL,
# scheduled export via export_dest + export_on_collect) is identical.
write_native_config() {
  # write_native_config <db-path> <export-dest> <listen-addr>
  local dbpath="$1" dest="$2" listen="$3"
  mkdir -p "$CFG_DIR"
  cat >"${CFG_DIR}/signals.yaml" <<EOF
env: dev
signals:
  # (c) GENUINELY SCHEDULED: short interval + export-on-collect to a local dir.
  poll_interval: 15s
  min_snapshot_interval: 5s
  retention_days: 7
  export_dest: ${dest}
  export_on_collect: true
database:
  path: ${dbpath}
  wal: true
api:
  listen_addr: "${listen}"
targets:
  - name: pg-primary
    engine: postgresql
    host: 127.0.0.1
    port: ${PG1_HOST_PORT}
    dbname: postgres
    user: signals
    sslmode: disable
    password_env: PG1_PASSWORD
    enabled: true
  - name: pg-analytics
    engine: postgresql
    host: 127.0.0.1
    port: ${PG2_HOST_PORT}
    dbname: postgres
    user: signals
    sslmode: disable
    password_env: PG2_PASSWORD
    enabled: true
  - name: mysql-reporting
    engine: mysql
    host: 127.0.0.1
    port: ${MYSQL_HOST_PORT}
    dbname: signals_fixture
    user: signals_ro
    sslmode: disable
    password_env: MYSQL_PASSWORD
    enabled: true
EOF
  info "Rendered one NATIVE config with 3 targets (2 postgres + 1 mysql),"
  info "fixtures at 127.0.0.1 high ports, local db=${dbpath} export=${dest}"
}

# ---------------------------------------------------------------------------
# (g) No-commercial-dependency assertion over the install path.
# ---------------------------------------------------------------------------
assert_no_commercial_dependency() {
  log "(g) Assert NO commercial dependency in the install path"
  local hits=""
  # The config, the image ref, and the chart coordinates are the entire install
  # surface. None may require Analyzer / Workbench / Insight / a commercial
  # license / registry.elevarq.com.
  hits="$(grep -RniE 'registry\.elevarq\.com|analyzer|workbench|insight|license' \
    "${CFG_DIR}/signals.yaml" 2>/dev/null || true)"
  if [ -n "$hits" ]; then
    printf '%s\n' "$hits" >&2
    die "install config references a commercial dependency"
  fi
  info "OK: config has no registry.elevarq.com / Analyzer / Workbench / Insight / license"

  case "$IMAGE_REF" in
    registry.elevarq.com*) die "image pulled from registry.elevarq.com (commercial)" ;;
    ghcr.io/*) info "OK: image is ghcr ($IMAGE_REF)" ;;
    *)
      bash "$(dirname "$0")/candidate-runtime.sh" private "$IMAGE_REF" || die "unapproved private image"
      info "OK: signed private inventory image ($IMAGE_REF)" ;;
  esac
  # Validate the chart ACTUALLY used by this run (empty in docker/native paths).
  if [ -n "${ACTIVE_CHART:-}" ]; then
    case "$ACTIVE_CHART" in
      registry.elevarq.com*) die "chart from registry.elevarq.com (commercial)" ;;
      oci://ghcr.io/*) info "OK: chart is public ghcr OCI ($ACTIVE_CHART)" ;;
      */deploy/helm/signals) info "OK: chart is the in-repo OSS chart ($ACTIVE_CHART)" ;;
      *.tgz) info "OK: chart is a candidate chart archive pulled by digest ($ACTIVE_CHART)" ;;
      *) die "chart ref is neither the in-repo OSS chart, a pulled candidate archive, nor public ghcr OCI ($ACTIVE_CHART)" ;;
    esac
  fi
}

# (g) native variant — the install surface is the config + the independently
# distributed BINARY artifacts (NOT an image or chart). Assert the config is
# commercial-free (shared check), that the distributed inventory only records
# plain binaries (never an Analyzer/Workbench/Insight/license coupling), and
# that the artifacts came from this repo's own CI build — never a commercial
# registry.
assert_no_commercial_dependency_native() {
  # assert_no_commercial_dependency_native <dist-dir>
  local dist="$1" hits=""
  log "(g) Assert NO commercial dependency in the NATIVE install path"
  hits="$(grep -RniE 'registry\.elevarq\.com|analyzer|workbench|insight|license' \
    "${CFG_DIR}/signals.yaml" 2>/dev/null || true)"
  if [ -n "$hits" ]; then
    printf '%s\n' "$hits" >&2
    die "install config references a commercial dependency"
  fi
  info "OK: config has no registry.elevarq.com / Analyzer / Workbench / Insight / license"

  # The distributed inventory names only signals/signalsctl binaries + sbom +
  # chart/image digests — assert the binary we RUN is a plain signals binary and
  # the inventory carries no commercial coupling in a binary entry.
  hits="$(grep -iE 'binary:.*(analyzer|workbench|insight)' "${dist}/inventory.json" 2>/dev/null || true)"
  if [ -n "$hits" ]; then
    printf '%s\n' "$hits" >&2
    die "distributed inventory couples a binary to a commercial product"
  fi
  info "OK: distributed inventory binaries are plain signals/signalsctl (no commercial coupling)"
}

# ---------------------------------------------------------------------------
# API helpers (host side). Authenticated /status, auth-exempt /readyz.
# ---------------------------------------------------------------------------
api_status() {
  # api_status <base-url> -> JSON body on stdout, non-zero on non-200
  curl -fsS -H "Authorization: Bearer ${API_TOKEN}" "$1/status"
}

wait_ready() {
  # wait_ready <base-url> — /readyz 200 (auth-exempt) AND /status 200 (authed)
  local base="$1" i code
  for i in $(seq 1 60); do
    code="$(curl -s -o /dev/null -w '%{http_code}' "${base}/readyz" || true)"
    if [ "$code" = "200" ] && api_status "$base" >/dev/null 2>&1; then
      info "ready after ${i}s (/readyz 200 + authenticated /status 200)"
      return 0
    fi
    sleep 2
  done
  die "daemon never reached Ready (/readyz + authenticated /status)"
}

# Scheduled handoff ZIPs are named <instanceID>-t<targetID>-<ts>.zip where
# instanceID is the daemon's generated id (store.EnsureInstanceID()), NOT a
# fixed "signals-" prefix (internal/export/scheduled.go exportFilenameAt). The
# only other ZIPs in the shared dir are the explicitly-named manual exports
# (manual-export-<target>.zip, step (b)). So "scheduled ZIPs" = every *.zip
# except those.
list_scheduled_zips() {
  # list_scheduled_zips <dir> — one path per line, scheduled handoff ZIPs only
  find "$1" -maxdepth 1 -type f -name '*.zip' ! -name 'manual-export-*.zip' 2>/dev/null | sort
}

count_scheduled_zips() {
  # count_scheduled_zips <dir>
  list_scheduled_zips "$1" | grep -c . || true
}

count_zips() {
  # count_zips <dir> — all export ZIPs (manual + scheduled)
  find "$1" -maxdepth 1 -type f -name '*.zip' 2>/dev/null | wc -l | tr -d '[:space:]'
}

assert_three_targets_collected() {
  # assert_three_targets_collected <status-json>
  local json="$1" n_targets n_collected
  n_targets="$(printf '%s' "$json" | python3 -c '
import json,sys
d=json.load(sys.stdin)
print(len(d.get("targets",[])))')"
  assert_eq "$n_targets" "3" "status reports exactly 3 targets"
  # A target that has completed a cycle exposes a non-empty "last_collected"
  # marker (internal/api/server.go handleStatus: tInfo["last_collected"]).
  n_collected="$(printf '%s' "$json" | python3 -c '
import json,sys
d=json.load(sys.stdin)
print(sum(1 for t in d.get("targets",[]) if t.get("last_collected")))')"
  assert_ge "$n_collected" "3" "first collection covered ALL THREE targets"
}

# ===========================================================================
# PRIMARY PATH: DOCKER
# ===========================================================================
run_docker() {
  IMAGE_REF="$1"
  local base="http://127.0.0.1:${HOST_API_PORT}"

  start_databases
  write_signals_config cr947-pg1 cr947-pg2 cr947-mysql /exports
  mkdir -p "$EXPORT_DIR"
  # Admin-provision the shared EXCHANGE dir per the share-group contract
  # (RID-R003, #1036): setgid group-writable 2770, group = the share group —
  # NEVER 0777 (INV-RID-02). The one-shot root helper is the documented admin
  # init action (the runner user cannot chgrp to a group it is not in); the
  # daemon reaches the dir via its share-group membership (the image default
  # identity carries the share group), and handoff ZIPs inherit the group via
  # setgid.
  docker run --rm -u 0 -v "${EXPORT_DIR}:/x" busybox:1.37 \
    sh -c "chown :${SHARE_GID} /x && chmod 2770 /x"
  assert_no_commercial_dependency

  log "(f) Digest pull of the approved image + timed install"
  info "image: ${IMAGE_REF}"
  local t_start t_ready install_secs
  t_start="$(date +%s)"
  # Public pulls are anonymous. Private qualification uses the isolated reader.
  docker pull "$IMAGE_REF"

  log "(a) Documented install: run the published image, mount config + volume"
  info "entrypoint tini -- signals; config at /etc/signals/signals.yaml; /data volume"
  docker run -d --name cr947-signals --network "$NET" --group-add "$SHARE_GID" \
    -p "127.0.0.1:${HOST_API_PORT}:8081" \
    -e SIGNALS_API_TOKEN="$API_TOKEN" \
    -e SIGNALS_ALLOW_INSECURE_PG_TLS=true \
    -e PG1_PASSWORD="$PG_MON_PW" \
    -e PG2_PASSWORD="$PG_MON_PW" \
    -e MYSQL_PASSWORD="$MYSQL_MON_PW" \
    -v "cr947-data:/data" \
    -v "${CFG_DIR}/signals.yaml:/etc/signals/signals.yaml:ro" \
    -v "${EXPORT_DIR}:/exports" \
    "$IMAGE_REF" >/dev/null

  wait_ready "$base"
  t_ready="$(date +%s)"
  local daemon_uid
  daemon_uid="$(docker exec cr947-signals id -u)"
  [[ "$daemon_uid" =~ ^[1-9][0-9]*$ && "$daemon_uid" != 12345 ]] || die "invalid daemon uid"
  install_secs="$(( t_ready - t_start ))"
  log "(f) ELAPSED install time (pull -> Ready): ${install_secs}s"

  log "(a) First collection must cover ALL THREE targets"
  # Trigger one immediate cycle so the first collection is deterministic, then
  # assert all three targets collected. (The scheduler also runs independently;
  # the scheduled proof is step (c).)
  docker exec cr947-signals signalsctl collect now >/dev/null 2>&1 || true
  local status_json i
  for i in $(seq 1 30); do
    status_json="$(api_status "$base" || true)"
    if printf '%s' "$status_json" | python3 -c '
import json,sys
try:
    d=json.load(sys.stdin)
except Exception:
    sys.exit(1)
ok=sum(1 for t in d.get("targets",[]) if t.get("last_collected"))
sys.exit(0 if ok>=3 else 1)'; then
      break
    fi
    sleep 3
  done
  status_json="$(api_status "$base")"
  printf '%s\n' "$status_json"
  assert_three_targets_collected "$status_json"

  log "(b) MANUAL collect + export via signalsctl"
  # MANUAL collect is the real immediate-collection verb `collect now`
  # (cmd/signalsctl/main.go:120 -> POST /collect/now). The bare `collect`
  # parent is a cobra command GROUP with no Run (main.go:113-117); it only
  # prints help and exits 0 (a no-op — see #975). We must trigger the verb.
  docker exec cr947-signals signalsctl collect now
  # MANUAL export: this instance SIMULTANEOUSLY manages 2 PostgreSQL + 1 MySQL
  # targets, so the resolved default scope spans >1 engine. The product
  # correctly REFUSES an unscoped export with HTTP 400 heterogeneous_scope
  # (internal/export/export.go:45,666 -> internal/api/server.go:906-920,
  # MERC-R009: a report must truthfully represent ONE engine). The documented
  # remedy is to scope the export to one target via `--target-id <id-or-name>`
  # (docs/adoption-guide.md:96-103; cmd/signalsctl/main.go:304-312,355 resolves
  # a target NAME to its id through /status). Exercise a real, readable,
  # single-engine manual export for EACH target by name.
  local tgt out_rel
  for tgt in pg-primary pg-analytics mysql-reporting; do
    out_rel="${EXPORT_DIR}/manual-export-${tgt}.zip"
    docker exec cr947-signals signalsctl export \
      --target-id "$tgt" -o "/exports/manual-export-${tgt}.zip"
    [ -f "$out_rel" ] \
      || die "manual export ZIP for target '${tgt}' not written to shared dir"
    # The manual CLI export is mode 0600 owned by the daemon uid — by design
    # it is operator-scoped, NOT the share-group 0640 scheduled handoff — so the host
    # runner user cannot READ it on a real Linux bind mount (it could on Docker-
    # Desktop-for-Mac, which maps ownership, masking this). Verify the PK\x03\x04
    # magic + non-zero size as the OWNING uid via a throwaway reader, not the host.
    local magic bytes
    magic="$(docker run --rm --user "$daemon_uid:$daemon_uid" --group-add "$SHARE_GID" -v "${EXPORT_DIR}:/x:ro" busybox:1.37 \
      sh -c "head -c 4 '/x/manual-export-${tgt}.zip' | od -An -tx1 | tr -d ' '" 2>/dev/null)"
    assert_eq "$magic" "504b0304" "manual export '${tgt}' is a valid ZIP (PK magic, read as owning uid $daemon_uid)"
    bytes="$(docker run --rm --user "$daemon_uid:$daemon_uid" --group-add "$SHARE_GID" -v "${EXPORT_DIR}:/x:ro" busybox:1.37 \
      sh -c "wc -c < '/x/manual-export-${tgt}.zip'" 2>/dev/null | tr -d '[:space:]')"
    assert_ge "$bytes" "1" "manual export '${tgt}' is non-empty (${bytes} bytes)"
    info "OK: scoped manual export present at exports/manual-export-${tgt}.zip (${bytes} bytes)"
  done

  log "(c) GENUINELY SCHEDULED unattended collect + export (no manual trigger)"
  # Scheduled handoff ZIPs are named <instance>-t<id>-*.zip (distinct from the
  # manual-export.zip above). Record the baseline, then WAIT without issuing any
  # manual command and assert the scheduled ZIP count grows.
  local sched_before sched_after
  sched_before="$(count_scheduled_zips "$EXPORT_DIR")"
  # poll_interval is 15s; wait across multiple cycles untouched.
  info "baseline scheduled ZIPs: ${sched_before}; waiting ~90s with NO manual trigger"
  local _
  for _ in $(seq 1 30); do
    sched_after="$(count_scheduled_zips "$EXPORT_DIR")"
    if [ "$sched_after" -gt "$sched_before" ]; then
      break
    fi
    sleep 3
  done
  sched_after="$(count_scheduled_zips "$EXPORT_DIR")"
  info "scheduled handoff ZIPs now: ${sched_after}"
  list_scheduled_zips "$EXPORT_DIR"
  if [ "$sched_after" -le "$sched_before" ]; then
    docker logs cr947-signals | tail -40 >&2 || true
    die "no NEW scheduled export ZIP appeared without a manual trigger"
  fi
  info "OK: scheduled export produced new ZIP(s) unattended (${sched_before} -> ${sched_after})"

  log "(d) Mode 0${handoff_mode} handoff: a DIFFERENT-UID consumer in the share group reads the ZIP"
  # Pick a scheduled handoff ZIP and verify (1) it is mode 0640 with the share
  # group inherited from the setgid exchange dir (revised SAR-R002 / RID-R003,
  # #1036) and (2) a separate container running as a DIFFERENT non-root uid
  # whose ONLY route is its supplementary share-group membership (group_add)
  # can read it with NO ownership change. The daemon runs as the image user; the
  # consumer runs as 12345 + group_add ${SHARE_GID}.
  local zip_rel zip_mode zip_grp
  zip_rel="$(list_scheduled_zips "$EXPORT_DIR" | head -n1)"
  [ -n "$zip_rel" ] || die "no scheduled handoff ZIP to verify for cross-UID read"
  zip_mode="$(file_mode "$zip_rel")"
  assert_eq "$zip_mode" "$handoff_mode" "scheduled handoff ZIP matches the exact artifact contract"
  zip_grp="$(stat -c '%g' "$zip_rel" 2>/dev/null || stat -f '%g' "$zip_rel")"
  assert_eq "$zip_grp" "${SHARE_GID}" "handoff ZIP group inherited from the setgid exchange dir (share group ${SHARE_GID})"
  docker run --rm --user 12345:12345 --group-add "${SHARE_GID}" -v "${EXPORT_DIR}:/in:ro" \
    busybox:1.37 sh -c '
      set -e
      id
      f="$(find /in -maxdepth 1 -type f -name "*.zip" ! -name "manual-export-*.zip" | sort | head -n1)"
      [ -n "$f" ] || { echo "consumer found no handoff ZIP"; exit 1; }
      cp "$f" /tmp/consumer.zip
      unzip -p /tmp/consumer.zip manifest.json >/tmp/manifest.json
      test -s /tmp/manifest.json
      echo "consumer (uid $(id -u)) read $(wc -c < "$f") bytes from $f"
    '
  info "OK: different-uid (12345) share-group consumer read the 0${handoff_mode} handoff with no chown"

  log "(e) Persistence across restart on the same /data volume"
  local id_before id_after status_after n_after
  # /status surfaces instance_id top-level (internal/api/server.go handleStatus).
  id_before="$(api_status "$base" | python3 -c '
import json,sys
print(json.load(sys.stdin).get("instance_id",""))')"
  info "instance identity before restart: ${id_before:-<none>}"
  [ -n "$id_before" ] || die "/status returned no instance_id before restart"
  local snaps_before
  snaps_before="$(count_zips "$EXPORT_DIR")"
  docker restart cr947-signals >/dev/null
  wait_ready "$base"
  status_after="$(api_status "$base")"
  id_after="$(printf '%s' "$status_after" | python3 -c '
import json,sys
print(json.load(sys.stdin).get("instance_id",""))')"
  n_after="$(printf '%s' "$status_after" | python3 -c '
import json,sys
print(len(json.load(sys.stdin).get("targets",[])))')"
  assert_eq "$id_after" "$id_before" "instance identity survived restart (same /data volume)"
  assert_eq "$n_after" "3" "all 3 targets survived restart"
  local snaps_after
  snaps_after="$(count_zips "$EXPORT_DIR")"
  assert_ge "$snaps_after" "$snaps_before" "prior snapshot ZIPs persisted across restart"

  log "DOCKER clean-room PASS"
  info "install_time_seconds=${install_secs}"
}

# ===========================================================================
# SECONDARY PATH: HELM on kind
# ===========================================================================
run_helm() {
  IMAGE_REF="$1"
  local ns="cleanroom947"
  local release="cr947"

  command -v kind >/dev/null || die "kind not installed"
  command -v kubectl >/dev/null || die "kubectl not installed"
  command -v helm >/dev/null || die "helm not installed"

  start_databases

  log "Create kind cluster + load the candidate image from the approved registry (by digest)"
  kind_create_with_retry "$release" 120s
  docker pull "$IMAGE_REF"
  # Clean-room binding: what we load MUST be the immutable candidate. Verify the
  # pulled image's repo digest equals the candidate digest; fail closed on drift.
  local want_digest got_digest
  want_digest="${IMAGE_REF#*@}"
  got_digest="$(docker inspect --format '{{index .RepoDigests 0}}' "$IMAGE_REF" 2>/dev/null | sed 's/.*@//')"
  [ "$got_digest" = "$want_digest" ] || die "pulled image digest ${got_digest} != candidate ${want_digest}"
  info "verified: pulled image == immutable candidate ${want_digest}"
  # Tag locally + load into kind; the daemon runs THIS exact image with
  # pullPolicy=Never, so the candidate artifact is what runs — no runtime
  # registry pull, no tag/digest ambiguity, no post-install re-pin.
  docker tag "$IMAGE_REF" "$CLEANROOM_LOCAL_IMAGE"
  kind load docker-image "$CLEANROOM_LOCAL_IMAGE" --name "$release"

  # Make the host DB fixtures reachable from inside the cluster. The fixtures
  # live on docker network ${NET} and publish only to host loopback, so the kind
  # node (a container on the separate 'kind' network) cannot reach them via any
  # host gateway (172.17.0.1 gave connection refused). Join the kind node to
  # ${NET} and address each DB by its ${NET} container IP on its INTERNAL port;
  # pods route node -> ${NET} -> DB directly.
  docker network connect "$NET" "${release}-control-plane" \
    || die "could not join the kind node to ${NET}"
  local pg1_ip pg2_ip mysql_ip
  pg1_ip="$(docker inspect -f "{{ (index .NetworkSettings.Networks \"${NET}\").IPAddress }}" cr947-pg1)"
  pg2_ip="$(docker inspect -f "{{ (index .NetworkSettings.Networks \"${NET}\").IPAddress }}" cr947-pg2)"
  mysql_ip="$(docker inspect -f "{{ (index .NetworkSettings.Networks \"${NET}\").IPAddress }}" cr947-mysql)"
  [ -n "$pg1_ip" ] && [ -n "$pg2_ip" ] && [ -n "$mysql_ip" ] \
    || die "could not resolve DB fixture IPs on ${NET} (pg1='${pg1_ip}' pg2='${pg2_ip}' mysql='${mysql_ip}')"
  info "DB fixtures on ${NET}: pg1=${pg1_ip}:5432 pg2=${pg2_ip}:5432 mysql=${mysql_ip}:3306"

  # Chart under test: the corrected #976 chart. In-repo OSS source by default
  # (candidate #9's published chart is built from it); a published OCI tag when
  # CLEANROOM_CHART_VERSION is set. ACTIVE_CHART feeds the no-commercial-dep check.
  local chart verarg=()
  if [ -n "$CLEANROOM_CHART" ]; then
    chart="$CLEANROOM_CHART"
    info "chart: explicit candidate chart (${chart})"
  elif [ -n "$CLEANROOM_CHART_VERSION" ]; then
    chart="$PUBLIC_CHART"; verarg=(--version "$CLEANROOM_CHART_VERSION")
    info "chart: published OCI ${chart} ${CLEANROOM_CHART_VERSION}"
  else
    chart="$REPO_CHART"
    [ -f "${chart}/Chart.yaml" ] || die "in-repo chart not found at ${chart}"
    info "chart: in-repo corrected #976 chart (${chart})"
  fi
  ACTIVE_CHART="$chart"

  # Helm values: run the loaded candidate image (pullPolicy Never proves no
  # runtime registry pull), register all 3 targets via the chart's targets[]
  # list, enable scheduled export to a local dir on /data, supply monitoring
  # passwords via extraEnv (non-secret CI values). The API token is injected
  # through the chart's MANAGED path (api.tokenSecretName -> SIGNALS_API_TOKEN);
  # the corrected #976 chart denylists SIGNALS_API_TOKEN from extraEnv, so it
  # MUST come from a Secret, exactly like a real install.
  local lrepo ltag
  lrepo="${CLEANROOM_LOCAL_IMAGE%:*}"
  ltag="${CLEANROOM_LOCAL_IMAGE##*:}"
  mkdir -p "$WORK"
  cat >"${WORK}/values-helm.yaml" <<EOF
image:
  repository: ${lrepo}
  tag: "${ltag}"
  pullPolicy: Never
env: dev
api:
  port: 8081
  tokenSecretName: cr947-api
  tokenSecretKey: token
collector:
  pollInterval: 15s
export:
  onCollect: true
  dest: /data/exports
persistence:
  enabled: true
  size: 1Gi
extraEnv:
  - name: SIGNALS_ALLOW_INSECURE_PG_TLS
    value: "true"
  - name: SIGNALS_MIN_SNAPSHOT_INTERVAL
    value: "5s"
  - name: PG1_PASSWORD
    value: "${PG_MON_PW}"
  - name: PG2_PASSWORD
    value: "${PG_MON_PW}"
  - name: MYSQL_PASSWORD
    value: "${MYSQL_MON_PW}"
targets:
  - name: pg-primary
    engine: postgresql
    host: ${pg1_ip}
    port: 5432
    dbname: postgres
    user: signals
    sslmode: disable
    passwordEnv: PG1_PASSWORD
  - name: pg-analytics
    engine: postgresql
    host: ${pg2_ip}
    port: 5432
    dbname: postgres
    user: signals
    sslmode: disable
    passwordEnv: PG2_PASSWORD
  - name: mysql-reporting
    engine: mysql
    host: ${mysql_ip}
    port: 3306
    dbname: signals_fixture
    user: signals_ro
    sslmode: disable
    passwordEnv: MYSQL_PASSWORD
EOF

  # Render the chart, assert no commercial dependency, and prove the corrected
  # #976 chart actually renders the per-target engine (a pre-#976 chart would
  # drop it and silently treat the MySQL target as PostgreSQL).
  mkdir -p "$CFG_DIR"
  helm template "$release" "$chart" "${verarg[@]}" \
    -f "${WORK}/values-helm.yaml" >"${CFG_DIR}/rendered.yaml"
  cp "${CFG_DIR}/rendered.yaml" "${CFG_DIR}/signals.yaml"
  assert_no_commercial_dependency
  grep -q 'engine: mysql' "${CFG_DIR}/rendered.yaml" \
    || die "rendered chart config missing 'engine: mysql' — the chart under test must be the corrected #976 chart"
  grep -q 'engine: postgresql' "${CFG_DIR}/rendered.yaml" \
    || die "rendered chart config missing 'engine: postgresql'"
  grep -cE 'engine: (postgresql|mysql)' "${CFG_DIR}/rendered.yaml"

  log "Install the corrected chart; candidate image loaded into kind (pullPolicy Never)"
  kubectl create namespace "$ns"
  # Supply the API bearer token through the chart's managed Secret path — the
  # same mechanism a real install uses; the chart injects it as SIGNALS_API_TOKEN.
  kubectl -n "$ns" create secret generic cr947-api --from-literal=token="${API_TOKEN}"
  helm install "$release" "$chart" "${verarg[@]}" \
    -n "$ns" -f "${WORK}/values-helm.yaml" \
    --wait --timeout 180s || { kubectl -n "$ns" describe pods; die "helm install failed"; }
  kubectl -n "$ns" rollout status deploy -l app.kubernetes.io/name=signals --timeout 180s \
    || kubectl -n "$ns" rollout status deploy --timeout 180s

  log "(a) Ready + first collection covers ALL THREE targets (Helm)"
  local base
  # Port-forward on a HIGH host port (never 8080/8443). Record the PID globally
  # so the EXIT cleanup tears it down; do NOT use a RETURN trap (it would re-fire
  # on every later function return against an out-of-scope local under set -u).
  kubectl -n "$ns" port-forward "svc/${release}-signals" "${HOST_API_PORT}:8081" \
    >/dev/null 2>&1 &
  PF_PID=$!
  base="http://127.0.0.1:${HOST_API_PORT}"
  sleep 5
  wait_ready "$base"
  # Trigger one immediate cycle for determinism (the scheduler also runs; (c)
  # proves the scheduled path), then poll until all three targets report a
  # completed collection — same bounded poll as the Docker leg, so a first cycle
  # that has not finished yet does not race the assertion.
  local pod status_json i
  pod="$(kubectl -n "$ns" get pod -l app.kubernetes.io/name=signals -o jsonpath='{.items[0].metadata.name}')"
  kubectl -n "$ns" exec "$pod" -c signals -- signalsctl collect now >/dev/null 2>&1 || true
  for i in $(seq 1 30); do
    status_json="$(api_status "$base" || true)"
    if printf '%s' "$status_json" | python3 -c '
import json,sys
try:
    d=json.load(sys.stdin)
except Exception:
    sys.exit(1)
ok=sum(1 for t in d.get("targets",[]) if t.get("last_collected"))
sys.exit(0 if ok>=3 else 1)'; then
      break
    fi
    sleep 3
  done
  status_json="$(api_status "$base")"
  printf '%s\n' "$status_json"
  assert_three_targets_collected "$status_json"

  log "(c) Scheduled unattended export inside the pod (no manual trigger)"
  local sched_before sched_after _
  # Scheduled handoff ZIPs land in /data/exports as <instanceID>-t<id>-<ts>.zip.
  # The Helm path issues NO manual export, so every *.zip there is scheduled.
  # shellcheck disable=SC2016
  sched_before="$(kubectl -n "$ns" exec "$pod" -- sh -c 'find /data/exports -maxdepth 1 -type f -name "*.zip" 2>/dev/null | wc -l' | tr -d '[:space:]')"
  for _ in $(seq 1 30); do
    # shellcheck disable=SC2016
    sched_after="$(kubectl -n "$ns" exec "$pod" -- sh -c 'find /data/exports -maxdepth 1 -type f -name "*.zip" 2>/dev/null | wc -l' | tr -d '[:space:]')"
    if [ "${sched_after:-0}" -gt "${sched_before:-0}" ]; then break; fi
    sleep 3
  done
  assert_ge "${sched_after:-0}" "$(( sched_before + 1 ))" "scheduled export produced a new ZIP in-pod (Helm)"

  log "(d) Helm scheduled handoff 0${handoff_mode}"
  local mode
  # Revised SAR-R002 (#1036): the handoff ZIP is group-read 0640, never
  # world-read; in-cluster the pod's fsGroup/volume group carries access.
  # SC2016: the $f / $() are intentionally evaluated by the pod's shell, not the host.
  # shellcheck disable=SC2016
  mode="$(kubectl -n "$ns" exec "$pod" -- sh -c 'f=$(find /data/exports -maxdepth 1 -type f -name "*.zip" | sort | head -n1); stat -c %a "$f"')"
  assert_eq "$mode" "$handoff_mode" "Helm scheduled handoff ZIP matches the exact artifact contract"

  log "HELM clean-room PASS"
}

# ===========================================================================
# NATIVE-BINARY PATH: the actual independently-distributed binary artifacts
# ===========================================================================
# This proves the NATIVE DISTRIBUTION path — the signals / signalsctl Linux
# amd64 binaries that release-staged.yml build-stage builds ONCE into dist/,
# records in dist/inventory.json (one `binary:<file>` entry per file with its
# sha256) + dist/SHA256SUMS, and uploads as the CI artifact
# `release-artifacts-<version>`. On a GitHub-hosted ubuntu-24.04 runner
# (linux/amd64) these run NATIVELY — no container, no QEMU. The crux: the path
# is qualified ONLY if every distributed binary verifies against the
# DISTRIBUTED SHA256SUMS (sha256sum -c; fail closed on any mismatch).
#
# The 3 fixtures (2 PostgreSQL + 1 MySQL) still run as Docker containers on the
# runner; the native daemon connects to them over 127.0.0.1 published high
# ports. "restart" = SIGTERM the native process + relaunch it on the SAME
# local data dir.
NATIVE_PID=""
NATIVE_BIN_DIR=""

# native_platform — the GOOS-GOARCH suffix of the binaries we run. The runner
# is linux/amd64; assert it so a mis-provisioned runner fails loud instead of
# silently skipping the native proof.
native_platform() {
  local os arch
  os="$(uname -s | tr '[:upper:]' '[:lower:]')"
  case "$(uname -m)" in
    x86_64|amd64) arch="amd64" ;;
    aarch64|arm64) arch="arm64" ;;
    *) die "unsupported runner arch '$(uname -m)' for the native path" ;;
  esac
  printf '%s-%s' "$os" "$arch"
}

# download_and_verify_binaries — pull the release-artifacts-<version> bundle
# from the build run, then VERIFY every binary against the DISTRIBUTED
# dist/SHA256SUMS. Fail closed on any mismatch. Sets NATIVE_BIN_DIR to the
# directory holding the verified binaries.
download_and_verify_binaries() {
  # download_and_verify_binaries <build-run-id> <version> <dist-dir>
  local run_id="$1" version="$2" dist="$3"
  command -v gh >/dev/null || die "gh CLI not installed (needed to download the build-run artifact)"
  mkdir -p "$dist"
  log "Download the distributed native artifacts (build run ${run_id})"
  info "artifact: release-artifacts-${version} from build run ${run_id}"
  if [[ -n ${PRIVATE_RECEIPT:-} ]]; then
    bash "$(dirname "${BASH_SOURCE[0]}")/../private-assets.sh" fetch "$PRIVATE_RECEIPT" "$dist" "$run_id"
  else
    gh run download "$run_id" -n "release-artifacts-${version}" -D "$dist" \
    || die "could not download release-artifacts-${version} from run ${run_id}"
  fi
  [ -f "${dist}/SHA256SUMS" ] || die "distributed bundle has no SHA256SUMS (cannot verify the native path)"
  [ -f "${dist}/inventory.json" ] || die "distributed bundle has no inventory.json"

  log "VERIFY every distributed binary against the DISTRIBUTED SHA256SUMS"
  info "this is the crux: the native path qualifies ONLY if checksums verify"
  # sha256sum -c reads the distributed SHA256SUMS and re-hashes each listed file
  # in dist/. Fail closed on ANY mismatch / missing file. The SHA256SUMS lists
  # relative './' paths, so run it from inside dist/.
  ( cd "$dist" && sha256sum -c SHA256SUMS )
  info "OK: all distributed artifacts verified against dist/SHA256SUMS"

  # Cross-check: the binary we are about to RUN is recorded in the immutable
  # inventory.json with a sha256 that matches the distributed file. This binds
  # the executed binary to the recorded release inventory (not just SHA256SUMS).
  local plat sig_bin ctl_bin inv_sig run_sig
  plat="$(native_platform)"
  sig_bin="signals-${plat}"
  ctl_bin="signalsctl-${plat}"
  [ -f "${dist}/${sig_bin}" ] || die "distributed bundle missing ${sig_bin}"
  [ -f "${dist}/${ctl_bin}" ] || die "distributed bundle missing ${ctl_bin}"
  inv_sig="$(python3 -c '
import json,sys
inv=json.load(open(sys.argv[1]))
want="binary:"+sys.argv[2]
for a in inv["artifacts"]:
    if a.get("name")==want:
        print(a.get("sha256","")); break
' "${dist}/inventory.json" "$sig_bin")"
  run_sig="$(sha256sum "${dist}/${sig_bin}" | awk '{print $1}')"
  [ -n "$inv_sig" ] || die "inventory.json has no entry for binary:${sig_bin}"
  assert_eq "$run_sig" "$inv_sig" "executed ${sig_bin} matches the inventory-recorded sha256"

  NATIVE_BIN_DIR="$dist"
  info "verified native binaries: ${sig_bin}, ${ctl_bin} (+ their arm64/darwin peers)"
}

# signalsctl_native — invoke the distributed signalsctl against the native
# daemon's high-port API with the local token. Mirrors the docker path's
# `docker exec ... signalsctl ...` but runs the HOST binary directly.
signalsctl_native() {
  SIGNALS_API_TOKEN="$API_TOKEN" \
    "${NATIVE_BIN_DIR}/signalsctl-$(native_platform)" \
    --api-addr "http://127.0.0.1:${HOST_API_PORT}" "$@"
}

# start_native_daemon — launch the distributed signals daemon as a background
# host process on the LOCAL data dir + config. Runs as the runner's own
# (non-root) user. Returns once Ready.
start_native_daemon() {
  # start_native_daemon <data-dir> <config-path> <log-file>
  local datadir="$1" cfg="$2" logf="$3"
  mkdir -p "$datadir"
  log "(a) Documented NATIVE install: run the distributed signals daemon"
  info "binary: ${NATIVE_BIN_DIR}/signals-$(native_platform) (uid $(id -u), non-root)"
  info "config: ${cfg}; data dir: ${datadir}; export dir: ${EXPORT_DIR}"
  # Env: the API token, the loopback-insecure-TLS allowance (fixtures speak
  # plaintext on loopback), and one monitoring password per target. Listen on
  # the high port (never 8080/8443). The config file governs everything else.
  SIGNALS_API_TOKEN="$API_TOKEN" \
  SIGNALS_ALLOW_INSECURE_PG_TLS=true \
  SIGNALS_LISTEN_ADDR="0.0.0.0:${HOST_API_PORT}" \
  PG1_PASSWORD="$PG_MON_PW" \
  PG2_PASSWORD="$PG_MON_PW" \
  MYSQL_PASSWORD="$MYSQL_MON_PW" \
    "${NATIVE_BIN_DIR}/signals-$(native_platform)" -config "$cfg" \
    >"$logf" 2>&1 &
  NATIVE_PID=$!
  info "native daemon started (pid ${NATIVE_PID})"
}

# stop_native_daemon — SIGTERM the native daemon and wait for a GRACEFUL exit
# (the daemon joins its collector + shuts the API down on SIGTERM, main.go).
stop_native_daemon() {
  local i
  [ -n "$NATIVE_PID" ] || return 0
  if ! kill -0 "$NATIVE_PID" 2>/dev/null; then
    NATIVE_PID=""
    return 0
  fi
  kill -TERM "$NATIVE_PID" 2>/dev/null || true
  for i in $(seq 1 30); do
    if ! kill -0 "$NATIVE_PID" 2>/dev/null; then
      info "native daemon (pid ${NATIVE_PID}) exited gracefully after ~$(( i - 1 ))s"
      NATIVE_PID=""
      return 0
    fi
    sleep 1
  done
  die "native daemon did not exit within the graceful SIGTERM deadline"
}

run_native() {
  # run_native <build-run-id> <version>
  local run_id="$1" version="$2"
  local base="http://127.0.0.1:${HOST_API_PORT}"
  local dist="${WORK}/dist"
  local datadir="${WORK}/data"
  local cfg="${CFG_DIR}/signals.yaml"
  local logf="${WORK}/signals-daemon.log"
  IMAGE_REF=""  # native path has no image; (g) uses the native assertion.

  download_and_verify_binaries "$run_id" "$version" "$dist"
  if [[ -n ${PRIVATE_RECEIPT:-} ]]; then
    local kit="signals-${version}.tar.gz"
    local digest
    digest=$(jq -er --arg key "binary:$kit" '.artifacts[] | select(.name == $key) | .sha256' "$dist/inventory.json")
    echo "$digest  $dist/$kit" | sha256sum --strict -c -
    cp "$dist/$kit" "${RUNNER_TEMP:?}/$kit"
  fi
  chmod +x "${dist}/signals-$(native_platform)" "${dist}/signalsctl-$(native_platform)"

  start_databases
  mkdir -p "$EXPORT_DIR"
  write_native_config "${datadir}/signals.db" "$EXPORT_DIR" "0.0.0.0:${HOST_API_PORT}"
  assert_no_commercial_dependency_native "$dist"

  log "(f) Timed NATIVE install (launch distributed binary -> Ready)"
  local t_start t_ready install_secs
  t_start="$(date +%s)"
  start_native_daemon "$datadir" "$cfg" "$logf"
  wait_ready "$base"
  t_ready="$(date +%s)"
  install_secs="$(( t_ready - t_start ))"
  log "(f) ELAPSED native install time (launch -> Ready): ${install_secs}s"

  log "(a) First collection must cover ALL THREE targets"
  signalsctl_native collect now >/dev/null 2>&1 || true
  local status_json i
  for i in $(seq 1 30); do
    status_json="$(api_status "$base" || true)"
    if printf '%s' "$status_json" | python3 -c '
import json,sys
try:
    d=json.load(sys.stdin)
except Exception:
    sys.exit(1)
ok=sum(1 for t in d.get("targets",[]) if t.get("last_collected"))
sys.exit(0 if ok>=3 else 1)'; then
      break
    fi
    sleep 3
  done
  status_json="$(api_status "$base")"
  printf '%s\n' "$status_json"
  assert_three_targets_collected "$status_json"

  log "(b) MANUAL collect + export via the distributed signalsctl"
  # Same contract as the docker path: `collect now` is the real immediate verb
  # (the bare `collect` is a no-op command group, #975). The instance manages
  # >1 engine, so an unscoped export is correctly REFUSED (400
  # heterogeneous_scope, MERC-R009); scope per target by name (#975 remedy).
  signalsctl_native collect now
  local tgt out_rel
  for tgt in pg-primary pg-analytics mysql-reporting; do
    out_rel="${EXPORT_DIR}/manual-export-${tgt}.zip"
    signalsctl_native export --target-id "$tgt" -o "$out_rel"
    [ -f "$out_rel" ] \
      || die "manual export ZIP for target '${tgt}' not written to shared dir"
    local magic bytes
    magic="$(head -c 4 "$out_rel" | od -An -tx1 | tr -d ' ')"
    assert_eq "$magic" "504b0304" "manual export '${tgt}' is a valid ZIP (PK magic)"
    bytes="$(wc -c < "$out_rel" | tr -d '[:space:]')"
    assert_ge "$bytes" "1" "manual export '${tgt}' is non-empty (${bytes} bytes)"
    info "OK: scoped manual export present at exports/manual-export-${tgt}.zip (${bytes} bytes)"
  done

  log "(c) GENUINELY SCHEDULED unattended collect + export (no manual trigger)"
  local sched_before sched_after
  sched_before="$(count_scheduled_zips "$EXPORT_DIR")"
  info "baseline scheduled ZIPs: ${sched_before}; waiting ~90s with NO manual trigger"
  local _
  for _ in $(seq 1 30); do
    sched_after="$(count_scheduled_zips "$EXPORT_DIR")"
    if [ "$sched_after" -gt "$sched_before" ]; then
      break
    fi
    sleep 3
  done
  sched_after="$(count_scheduled_zips "$EXPORT_DIR")"
  info "scheduled handoff ZIPs now: ${sched_after}"
  list_scheduled_zips "$EXPORT_DIR"
  if [ "$sched_after" -le "$sched_before" ]; then
    tail -40 "$logf" >&2 || true
    die "no NEW scheduled export ZIP appeared without a manual trigger"
  fi
  info "OK: scheduled export produced new ZIP(s) unattended (${sched_before} -> ${sched_after})"

  log "(d) Mode 0${handoff_mode} handoff: a DIFFERENT-UID consumer in the ZIP's group reads it"
  # The native daemon runs as the runner's user; the handoff ZIP is forced 0640
  # (revised SAR-R002, #1036) with the group it inherited from the export dir /
  # the daemon's identity. A separate NON-ROOT consumer at a DIFFERENT uid,
  # joined to THAT group as a supplementary group (the share-group mechanism,
  # RID-R003), must read it with no ownership change. The export dir is on
  # local disk, so the consumer is a busybox container at uid 12345 +
  # group_add <zip-group> with the dir bind-mounted read-only.
  local zip_rel zip_mode zip_grp
  zip_rel="$(list_scheduled_zips "$EXPORT_DIR" | head -n1)"
  [ -n "$zip_rel" ] || die "no scheduled handoff ZIP to verify for cross-UID read"
  zip_mode="$(file_mode "$zip_rel")"
  assert_eq "$zip_mode" "$handoff_mode" "scheduled handoff ZIP matches the exact artifact contract"
  zip_grp="$(stat -c '%g' "$zip_rel" 2>/dev/null || stat -f '%g' "$zip_rel")"
  docker run --rm --user "12345:12345" --group-add "${zip_grp}" -v "${EXPORT_DIR}:/in:ro" \
    busybox:1.37 sh -c '
      set -e
      id
      f="$(find /in -maxdepth 1 -type f -name "*.zip" ! -name "manual-export-*.zip" | sort | head -n1)"
      [ -n "$f" ] || { echo "consumer found no handoff ZIP"; exit 1; }
      cp "$f" /tmp/consumer.zip
      unzip -p /tmp/consumer.zip manifest.json >/tmp/manifest.json
      test -s /tmp/manifest.json
      echo "consumer (uid $(id -u)) read $(wc -c < "$f") bytes from $f"
    '
  info "OK: different-uid (12345) share-group consumer read the 0${handoff_mode} handoff with no chown"

  log "(e) Persistence across a NATIVE restart on the same local data dir"
  # "restart" = SIGTERM the native process (graceful) + relaunch on the SAME
  # data dir. Instance identity + all 3 targets + prior snapshot ZIPs persist.
  local id_before id_after status_after n_after snaps_before snaps_after
  id_before="$(api_status "$base" | python3 -c '
import json,sys
print(json.load(sys.stdin).get("instance_id",""))')"
  info "instance identity before restart: ${id_before:-<none>}"
  [ -n "$id_before" ] || die "/status returned no instance_id before restart"
  snaps_before="$(count_zips "$EXPORT_DIR")"
  stop_native_daemon
  start_native_daemon "$datadir" "$cfg" "$logf"
  wait_ready "$base"
  status_after="$(api_status "$base")"
  id_after="$(printf '%s' "$status_after" | python3 -c '
import json,sys
print(json.load(sys.stdin).get("instance_id",""))')"
  n_after="$(printf '%s' "$status_after" | python3 -c '
import json,sys
print(len(json.load(sys.stdin).get("targets",[])))')"
  assert_eq "$id_after" "$id_before" "instance identity survived native restart (same data dir)"
  assert_eq "$n_after" "3" "all 3 targets survived native restart"
  snaps_after="$(count_zips "$EXPORT_DIR")"
  assert_ge "$snaps_after" "$snaps_before" "prior snapshot ZIPs persisted across native restart"

  stop_native_daemon
  log "NATIVE clean-room PASS"
  info "install_time_seconds=${install_secs}"
}

# ===========================================================================
# Cleanup — leave no containers/clusters behind (Mac-RAM / CI hygiene).
# ===========================================================================
cleanup() {
  local rc=$?
  log "Cleanup"
  if [ "$rc" -ne 0 ]; then
    # Capture the daemon + fixture logs BEFORE teardown — a "never reached Ready"
    # failure is undiagnosable without the daemon's boot log (config validation,
    # target connect, etc.). Also dump the pods for the Helm path.
    echo "=== diagnostics (rc=${rc}): signals daemon log before teardown ===" >&2
    docker logs --tail 150 cr947-signals >&2 2>&1 || true
    if [ -n "${WORK:-}" ] && [ -f "${WORK}/signals-daemon.log" ]; then
      echo "=== diagnostics (rc=${rc}): NATIVE signals daemon log ===" >&2
      tail -150 "${WORK}/signals-daemon.log" >&2 2>&1 || true
    fi
    if command -v kubectl >/dev/null 2>&1; then
      kubectl get pods,events -A >&2 2>&1 || true
      kubectl logs -l app.kubernetes.io/name=signals --all-containers --tail=150 >&2 2>&1 || true
      kubectl logs -l app.kubernetes.io/name=signals --all-containers --previous --tail=150 >&2 2>&1 || true
    fi
  fi
  # Stop the Helm-path port-forward (if any).
  if [ -n "${PF_PID:-}" ]; then
    kill "$PF_PID" 2>/dev/null || true
  fi
  # Stop the native daemon process (if any) before removing its fixtures.
  if [ -n "${NATIVE_PID:-}" ] && kill -0 "$NATIVE_PID" 2>/dev/null; then
    kill -TERM "$NATIVE_PID" 2>/dev/null || true
    sleep 2
    kill -KILL "$NATIVE_PID" 2>/dev/null || true
  fi
  docker rm -f cr947-signals cr947-pg1 cr947-pg2 cr947-mysql >/dev/null 2>&1 || true
  docker volume rm cr947-data >/dev/null 2>&1 || true
  docker network rm "$NET" >/dev/null 2>&1 || true
  if command -v kind >/dev/null 2>&1; then
    kind delete cluster --name cr947 >/dev/null 2>&1 || true
  fi
  if [ "$rc" -ne 0 ]; then
    printf '\nstandalone-cleanroom.sh FAILED (rc=%s)\n' "$rc" >&2
  fi
  exit "$rc"
}

# #991: NO candidate-specific native defaults. The caller MUST supply the
# build-run id + version — pre-merge from the central approved test-artifact
# config (.github/pre-merge-test-image.env), release from the candidate build
# run + version. main() fails closed if either is missing.

resolve_image() {
  # resolve_image <arg> -> prints the validated digest-pinned image ref. REQUIRED;
  # no candidate-specific default (#991) — pre-merge passes the approved config
  # ref, release passes the candidate inventory digest. Fails closed otherwise.
  local image="${1:-}"
  [ -n "$image" ] || die "image ref required (approved pre-merge config or candidate inventory; no default, #991)"
  case "$image" in
    *@sha256:*) : ;;
    *) die "image must be pinned by digest (…@sha256:...), got '$image'" ;;
  esac
  if [[ -n ${CANDIDATE_IMAGE_DIGEST:-} ]]; then
    bash "$(dirname "$0")/candidate-runtime.sh" private "$image" || die "candidate inventory mismatch"
  fi
  printf '%s' "$image"
}

main() {
  local mode="${1:-docker}"
  if [ "${1:-}" = "--approved-baseline" ]; then
    shift
    mode="${1:?missing baseline mode}"
    # Read fixed fields as data, never source a file from the checkout.
    local config
    config="$(dirname "${BASH_SOURCE[0]}")/../../../.github/pre-merge-test-image.env"
    case "$mode" in
      docker|helm)
        grep -Fxq "PRE_MERGE_IMAGE_REF=${2:?missing image}" "$config" || die "unexpected baseline image" ;;
      native)
        grep -Fxq "PRE_MERGE_BUILD_RUN_ID=${2:?missing run}" "$config" || die "unexpected baseline build"
        grep -Fxq "PRE_MERGE_VERSION=${3:?missing version}" "$config" || die "unexpected baseline version" ;;
      *) die "invalid baseline mode" ;;
    esac
    if grep -Fxq 'PRE_MERGE_VERSION=2.0.0-beta.4' "$config"; then
      handoff_mode=644
      info "Historical Beta4 compatibility check only. Current handoff acceptance requires the built image."
    fi
  fi
  trap cleanup EXIT
  case "$mode" in
    docker|helm)
      local image
      image="$(resolve_image "${2:-}")"
      log "Standalone clean-room (#947): mode=${mode}, image=${image}"
      info "boundary: digest-pinned image pull; NO Analyzer/Workbench/Insight/license/registry.elevarq.com"
      case "$mode" in
        docker) run_docker "$image" ;;
        helm)   run_helm "$image" ;;
      esac
      ;;
    native)
      # native <build-run-id> <version> — the independently-distributed BINARY
      # artifacts from the release inventory (verified vs their SHA-256). REQUIRED
      # (no candidate-specific default, #991): pre-merge supplies the approved
      # config build-run; release supplies the candidate build-run.
      local run_id="${2:-}" version="${3:-}"
      [ -n "$run_id" ]  || die "native build-run id required (approved pre-merge config or candidate build run; no default, #991)"
      [ -n "$version" ] || die "native version required (no default, #991)"
      log "Standalone clean-room (#947): mode=native, build_run=${run_id}, version=${version}"
      info "boundary: distributed BINARY artifacts (sha256-verified); NO Analyzer/Workbench/Insight/license/registry.elevarq.com"
      run_native "$run_id" "$version"
      ;;
    *) die "unknown mode '$mode' (want: docker | helm | native)" ;;
  esac
}

main "$@"
