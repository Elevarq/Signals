#!/usr/bin/env bash
# g3-replay-regression-test.sh — MANDATORY genuine-evidence replay regression (#996/#912).
#
# PREVENTION for the #912 process failure: the independent G3 suite was once vendored
# and accepted WITHOUT ever demonstrating its execution path against genuine product
# evidence. This regression replays GENUINE preserved G3 evidence (candidate #9,
# qualify-candidate run 49074002587 — copied verbatim under testdata/g3-replay/,
# NEVER re-signed) through the REAL g3-verify.py and g3-matrix.sh, and asserts the
# EXACT expected verdicts — not merely that the verifier executed. Mandatory ci-gate
# dependency, so the verifier can never again land green without proving correct
# behaviour against real evidence.
#
# Reuses the existing verifier + matrix; no new verification logic. Fail-loud.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "${here}/../../.." && pwd)"
TD="${here}/testdata/g3-replay"
VERIFY="${here}/g3-verify.py"
MATRIX="${root}/scripts/release-gates/g3-matrix.sh"
# GER-R001 (#1165): preserved evidence verifies against its CONTEMPORANEOUS
# pinned expectations snapshot, never the live contract — evidence frozen in
# the past can never contain collectors registered afterwards, so the live
# file would flip historical verdicts on every registry addition. The live
# g3-expected.json governs fresh qualification only.
EXP="${TD}/g3-expected.pinned.json"
QC="${root}/.github/workflows/qualify-candidate.yml"

# shellcheck disable=SC1091
. "${TD}/PINNED.env"
DIG="${REPLAY_CANDIDATE_DIGEST}"; SPUB="${REPLAY_SIGNALS_PUBKEY}"; QPUB="${REPLAY_QUAL_PUBKEY}"

pass=0; fail=0
ok()  { echo "  OK  $1"; pass=$((pass + 1)); }
bad() { echo "  FAIL $1"; fail=$((fail + 1)); }
command -v python3 >/dev/null || { echo "python3 required"; exit 1; }

ETMP="$(mktemp)"; WTMP="$(mktemp -d)"; trap 'rm -rf "${ETMP}" "${WTMP}"' EXIT
RC=0
run_verify() { # <legdir> <leg> <digest> -> sets RC; stderr in ${ETMP}
  python3 "${VERIFY}" --evidence "$1" --expected "${EXP}" --leg "$2" \
    --digest "$3" --pubkey "${SPUB}" --qual-pubkey "${QPUB}" >/dev/null 2>"${ETMP}"; RC=$?
}

echo "== genuine-evidence replay (candidate #9 preserved packages, verbatim) =="

# (1) POSITIVE exact verdicts.
run_verify "${TD}/postgresql-16" postgresql:16 "${DIG}"
if [ "${RC}" = 0 ]; then ok "postgresql:16 genuine evidence -> PASS (expected skips matched)"; else bad "postgresql:16 genuine evidence did NOT pass (rc=${RC}: $(cat "${ETMP}"))"; fi
run_verify "${TD}/mysql-8.0" mysql:8.0 "${DIG}"
if [ "${RC}" = 0 ]; then ok "mysql:8.0 genuine evidence -> PASS"; else bad "mysql:8.0 genuine evidence did NOT pass (rc=${RC})"; fi

# (2) historical ClickHouse single-node MUST stay rejected (missing signed fixture id).
run_verify "${TD}/clickhouse-24.8" clickhouse:24.8 "${DIG}"
if [ "${RC}" != 0 ] && grep -q 'fixture_id' "${ETMP}"; then
  ok "clickhouse:24.8 genuine evidence -> REJECT on missing signed fixture_id (not re-signed)"
else
  bad "clickhouse:24.8 genuine evidence should REJECT on fixture_id (rc=${RC}, err=$(cat "${ETMP}"))"
fi

# (3) integrity control on genuine evidence: tamper one byte in a COPY (never the fixture).
cp -R "${TD}/postgresql-16" "${WTMP}/pg"; printf 'x' >> "${WTMP}/pg/metadata.json"
run_verify "${WTMP}/pg" postgresql:16 "${DIG}"
if [ "${RC}" != 0 ]; then ok "tampered genuine snapshot -> REJECT (integrity/signature enforced)"; else bad "tampered genuine snapshot was accepted"; fi

# (4) identity control: genuine evidence vs the WRONG candidate digest.
run_verify "${TD}/postgresql-16" postgresql:16 "ghcr.io/elevarq/signals@sha256:$(printf 'f%.0s' $(seq 1 64))"
if [ "${RC}" != 0 ]; then ok "genuine evidence vs wrong candidate digest -> REJECT (identity enforced)"; else bad "genuine evidence accepted against the wrong candidate digest"; fi

# (5) AGGREGATE: run the REAL matrix over an evidence dir holding only the 3 genuine
# legs. Every AVAILABLE package is evaluated (2 PASS, 1 REJECT), the 21 absent legs
# are MISSING, and the aggregate MUST be FAIL — a missing leg never permits PASS.
mout="$(CANDIDATE_IMAGE_DIGEST="${DIG}" SIGNALS_EXPECTED_SIGNING_PUBKEY="${SPUB}" \
        G3_QUAL_PUBKEY="${QPUB}" G3_EVIDENCE_DIR="${TD}" bash "${MATRIX}" 2>&1)"; mrc=$?
if [ "${mrc}" != 0 ] && grep -q 'MISSING evidence for required leg' <<<"${mout}" \
   && grep -qE 'OK: (postgresql:16|mysql:8.0)' <<<"${mout}"; then
  ok "matrix aggregate FAIL on missing legs while still evaluating every available package (B3; missing never PASSES)"
else
  bad "matrix did not fail-closed on missing legs / did not evaluate available packages (rc=${mrc})"
fi

# (6) STRUCTURAL: the qualify-candidate G3 step must NOT chain `producer && matrix`,
# and an unsuccessful producer exit must not be silently converted into aggregate PASS.
g3step="$(awk '/Run G3 \(produce evidence/{f=1} f{print} f&&/gate\.rc/{exit}' "${QC}")"
if grep -qE 'g3-produce-evidence\.sh[^&]*&&[^&]*g3-matrix' <<<"${g3step}"; then
  bad "qualify G3 step still chains 'producer && matrix' (a producer leg failure conceals other verdicts)"
else
  ok "qualify G3 step does not gate the verifier behind the producer's exit"
fi
if grep -q 'prod_rc' <<<"${g3step}" && grep -q 'matrix_rc' <<<"${g3step}" \
   && grep -qE 'prod_rc.* = 0 .*&&.*matrix_rc.* = 0' <<<"${g3step}"; then
  ok "aggregate requires BOTH producer completion AND verifier PASS (producer exit cannot silently become PASS)"
else
  bad "qualify G3 aggregate does not require both producer completion and verifier PASS"
fi

echo "G3 REPLAY REGRESSION: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
