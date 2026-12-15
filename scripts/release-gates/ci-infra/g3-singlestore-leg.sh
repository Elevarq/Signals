#!/usr/bin/env bash
#
# g3-singlestore-leg.sh — run ONLY the G3 producer's SingleStore leg against the
# candidate image + the pinned singlestoredb-dev fixture, then verify it with the
# independent reviewer verifier (g3-verify.py), producing a fresh,
# INDEPENDENTLY-INSPECTABLE evidence artifact (#974/#975 review Finding 2).
#
# This reuses the REAL harness — it SOURCES g3-produce-evidence.sh and calls its
# actual produce_leg (no reimplemented equivalent), so the evidence is produced by
# the exact code the full qualification uses. It then runs the actual
# reviewer-side g3-verify.py for the singlestore:9.1 leg. It is an ISOLATED leg
# runner for evidence regeneration; it does NOT gate promotion.
#
# Required env (the isolated CI job supplies EPHEMERAL signing material — no
# protected-environment/qualification signing secrets are used here):
#   CANDIDATE_IMAGE_DIGEST          pinned <ref>@sha256:<64hex> (candidate #8).
#   G3_EVIDENCE_DIR                 output dir for the leg evidence.
#   SIGNALS_SNAPSHOT_SIGNING_SEED   32-byte hex Ed25519 seed (EPHEMERAL, in-run).
#   SIGNALS_EXPECTED_SIGNING_PUBKEY hex pubkey derived from that seed.
#   G3_QUAL_SIGNING_KEY             32-byte hex Ed25519 seed (EPHEMERAL, in-run).
#   G3_QUAL_PUBKEY                  hex pubkey derived from that qual key.
#   G3_QUALIFICATION_RUN_ID         trusted execution id (e.g. the CI run id).
#
# Exit 0 = the SingleStore leg produced fully-verified evidence AND the independent
# verifier (g3-verify.py) accepted it. Non-zero otherwise. Fail-loud throughout.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "${here}/../../.." && pwd)"

: "${CANDIDATE_IMAGE_DIGEST:?g3-singlestore-leg requires CANDIDATE_IMAGE_DIGEST}"
: "${G3_EVIDENCE_DIR:?g3-singlestore-leg requires G3_EVIDENCE_DIR}"
: "${SIGNALS_SNAPSHOT_SIGNING_SEED:?g3-singlestore-leg requires SIGNALS_SNAPSHOT_SIGNING_SEED}"
: "${SIGNALS_EXPECTED_SIGNING_PUBKEY:?g3-singlestore-leg requires SIGNALS_EXPECTED_SIGNING_PUBKEY}"
: "${G3_QUAL_SIGNING_KEY:?g3-singlestore-leg requires G3_QUAL_SIGNING_KEY}"
: "${G3_QUAL_PUBKEY:?g3-singlestore-leg requires G3_QUAL_PUBKEY}"
: "${G3_QUALIFICATION_RUN_ID:?g3-singlestore-leg requires G3_QUALIFICATION_RUN_ID}"

bash "${root}/scripts/release-gates/validate-digest.sh" "${CANDIDATE_IMAGE_DIGEST}" image
mkdir -p "${G3_EVIDENCE_DIR}" "${G3_EVIDENCE_DIR}/raw"

# The single SingleStore leg of the authoritative MATRIX. The fixture image is the
# pinned digest baked into g3-produce-evidence.sh (SINGLESTORE_IMAGE); overridable
# via that env for parity with ci.yml. engine|label|image|port.
SS_ENGINE=singlestore
SS_LABEL=9.1
SS_PORT=3306

# Source the REAL producer library (main() only runs on direct execution, so
# sourcing defines functions without launching a full matrix run). This makes
# produce_leg below the EXACT code path of a full qualification.
# shellcheck source=scripts/release-gates/ci-infra/g3-produce-evidence.sh
. "${here}/g3-produce-evidence.sh"

echo "=== G3 SingleStore leg: ${SS_ENGINE} ${SS_LABEL} (${SINGLESTORE_IMAGE}) against candidate ${CANDIDATE_IMAGE_DIGEST} ==="
g3_install_cleanup
produce_leg "${SS_ENGINE}" "${SS_LABEL}" "${SINGLESTORE_IMAGE}" "${SS_PORT}"

# Independent reviewer verdict for just this leg (the full g3-matrix.sh iterates
# every authoritative leg; here we run the reviewer verifier directly for the one
# leg so the isolated job proves SingleStore end-to-end).
legdir="${G3_EVIDENCE_DIR}/${SS_ENGINE}-${SS_LABEL}"
VERIFY="${root}/scripts/release-gates/reviewer/g3-verify.py"
EXP="${root}/scripts/release-gates/reviewer/g3-expected.json"
if [ ! -f "${VERIFY}" ] || [ ! -f "${EXP}" ]; then
  echo "g3-singlestore-leg: REJECT — vendored verifier/expectation missing" >&2
  exit 1
fi

echo "=== independent verification: ${SS_ENGINE}:${SS_LABEL} ==="
python3 "${VERIFY}" --evidence "${legdir}" --expected "${EXP}" --leg "${SS_ENGINE}:${SS_LABEL}" \
  --digest "${CANDIDATE_IMAGE_DIGEST}" --pubkey "${SIGNALS_EXPECTED_SIGNING_PUBKEY}" \
  --qual-pubkey "${G3_QUAL_PUBKEY}"

echo "g3-singlestore-leg: PASS — SingleStore leg produced + independently verified under ${G3_EVIDENCE_DIR}"
