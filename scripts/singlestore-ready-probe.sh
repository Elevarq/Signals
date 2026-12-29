#!/usr/bin/env bash
#
# singlestore-ready-probe.sh — sourceable system-view readiness gate for the
# SingleStore live qualification (SLQ-R011; Elevarq/Signals#981).
#
# On a cold singlestoredb-dev fixture the authenticated handshake (SELECT 1 —
# the service-container health check) succeeds while the information_schema
# MV_* cluster-metadata views are still unqueryable, so the daemon's first
# collection cycle fails EVERY collector with execution_error at once. This
# gate probes the same surfaces the collectors read — MV_NODES and
# MV_SYSINFO_DISK — as the monitoring user, with a bounded retry, so a cold
# fixture either warms up or reds the gate with a readiness error before any
# daemon run. Mirrors the authenticated-readiness hardening of #943/#974.

# Two representative collector surfaces in one client invocation: cluster
# metadata (MV_NODES -> nodes_v1) and per-node sysinfo (MV_SYSINFO_DISK ->
# sysinfo_disk_v1) — both were in the #981 cold-fixture failure set.
SINGLESTORE_READY_PROBE_SQL='SELECT COUNT(*) FROM information_schema.MV_NODES; SELECT COUNT(*) FROM information_schema.MV_SYSINFO_DISK'

# wait_singlestore_mv_ready <sql-runner> [tries] [delay-seconds]
#
# <sql-runner> is a command or function taking one SQL argument and executing
# it as the monitoring user. Attempts are quiet (a cold view is expected, not
# noteworthy); on exhausting the bound a final attempt runs with diagnostics
# surfaced on stderr, so a genuine readiness failure is never hidden.
wait_singlestore_mv_ready() {
  local runner="$1" tries="${2:-45}" delay="${3:-2}" i
  for i in $(seq 1 "${tries}"); do
    if "${runner}" "${SINGLESTORE_READY_PROBE_SQL}" >/dev/null 2>&1; then
      return 0
    fi
    [ "${i}" -lt "${tries}" ] && sleep "${delay}"
  done
  echo "SingleStore system views (MV_NODES/MV_SYSINFO_DISK) not queryable after ${tries} attempts — last-attempt diagnostics:" >&2
  "${runner}" "${SINGLESTORE_READY_PROBE_SQL}" >/dev/null || true
  return 1
}
