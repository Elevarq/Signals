#!/usr/bin/env bash
# acceptance-regression.sh — the #897 fail-against-historical demonstrator.
#
# The acceptance contract requires each reviewer test to DEMONSTRATE both
# halves: FAIL against the defective historical artifact and PASS against the
# candidate — a test that cannot fail proves nothing. Only G1 carries an
# executed record (reviewer/MATRIX.md); this runner makes the demonstration
# repeatable and auditable for any leg, reusing the vendored reviewer scripts
# VERBATIM (no second framework; the reviewer script is the single source of
# the expected behavior).
#
# Usage:
#   HISTORICAL_IMAGE=<ref> CANDIDATE_IMAGE=<ref> [LEGS="g1"] \
#     [REVIEWER_DIR=scripts/release-gates/reviewer] [SUMMARY_FILE=...] \
#     bash scripts/release-gates/ci-infra/acceptance-regression.sh
#
# Per leg: the reviewer script runs twice — IMAGE=$HISTORICAL_IMAGE must exit
# NON-ZERO (the defect is demonstrably caught) and IMAGE=$CANDIDATE_IMAGE must
# exit 0 (the candidate demonstrably fixes it). Any other combination fails
# this runner. Output of both runs is preserved under $OUT_DIR for MATRIX.md.
#
# Legs are reviewer scripts that accept IMAGE= and judge via exit code. Only
# legs runnable without external provisioning belong here (g1 today); legs
# needing NFS/SMB/kind provisioning stay in qualify-candidate.yml.
set -euo pipefail

HISTORICAL_IMAGE="${HISTORICAL_IMAGE:?set HISTORICAL_IMAGE (e.g. ghcr.io/elevarq/signals:2.0.0-beta.3)}"
CANDIDATE_IMAGE="${CANDIDATE_IMAGE:?set CANDIDATE_IMAGE (the candidate ref/digest)}"
LEGS="${LEGS:-g1}"
REVIEWER_DIR="${REVIEWER_DIR:-scripts/release-gates/reviewer}"
OUT_DIR="${OUT_DIR:-acceptance-regression-out}"
SUMMARY_FILE="${SUMMARY_FILE:-${OUT_DIR}/summary.md}"

leg_script() {
  case "$1" in
    g1) echo "${REVIEWER_DIR}/g1_inbound_connectivity.sh" ;;
    *)  echo "" ;;
  esac
}

mkdir -p "${OUT_DIR}"
{
  echo "## Fail-against-historical demonstration (#897)"
  echo ""
  echo "| Leg | Historical (${HISTORICAL_IMAGE}) | Candidate (${CANDIDATE_IMAGE}) | Verdict |"
  echo "|---|---|---|---|"
} > "${SUMMARY_FILE}"

overall=0
[[ "$LEGS" == g1 ]] || { echo "expected the g1 leg" >&2; exit 2; }
for leg in ${LEGS//,/ }; do
  script="$(leg_script "${leg}")"
  if [ -z "${script}" ] || [ ! -f "${script}" ]; then
    echo "acceptance-regression: unknown or missing leg '${leg}'" >&2
    exit 2
  fi

  set +e
  IMAGE="${HISTORICAL_IMAGE}" bash "${script}" >"${OUT_DIR}/${leg}-historical.log" 2>&1
  hist_rc=$?
  IMAGE="${CANDIDATE_IMAGE}" bash "${script}" >"${OUT_DIR}/${leg}-candidate.log" 2>&1
  cand_rc=$?
  set -e

  hist_cell="FAIL (rc=${hist_rc}) as required"
  cand_cell="PASS as required"
  verdict="DEMONSTRATED"
  if [ "${hist_rc}" -eq 0 ]; then
    hist_cell="UNEXPECTED PASS — the leg cannot catch the historical defect"
    verdict="REJECTED"
    overall=1
  fi
  if [[ "$hist_rc" != 0 ]] && { [[ "$hist_rc" != 1 ]] ||
      ! grep -Fq '[G1.2] FAIL: loopback-only bind' "$OUT_DIR/$leg-historical.log" ||
      ! grep -Fq 'unauth=000 auth=000' "$OUT_DIR/$leg-historical.log" ||
      ! grep -Fxq 'G1: FAIL' "$OUT_DIR/$leg-historical.log"; }; then
    hist_cell="NOT VERIFIED — expected loopback-only listener failure absent"
    verdict="REJECTED"
    overall=1
  fi
  if [ "${cand_rc}" -ne 0 ] || ! grep -Fxq 'G1: PASS' "$OUT_DIR/$leg-candidate.log"; then
    cand_cell="UNEXPECTED FAIL (rc=${cand_rc}) — the candidate does not fix the defect"
    verdict="REJECTED"
    overall=1
  fi
  echo "| ${leg} | ${hist_cell} | ${cand_cell} | ${verdict} |" >> "${SUMMARY_FILE}"
  echo "acceptance-regression: leg ${leg}: historical rc=${hist_rc}, candidate rc=${cand_rc} -> ${verdict}" >&2
done

cat "${SUMMARY_FILE}"
exit "${overall}"
