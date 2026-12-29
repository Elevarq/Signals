#!/usr/bin/env bash
#
# singlestore-ready-probe-test.sh — behavioral tests for
# wait_singlestore_mv_ready (SLQ-R011, TC-SLQ-12/13/14; Elevarq/Signals#981).
#
# Drives the probe with a stub SQL runner so every acceptance case runs in
# milliseconds with no SingleStore: a warm fixture probes exactly once, a
# cold-then-warm fixture recovers within the bound, and a persistently cold
# fixture reds the gate loudly (bounded attempts + final diagnostics on
# stderr), never proceeding.

set -uo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROBE="${HERE}/singlestore-ready-probe.sh"

fail=0
ok()  { printf 'ok  %s\n' "$*"; }
bad() { printf 'BAD %s\n' "$*"; fail=1; }

[ -f "${PROBE}" ] || { bad "missing ${PROBE}"; exit 1; }
# shellcheck source=scripts/singlestore-ready-probe.sh
source "${PROBE}"

TMP="$(mktemp -d)"
trap 'rm -rf "${TMP}"' EXIT
COUNT="${TMP}/count"
reset_runner() { echo 0 > "${COUNT}"; READY_AT="$1"; }

# Stub runner: one invocation per probe attempt; cold (non-zero, with
# diagnostic stderr) until the READY_AT-th call, warm afterwards.
stub_runner() {
  local n
  n="$(cat "${COUNT}")"; n=$((n + 1)); echo "${n}" > "${COUNT}"
  echo "stub diagnostics: probing [$1] (call ${n})" >&2
  if [ "${n}" -lt "${READY_AT}" ]; then return 1; fi
  echo "1"
}
attempts() { cat "${COUNT}"; }

# --- the probe must exercise the real collector surfaces, never SELECT 1 ----
if grep -q 'MV_NODES' <<< "${SINGLESTORE_READY_PROBE_SQL}" \
   && grep -q 'MV_SYSINFO_DISK' <<< "${SINGLESTORE_READY_PROBE_SQL}" \
   && grep -q 'information_schema' <<< "${SINGLESTORE_READY_PROBE_SQL}"; then
  ok "probe reads the representative information_schema MV_* collector surfaces"
else
  bad "probe SQL does not read the representative MV_* surfaces: ${SINGLESTORE_READY_PROBE_SQL}"
fi

# --- TC-SLQ-13: immediately-warm fixture probes exactly once (boundary) -----
reset_runner 1
if wait_singlestore_mv_ready stub_runner 5 0 2>/dev/null; then
  ok "TC-SLQ-13: warm fixture passes"
else
  bad "TC-SLQ-13: warm fixture should pass"
fi
if [ "$(attempts)" = "1" ]; then
  ok "TC-SLQ-13: exactly one attempt on the happy path"
else
  bad "TC-SLQ-13: expected 1 attempt, got $(attempts)"
fi

# --- TC-SLQ-12: cold-then-warm recovers within the bound (normal) -----------
reset_runner 3
if wait_singlestore_mv_ready stub_runner 5 0 2>/dev/null; then
  ok "TC-SLQ-12: cold-then-warm fixture recovers"
else
  bad "TC-SLQ-12: cold-then-warm fixture should recover within the bound"
fi
if [ "$(attempts)" = "3" ]; then
  ok "TC-SLQ-12: recovered on attempt 3 (2 cold + 1 warm)"
else
  bad "TC-SLQ-12: expected 3 attempts, got $(attempts)"
fi

# --- TC-SLQ-14: persistently cold reds the gate loudly (failure) ------------
reset_runner 999
err="$(wait_singlestore_mv_ready stub_runner 4 0 2>&1 >/dev/null)"
rc=$?
if [ "${rc}" -ne 0 ]; then
  ok "TC-SLQ-14: persistently cold fixture returns non-zero"
else
  bad "TC-SLQ-14: persistently cold fixture must fail"
fi
# 4 bounded quiet attempts + 1 final loud diagnostic attempt
if [ "$(attempts)" = "5" ]; then
  ok "TC-SLQ-14: attempts bounded (4 quiet + 1 loud diagnostic)"
else
  bad "TC-SLQ-14: expected 5 runner calls, got $(attempts)"
fi
if grep -q 'not queryable' <<< "${err}"; then
  ok "TC-SLQ-14: readiness error names the cold system views"
else
  bad "TC-SLQ-14: missing readiness error message; stderr was: ${err}"
fi
if grep -q 'stub diagnostics' <<< "${err}"; then
  ok "TC-SLQ-14: final attempt's diagnostics surfaced on stderr"
else
  bad "TC-SLQ-14: final-attempt diagnostics not surfaced; stderr was: ${err}"
fi

# --- harness wiring (SLQ-R011: the GATE, not just the helper) ---------------
# The fix is the qual harness gating on the probe before the first collection
# cycle; a helper nobody calls is not a fix. Structural checks, same precedent
# as SLQ-R010 (COVERED/STRUCTURAL).
QUAL="${HERE}/singlestore-live-qual.sh"
if grep -q 'singlestore-ready-probe.sh' "${QUAL}"; then
  ok "wiring: the qual harness sources the readiness probe"
else
  bad "wiring: ${QUAL} does not source singlestore-ready-probe.sh"
fi
gate_line="$(grep -n 'wait_singlestore_mv_ready' "${QUAL}" | head -1 | cut -d: -f1)"
first_cycle_line="$(grep -n 'run_daemon' "${QUAL}" | grep -v '^.*#' | head -1 | cut -d: -f1)"
if [ -n "${gate_line}" ] && [ -n "${first_cycle_line}" ] && [ "${gate_line}" -lt "${first_cycle_line}" ]; then
  ok "wiring: the probe gates BEFORE the first collection cycle (line ${gate_line} < ${first_cycle_line})"
else
  bad "wiring: wait_singlestore_mv_ready must run before the first run_daemon (gate=${gate_line:-absent}, first cycle=${first_cycle_line:-absent})"
fi
# Both modes must resolve a container for the probe runner: the CI service
# container id (EXTERNAL) and the local fixture container (LOCAL).
if grep -q 'SINGLESTORE_CONTAINER' "${QUAL}" && grep -q 'ss-dev-fixture' "${QUAL}"; then
  ok "wiring: probe container resolved in both EXTERNAL and LOCAL modes"
else
  bad "wiring: qual harness must resolve the probe container in both modes (SINGLESTORE_CONTAINER / ss-dev-fixture)"
fi
# signals_ro authenticates via MYSQL_PWD, never -p on argv (#970/#942).
if grep -q 'MYSQL_PWD' "${QUAL}" && ! grep -E 'singlestore .*-u signals_ro.* -p' "${QUAL}" >/dev/null; then
  ok "wiring: probe authenticates signals_ro via MYSQL_PWD, no -p argv (#970/#942)"
else
  bad "wiring: probe must use MYSQL_PWD for signals_ro, never -p on argv (#970/#942)"
fi

# Quiet attempts stay quiet: the recovery path must not spam per-attempt noise.
reset_runner 3
quiet_err="$(wait_singlestore_mv_ready stub_runner 5 0 2>&1 >/dev/null)" || true
if [ -z "${quiet_err}" ]; then
  ok "recovery path emits no per-attempt noise"
else
  bad "recovery path leaked per-attempt diagnostics: ${quiet_err}"
fi

if [ "${fail}" -ne 0 ]; then
  echo "FAIL: singlestore-ready-probe-test"
  exit 1
fi
echo "PASS: singlestore-ready-probe-test (SLQ-R011 / #981)"
