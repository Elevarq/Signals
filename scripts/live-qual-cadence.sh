#!/usr/bin/env bash

# Shared by the ClickHouse, MySQL, MariaDB and SingleStore live drivers.
# A read-only count observes committed snapshots only. Query errors must
# stop qualification rather than turning into a synthetic zero count.
cadence_count() {
  sqlite3 -readonly -cmd '.timeout 1000' "$1" 'SELECT COUNT(*) FROM snapshots;'
}

run_daemon() {
  local dbpath="$1" poll="$2" min="$3" seconds="$4"
  SS_RO_PASSWORD='signals_ro_pw' \
  SIGNALS_DB_PATH="${dbpath}" \
  SIGNALS_POLL_INTERVAL="${poll}" \
  SIGNALS_MIN_SNAPSHOT_INTERVAL="${min}" \
  SIGNALS_API_TOKEN="${TOKEN}" \
  SIGNALS_LISTEN_ADDR="${ADDR}" \
  SIGNALS_ALLOW_INSECURE_PG_TLS='true' \
    "${BIN}" --config "${CONFIG}" > "${WORK}/daemon.log" 2>&1 &
  DAEMON_PID=$!
  local waited=0
  while [ "${waited}" -lt "${seconds}" ]; do
    kill -0 "${DAEMON_PID}" 2>/dev/null || { cat "${WORK}/daemon.log"; die "daemon exited early"; }
    sleep 2; waited=$((waited + 2))
  done

  # The full 16s/8s observation windows end on 2s poll boundaries. Sending
  # SIGTERM there can cancel the final queries. Wait for the next atomic
  # commit and still verify every snapshot, including any partial ones.
  local before_stop current deadline
  before_stop="$(cadence_count "${dbpath}")" || die "cannot read cadence store"
  deadline=$((SECONDS + 60))
  while :; do
    kill -0 "${DAEMON_PID}" 2>/dev/null || die "daemon exited before cadence commit"
    current="$(cadence_count "${dbpath}")" || die "cannot read cadence store"
    if [ "${current}" -gt "${before_stop}" ]; then break; fi
    [ "${SECONDS}" -lt "${deadline}" ] || die "no new cadence snapshot within 60s"
    sleep 0.1
  done
  say "cadence: observed ${seconds}s and next commit (${before_stop} -> ${current})"
  kill -TERM "${DAEMON_PID}" || die "daemon exited before shutdown"
  wait "${DAEMON_PID}" || die "daemon shutdown failed"
  DAEMON_PID=""
}
