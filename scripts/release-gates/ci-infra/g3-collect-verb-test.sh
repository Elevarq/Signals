#!/usr/bin/env bash
# g3-collect-verb-test.sh — BEHAVIOURAL regression for #975 against the REAL
# candidate image.
#
# #975 root cause: the G3 producer triggered "manual" collection with the bare
# `signalsctl … collect`, which is a cobra command-GROUP (no Run) — it prints help
# and exits 0, a SILENT no-op. The leg still passed only because the daemon's
# autonomous scheduler collected in the background, so scheduled collection
# silently SUBSTITUTED for the manual collection the gate claimed to exercise. The
# correct verb is `collect now` (POST /collect/now), which triggers a real cycle.
#
# A source assertion alone (g3-producer-readiness-test.sh guard #10) proves the
# producer uses the right STRING; it cannot prove the candidate's RUNTIME contract.
# This test proves it against the APPROVED IMMUTABLE candidate image (supplied by
# the central pre-merge test-artifact config or the candidate inventory, #991),
# with the daemon's autonomous scheduler effectively DISABLED, so any new
# snapshot/export is
# attributable to the EXPLICIT trigger — not to the scheduler:
#
#   * Scheduler disabled. The candidate is started in cron SCHEDULE mode with an
#     expression whose next fire is ~a year away (`0 0 1 1 *` — 00:00 on Jan 1),
#     so no autonomous cycle fires during the seconds-long test. Schedule mode
#     performs NO start-time baseline collection (R-SCHED-04) and on-demand
#     collection stays available (R-SCHED-08) — this is the product's own
#     "effectively disabled scheduler" state, the only one in which the negative
#     control below is meaningful (interval mode ALWAYS does a start-up baseline,
#     so a "very long poll_interval" would still collect once autonomously and the
#     negative control could not hold). Using the product contract, not weakening
#     acceptance.
#   * (b) POSITIVE: `signalsctl collect now` triggers a REAL cycle — a new export
#     ZIP appears within seconds AND the daemon log records
#     `on-demand collection triggered`, proving the snapshot is attributable to
#     the EXPLICIT on-demand trigger (not the scheduler).
#   * (c) NEGATIVE CONTROL: with the scheduler still disabled, the bare
#     `signalsctl collect` produces NO new export/cycle (prints help, exits 0). We
#     capture its no-op stdout and the unchanged export count — proving the
#     ORIGINAL invocation cannot satisfy acceptance.
#
# Run as the mandatory CI job `g3-collect-verb-selftest` (ubuntu-24.04 + Docker).
# Requires: docker + CANDIDATE_IMAGE_DIGEST and SIGNALS_EXPECTED_DIGEST — the
# approved immutable candidate image ref (@sha256:-pinned) and its expected digest,
# supplied by an INDEPENDENT source: the central pre-merge test-artifact config
# (.github/pre-merge-test-image.env) for pre-merge, or the candidate inventory for
# release. Both are REQUIRED and fail closed — NO default, NO historical-candidate
# fallback, NO mutable staging tag (#991). Fail-loud; tears every container +
# network down on exit. Throwaway fixture creds only; no signing material needed.
set -uo pipefail

pass=0; fail=0
ok()  { echo "  OK  $1"; pass=$((pass + 1)); }
bad() { echo "  FAIL $1"; fail=$((fail + 1)); }

# Artifact selection (#991): the candidate image is supplied by an independent
# source, pinned BY DIGEST, with its expected digest from the same independent
# source (never derived from the artifact under test). Both REQUIRED (fail closed);
# the ref must be @sha256:-pinned; the shared verifier asserts the ref resolves to
# EXACTLY the expected digest (registry metadata, no layer pull) before any use.
CANDIDATE="${CANDIDATE_IMAGE_DIGEST:?CANDIDATE_IMAGE_DIGEST required (approved pre-merge config or candidate inventory; no default, no historical-candidate fallback, #991)}"
SIGNALS_EXPECTED_DIGEST="${SIGNALS_EXPECTED_DIGEST:?SIGNALS_EXPECTED_DIGEST required (independent source: config/inventory; no default, #991)}"
case "${CANDIDATE}" in
  *@sha256:*) : ;;
  *) echo "FAIL: CANDIDATE_IMAGE_DIGEST must be a @sha256:-pinned digest ref, got '${CANDIDATE}' (#991)" >&2; exit 1 ;;
esac
if ! bash "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/verify-image-digest.sh" "${CANDIDATE}" "${SIGNALS_EXPECTED_DIGEST}"; then
  echo "FAIL: candidate image does not resolve to the approved/expected digest — refusing a non-approved artifact (#991)" >&2
  exit 1
