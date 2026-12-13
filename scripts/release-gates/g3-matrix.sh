#!/usr/bin/env bash
#
# G3 database compatibility-matrix gate (docs/release/acceptance-contract.md).
#
# #898 fix: this gate MUST NOT pass without actually executing live database
# qualification. The offline engine/version POLICY assertions always run (real
# assertions, not echoes). The LIVE matrix — every engine/version including
# TimescaleDB, exercised against the EXACT candidate IMAGE, not a source-built
# binary — must run via the reviewer-owned runner. Absent the runner or the
# candidate digest, this gate FAILS CLOSED. No echo-only / skipped / missing-env
# path may produce success.
#
# Inputs (env):
#   CANDIDATE_IMAGE_DIGEST          (required) the pinned candidate <ref>@sha256:.
#   G3_EVIDENCE_DIR                 (required) per-leg evidence produced by
#                                   g3-produce-evidence.sh (one <engine>-<label>/
#                                   dir per leg: the untouched signed snapshot +
#                                   the signed binding sidecar).
#   SIGNALS_EXPECTED_SIGNING_PUBKEY (required) pinned SIGNALS snapshot-signing
#                                   public key (hex) → g3-verify.py --pubkey.
#   G3_QUAL_PUBKEY                  (required) pinned QUALIFICATION public key
#                                   (hex) → g3-verify.py --qual-pubkey. Its trust
#                                   root is established out of band (committed /
#                                   CODEOWNERS-gated), independent of the evidence.
# Exit 0 = offline policy + every required leg verified; non-zero = failure.

set -euo pipefail

root="$(git rev-parse --show-toplevel)"
cd "${root}"

echo "G3: offline engine/version qualification policy (real assertions)"
go test ./tests/ -run 'VersionMatrix|Qualification|SupportPolicy' -count=1
go test ./internal/... -run 'VersionMatrix|Qualified|CatalogVersion' -count=1

# Fail closed on a missing digest / evidence / pinned keys — the live verdict
# runs the INDEPENDENT raw-evidence verifier against the exact candidate image's
# evidence, trusting no producer boolean (set -u + :? makes empty/unset fatal).
: "${CANDIDATE_IMAGE_DIGEST:?G3 requires CANDIDATE_IMAGE_DIGEST — verified against the exact candidate image, not a source build}"
: "${G3_EVIDENCE_DIR:?G3 requires G3_EVIDENCE_DIR — produced by g3-produce-evidence.sh; no evidence => no qualification}"
: "${SIGNALS_EXPECTED_SIGNING_PUBKEY:?G3 requires SIGNALS_EXPECTED_SIGNING_PUBKEY — the pinned snapshot-signing key}"
: "${G3_QUAL_PUBKEY:?G3 requires G3_QUAL_PUBKEY — the pinned qualification key that signs the binding sidecar}"

VERIFY="${root}/scripts/release-gates/reviewer/g3-verify.py"
EXP="${root}/scripts/release-gates/reviewer/g3-expected.json"
[ -f "${VERIFY}" ] && [ -f "${EXP}" ] || { echo "G3: REJECT — vendored verifier/expectation missing" >&2; exit 1; }

# The authoritative required matrix IS the reviewer's g3-expected.json: every
# leg key there MUST be qualified (a leg with no entry is fail-closed, R125).
# Evidence dir for a leg key "<engine>:<label>" is "<engine>-<label>/".
# Portable (no mapfile: macOS bash 3.2 lacks it — matches g3-matrix-completeness-test.sh).
LEGS=()
while IFS= read -r _leg; do [ -n "${_leg}" ] && LEGS+=("${_leg}"); done < <(python3 -c 'import json,sys;[print(k) for k in json.load(open(sys.argv[1])) if not k.startswith("_")]' "${EXP}")
[ "${#LEGS[@]}" -gt 0 ] || { echo "G3: REJECT — g3-expected.json lists no legs" >&2; exit 1; }

echo "G3: rendering the independent per-leg verdict over ${#LEGS[@]} required legs (image ${CANDIDATE_IMAGE_DIGEST})"
fail=0; passed=0
for leg in "${LEGS[@]}"; do
  legdir="${G3_EVIDENCE_DIR}/${leg/:/-}"
  if [ ! -d "${legdir}" ]; then
    echo "G3: REJECT — MISSING evidence for required leg ${leg} (${legdir##*/}/)" >&2; fail=1; continue
  fi
  if python3 "${VERIFY}" --evidence "${legdir}" --expected "${EXP}" --leg "${leg}" \
       --digest "${CANDIDATE_IMAGE_DIGEST}" --pubkey "${SIGNALS_EXPECTED_SIGNING_PUBKEY}" \
       --qual-pubkey "${G3_QUAL_PUBKEY}"; then
    passed=$((passed + 1))
  else
    echo "G3: REJECT — leg ${leg} failed independent verification" >&2; fail=1
  fi
done

echo "G3 verdict: ${passed}/${#LEGS[@]} required legs verified against ${CANDIDATE_IMAGE_DIGEST}"
[ "${fail}" = 0 ] || { echo "G3: FAIL — one or more required legs missing/rejected (fail-closed)." >&2; exit 1; }
echo "G3: PASS — the full approved matrix is independently verified against the candidate."
