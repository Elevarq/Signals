#!/usr/bin/env bash
# acceptance-regression-test.sh — stub-driven selftest for the #897
# fail-against-historical runner. No docker: stub leg scripts keyed off the
# IMAGE value prove every verdict direction, so the runner itself can never
# go hollow (a demonstrator that calls a leg wrong proves the wrong thing).
set -euo pipefail

cd "$(dirname "$0")/../../.."
RUNNER="scripts/release-gates/ci-infra/acceptance-regression.sh"
WORK="$(mktemp -d)"
trap 'rm -rf "${WORK}"' EXIT

mk_stub() { # $1 = behavior: correct | always-pass | always-fail
  mkdir -p "${WORK}/$1"
  case "$1" in
    correct)     printf '#!/bin/sh\necho "probe $IMAGE"\n[ "$IMAGE" = cand ] && exit 0; exit 1\n' ;;
    always-pass) printf '#!/bin/sh\necho "probe $IMAGE"\nexit 0\n' ;;
    always-fail) printf '#!/bin/sh\necho "probe $IMAGE"\nexit 1\n' ;;
  esac > "${WORK}/$1/g1_inbound_connectivity.sh"
}
mk_stub correct; mk_stub always-pass; mk_stub always-fail

run() { # $1 = stub dir; returns runner rc
  HISTORICAL_IMAGE=hist CANDIDATE_IMAGE=cand LEGS=g1 \
    REVIEWER_DIR="${WORK}/$1" OUT_DIR="${WORK}/$1-out" \
    bash "${RUNNER}" >"${WORK}/$1-stdout" 2>/dev/null
}

ok()  { printf '   ✓ %s\n' "$1"; }
bad() { printf '   ✗ %s\n' "$1" >&2; exit 1; }

# A leg that fails historical and passes candidate is DEMONSTRATED (exit 0).
if run correct && grep -q 'DEMONSTRATED' "${WORK}/correct-stdout"; then
  ok "correct FAIL->PASS direction accepted as DEMONSTRATED"
else
  bad "correct direction not accepted"
fi

# A leg that passes the historical artifact proves nothing — REJECTED.
if run always-pass; then
  bad "historical UNEXPECTED PASS was accepted"
elif grep -q 'REJECTED' "${WORK}/always-pass-stdout" && grep -q 'UNEXPECTED PASS' "${WORK}/always-pass-stdout"; then
  ok "historical unexpected-pass rejected"
else
  bad "historical unexpected-pass not reported"
fi

# A leg the candidate still fails is REJECTED.
if run always-fail; then
  bad "candidate UNEXPECTED FAIL was accepted"
elif grep -q 'UNEXPECTED FAIL' "${WORK}/always-fail-stdout"; then
  ok "candidate unexpected-fail rejected"
else
  bad "candidate unexpected-fail not reported"
fi

# Unknown leg is a usage error (exit 2), never a silent skip.
if HISTORICAL_IMAGE=h CANDIDATE_IMAGE=c LEGS=nope REVIEWER_DIR="${WORK}/correct" \
   OUT_DIR="${WORK}/nope-out" bash "${RUNNER}" >/dev/null 2>&1; then
  bad "unknown leg accepted"
else
  ok "unknown leg is a loud usage error"
fi

# Both run logs are preserved for the MATRIX.md record.
[ -s "${WORK}/correct-out/g1-historical.log" ] && [ -s "${WORK}/correct-out/g1-candidate.log" ] \
  && ok "per-run logs preserved" || bad "run logs missing"

echo "acceptance-regression selftest: all checks passed"