fi
PG_IMAGE="${PG_IMAGE:-postgres:17}"
TOKEN="g3-collect-verb-local-only-token-abcdefgh"
UID_SIGNALS=10001   # the candidate image's runtime user

net="g3cv-net-$$"
db="g3cv-db-$$"
sig="g3cv-sig-$$"
work="$(mktemp -d)"
pw="g3cv-pw"

cleanup() {
  docker rm -f "${sig}" "${db}" >/dev/null 2>&1 || true
  docker network rm "${net}" >/dev/null 2>&1 || true
  sudo rm -rf "${work}" >/dev/null 2>&1 || rm -rf "${work}" >/dev/null 2>&1 || true
}
trap cleanup EXIT

command -v docker >/dev/null 2>&1 || { echo "docker required"; exit 1; }

# Count export ZIPs the candidate has written so far (one file per collection
# cycle, export_on_collect).
zip_count() { find "${work}/export-zips" -name '*.zip' 2>/dev/null | wc -l | tr -d '[:space:]'; }

echo "== #975 collect-verb behavioural check against candidate ${CANDIDATE} =="

docker network create "${net}" >/dev/null 2>&1 || true

# --- live postgres target -----------------------------------------------------
docker run -d --name "${db}" --network "${net}" -e POSTGRES_PASSWORD="${pw}" "${PG_IMAGE}" >/dev/null \
  || { bad "could not start the postgres fixture"; echo "G3-COLLECT-VERB TEST: ${pass} passed, ${fail} failed"; exit 1; }
pgready=""
for _ in $(seq 1 45); do
  if docker exec -e PGPASSWORD="${pw}" "${db}" psql -U postgres -h 127.0.0.1 -tAc "SELECT 1" >/dev/null 2>&1; then
    pgready=1; break
  fi
  sleep 2
done
[ -n "${pgready}" ] || { bad "postgres fixture never became ready"; echo "G3-COLLECT-VERB TEST: ${pass} passed, ${fail} failed"; exit 1; }
# least-privilege monitoring role (same as the producer).
docker exec -e PGPASSWORD="${pw}" "${db}" psql -U postgres -h 127.0.0.1 -v ON_ERROR_STOP=1 \
  -c "CREATE ROLE signals_ro LOGIN PASSWORD '${pw}'; GRANT pg_monitor TO signals_ro;" >/dev/null \
  || { bad "could not create signals_ro"; echo "G3-COLLECT-VERB TEST: ${pass} passed, ${fail} failed"; exit 1; }

# --- candidate config: SCHEDULE mode, far-future cron => scheduler disabled ---
mkdir -p "${work}/export-zips" "${work}/data"
cat > "${work}/signals.yaml" <<YAML
signals:
  schedule: "0 0 1 1 *"
  export_on_collect: true
  export_dest: /exports
targets:
  - name: g3-collect-verb-target
    engine: postgresql
    host: ${db}
    port: 5432
    dbname: postgres
    user: signals_ro
    sslmode: disable
    password_env: SIGNALS_TARGET_PW
    enabled: true
database:
  path: /data/signals.db
YAML
chmod 0644 "${work}/signals.yaml"
sudo chown -R "${UID_SIGNALS}:${UID_SIGNALS}" "${work}/export-zips" "${work}/data" 2>/dev/null \
  || chown -R "${UID_SIGNALS}:${UID_SIGNALS}" "${work}/export-zips" "${work}/data" 2>/dev/null || true

docker run -d --name "${sig}" --network "${net}" --user "${UID_SIGNALS}:${UID_SIGNALS}" \
  -e SIGNALS_API_TOKEN="${TOKEN}" -e SIGNALS_ENV=dev \
  -e SIGNALS_ALLOW_INSECURE_PG_TLS=true -e SIGNALS_LISTEN_ADDR=0.0.0.0:8081 \
  -e SIGNALS_TARGET_PW="${pw}" \
  -v "${work}/signals.yaml:/etc/signals/signals.yaml:ro" \
  -v "${work}/export-zips:/exports" \
  -v "${work}/data:/data" \
  "${CANDIDATE}" >/dev/null \
  || { bad "could not start the candidate daemon"; echo "G3-COLLECT-VERB TEST: ${pass} passed, ${fail} failed"; exit 1; }

# wait for the daemon API.
daemon_up=""
for _ in $(seq 1 30); do
  if docker run --rm --network "${net}" "${CANDIDATE}" \
       signalsctl --api-addr "http://${sig}:8081" --api-token "${TOKEN}" status >/dev/null 2>&1; then
    daemon_up=1; break
  fi
  sleep 2
done
if [ -z "${daemon_up}" ]; then
  docker logs "${sig}" 2>&1 | tail -40 >&2 || true
  bad "candidate daemon not reachable"
  echo "G3-COLLECT-VERB TEST: ${pass} passed, ${fail} failed"; exit 1
fi

# Give the scheduler a moment; in schedule mode it must NOT collect (no baseline).
sleep 5
base_count="$(zip_count)"
if [ "${base_count}" = "0" ]; then
  ok "scheduler disabled: no autonomous collection in cron schedule mode (0 exports at rest)"
else
  bad "scheduler not disabled: ${base_count} export(s) appeared with no explicit trigger (baseline/scheduled leaked)"
fi

# --- (c) NEGATIVE CONTROL: bare `collect` is a no-op ---------------------------
# Run it FIRST so a passing positive case cannot mask a leaking negative case.
neg_out="$(docker run --rm --network "${net}" "${CANDIDATE}" \
  signalsctl --api-addr "http://${sig}:8081" --api-token "${TOKEN}" collect 2>&1)"
neg_rc=$?
printf '%s\n' "${neg_out}" > "${work}/bare-collect.out"
# bare `collect` is a cobra group with no Run: it prints help/usage and exits 0.
if [ "${neg_rc}" = "0" ]; then
  ok "negative control: bare 'signalsctl collect' exits 0 (cobra group, no Run)"
else
  bad "negative control: bare 'signalsctl collect' did not exit 0 (rc=${neg_rc}) — unexpected for a no-op group"
fi
if printf '%s\n' "${neg_out}" | grep -qiE 'Usage:|Available Commands:|Collection management'; then
  ok "negative control: bare 'signalsctl collect' prints help/usage (no collection triggered)"
else
  bad "negative control: bare 'signalsctl collect' output is not the help text — behaviour changed"
fi
# wait the same window the positive case gets, then assert the export count is
# UNCHANGED — the bare verb triggered NO cycle.
sleep 8
neg_count="$(zip_count)"
if [ "${neg_count}" = "${base_count}" ]; then
  ok "negative control: export count unchanged (${neg_count}) after bare 'collect' — no new cycle (#975 original invocation cannot satisfy acceptance)"
else
  bad "negative control: export count changed ${base_count} -> ${neg_count} after bare 'collect' — it unexpectedly collected"
fi

# --- (b) POSITIVE: `collect now` triggers a REAL cycle -------------------------
pos_out="$(docker run --rm --network "${net}" "${CANDIDATE}" \
  signalsctl --api-addr "http://${sig}:8081" --api-token "${TOKEN}" collect now 2>&1)"
pos_rc=$?
printf '%s\n' "${pos_out}" > "${work}/collect-now.out"
if [ "${pos_rc}" = "0" ]; then
  ok "positive: 'signalsctl collect now' exits 0 (POST /collect/now accepted)"
else
  docker logs "${sig}" 2>&1 | tail -40 >&2 || true
  bad "positive: 'signalsctl collect now' failed (rc=${pos_rc}): ${pos_out}"
fi
# a NEW export ZIP must appear within seconds, attributable to the explicit trigger.
new_zip=""
for _ in $(seq 1 30); do
  [ "$(zip_count)" -gt "${base_count}" ] && { new_zip=1; break; }
  sleep 2
done
if [ -n "${new_zip}" ]; then
  ok "positive: a NEW export appeared after 'collect now' ($(zip_count) > ${base_count}) — a real collection cycle ran"
else
  docker logs "${sig}" 2>&1 | tail -60 >&2 || true
  bad "positive: no new export after 'collect now' — the explicit trigger did not collect"
fi
# the daemon log must attribute the cycle to the EXPLICIT on-demand trigger (not
# the scheduler), confirming the snapshot is NOT a scheduled substitute.
docker logs "${sig}" > "${work}/daemon.log" 2>&1 || true
if grep -q 'on-demand collection triggered' "${work}/daemon.log"; then
  ok "positive: daemon log records 'on-demand collection triggered' — cycle attributable to the explicit trigger, not the scheduler"
else
  tail -60 "${work}/daemon.log" >&2 || true
  bad "positive: daemon log has no 'on-demand collection triggered' record — cannot attribute the cycle to the explicit trigger"
fi
# a scheduled cycle would log "next scheduled collection"; there must be NO
# "collector starting (scheduled)" baseline collection and no scheduled tick fired.
if grep -q 'collector starting (scheduled)' "${work}/daemon.log"; then
  ok "scheduler confirmed in schedule mode (no interval-mode start-up baseline)"
else
  bad "daemon did not start in schedule mode — the 'scheduler disabled' precondition is unverified"
fi

echo "== captured artifacts: ${work}/bare-collect.out ${work}/collect-now.out ${work}/daemon.log =="
echo "G3-COLLECT-VERB TEST: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
