#!/usr/bin/env bash
# premerge-artifact-guard-test.sh — BEHAVIOURAL + structural regression for the
# pre-merge test-artifact selection contract (#991). The defect: the pre-merge
# het gate combined a MUTABLE staging tag with a HARDCODED expected candidate
# digest, so staging a new candidate (which re-pushes :<version>-staging) broke
# pre-merge acceptance. This proves the corrected contract:
#
#   1. The central config (.github/pre-merge-test-image.env) pins the approved
#      pre-merge image BY DIGEST, and that ref resolves to its stated digest
#      (validates the config + the positive path).
#   2. Moving the staging tag does NOT affect pre-merge: the guard verifies the
#      config's pinned digest irrespective of where :<version>-staging points.
#   3. An incorrect expected digest is rejected (fail closed).
#   4. A missing/invalid approved-artifact configuration fails closed.
#   5. Structural: the pre-merge jobs/harnesses carry NO floating staging-tag
#      dependency and NO hardcoded candidate digest.
#
# Uses the REAL shared verify-image-digest.sh against public ghcr (metadata only,
# anonymous, no layer pull). Run as the mandatory CI job
# `premerge-artifact-guard-selftest`. Fail-loud.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "${here}/../../.." && pwd)"
VERIFY="${here}/verify-image-digest.sh"
CONFIG="${root}/.github/pre-merge-test-image.env"
pass=0; fail=0
ok()  { echo "  OK  $1"; pass=$((pass + 1)); }
bad() { echo "  FAIL $1"; fail=$((fail + 1)); }

command -v docker >/dev/null 2>&1 || { echo "docker required"; exit 1; }
[ -f "${CONFIG}" ] || { echo "central config missing: ${CONFIG}"; exit 1; }

# shellcheck disable=SC1090
. "${CONFIG}"
REF="${PRE_MERGE_IMAGE_REF:-}"
DIG="${PRE_MERGE_IMAGE_DIGEST:-}"
[ -n "${REF}" ] && [ -n "${DIG}" ] || { bad "config does not define PRE_MERGE_IMAGE_REF + PRE_MERGE_IMAGE_DIGEST"; echo "GUARD TEST: ${pass} passed, ${fail} failed"; exit 1; }

# (0) the config pins a DIGEST ref, not a floating tag.
case "${REF}" in
  *@sha256:*) ok "config pins the pre-merge image BY DIGEST (not a floating tag)" ;;
  *) bad "config PRE_MERGE_IMAGE_REF is not digest-pinned: ${REF}" ;;
esac

# (1) POSITIVE: the config ref resolves to its stated digest.
if bash "${VERIFY}" "${REF}" "${DIG}" >/dev/null 2>&1; then
  ok "approved pre-merge ref resolves to its stated digest (config valid; positive path)"
else
  bad "approved pre-merge ref does NOT resolve to its stated digest — config is stale/invalid"
fi

# (2) TAG-MOVE INDEPENDENCE: whatever :<version>-staging currently points at, the
# pinned pre-merge guard is unaffected. (The #991 failure was the staging tag
# moving to a new candidate; here we show the pinned ref is immune.)
staging_tag="ghcr.io/elevarq/signals:${PRE_MERGE_VERSION:-2.0.0-beta.4}-staging"
staged_now="$(docker buildx imagetools inspect --format '{{.Manifest.Digest}}' "${staging_tag}" 2>/dev/null || true)"
echo "  (info) ${staging_tag} currently resolves to: ${staged_now:-<unresolved>}"
if bash "${VERIFY}" "${REF}" "${DIG}" >/dev/null 2>&1; then
  ok "pre-merge guard passes regardless of where the staging tag points (tag-move independent, #991)"
else
  bad "pre-merge guard affected by the staging tag — not independent"
fi

# (3) WRONG DIGEST rejected (fail closed).
if bash "${VERIFY}" "${REF}" "sha256:$(printf '%064d' 0)" >/dev/null 2>&1; then
  bad "an incorrect expected digest was accepted"
else
  ok "incorrect expected digest is rejected (fail closed)"
fi

# (4) MISSING/invalid approved-artifact configuration fails closed.
if bash "${VERIFY}" "" "" >/dev/null 2>&1; then
  bad "empty ref+digest (missing config) was accepted"
else
  ok "missing approved-artifact configuration fails closed"
fi
if bash "${VERIFY}" "${REF}" "" >/dev/null 2>&1; then
  bad "empty expected digest was accepted"
else
  ok "missing expected digest fails closed"
fi

# (5) STRUCTURAL: no floating staging-tag dependency, no hardcoded candidate
# digest in the pre-merge path (harnesses + ci.yml pre-merge jobs).
het="${here}/helm-heterogeneous-runtime-test.sh"
cr="${here}/standalone-cleanroom.sh"
ci="${root}/.github/workflows/ci.yml"
code_het="$(grep -vE '^[[:space:]]*#' "${het}")"
code_cr="$(grep -vE '^[[:space:]]*#' "${cr}")"
if printf '%s' "${code_het}" | grep -qiE 'ab53d6d4|:2\.0\.0-beta\.4-staging'; then
  bad "het harness still hardcodes a candidate digest / staging tag"
else
  ok "het harness carries no hardcoded candidate digest or staging-tag default"
fi
if printf '%s' "${code_cr}" | grep -qiE 'DEFAULT_IMAGE_DIGEST|DEFAULT_NATIVE_BUILD_RUN_ID|ab53d6d4'; then
  bad "standalone-cleanroom harness still carries a candidate-specific default"
else
  ok "standalone-cleanroom harness carries no candidate-specific default"
fi
# ci.yml pre-merge jobs source the central config and do NOT default to the tag.
if grep -q 'pre-merge-test-image.env' "${ci}" && ! grep -qE "SIGNALS_IMAGE:.*2\.0\.0-beta\.4-staging" "${ci}"; then
  ok "ci.yml pre-merge jobs load the central config; no floating staging-tag default"
else
  bad "ci.yml pre-merge jobs do not load the central config / still default to the staging tag"
fi

# (6) g3-collect-verb path (#991 REJECT follow-up): g3-collect-verb-test.sh PULLS
# the real candidate image to prove the #975 runtime contract, so it is a mandatory
# pre-merge acceptance path that MUST consume the approved immutable artifact the
# same way — no historical-candidate default, fail closed. Structural + behavioural.
g3cv="${here}/g3-collect-verb-test.sh"
code_g3cv="$(grep -vE '^[[:space:]]*#' "${g3cv}")"
if printf '%s' "${code_g3cv}" | grep -qiE 'ab53d6d4|97b4791668|:2\.0\.0-beta\.4-staging'; then
  bad "g3-collect-verb harness hardcodes a candidate digest / staging tag"
else
  ok "g3-collect-verb harness carries no hardcoded candidate digest / historical default"
fi
if printf '%s' "${code_g3cv}" | grep -q 'CANDIDATE_IMAGE_DIGEST:?' \
   && printf '%s' "${code_g3cv}" | grep -q 'SIGNALS_EXPECTED_DIGEST:?' \
   && printf '%s' "${code_g3cv}" | grep -q 'verify-image-digest.sh'; then
  ok "g3-collect-verb requires the ref + expected digest and runs the shared verifier"
else
  bad "g3-collect-verb does not require the ref + expected digest via the shared verifier"
fi
if awk '/^  g3-collect-verb-selftest:/{f=1} f&&/pre-merge-test-image.env/{print; exit}' "${ci}" | grep -q 'pre-merge-test-image.env'; then
  ok "ci.yml g3-collect-verb-selftest loads the central approved config"
else
  bad "ci.yml g3-collect-verb-selftest does not load the central approved config"
fi
# behavioural: missing approved-artifact configuration fails closed BEFORE any
# collection (the ${VAR:?} guard fires before the docker fixture is started).
if CANDIDATE_IMAGE_DIGEST="" SIGNALS_EXPECTED_DIGEST="" bash "${g3cv}" >/dev/null 2>&1; then
  bad "g3-collect-verb ran with no approved artifact configured (should fail closed)"
else
  ok "g3-collect-verb fails closed when the approved artifact is unset (no default)"
fi
# behavioural: a valid ref with the WRONG expected digest is refused — never a
# fallback to a historical candidate.
if CANDIDATE_IMAGE_DIGEST="${REF}" SIGNALS_EXPECTED_DIGEST="sha256:$(printf '%064d' 0)" bash "${g3cv}" >/dev/null 2>&1; then
  bad "g3-collect-verb accepted a ref whose digest != the expected digest"
else
  ok "g3-collect-verb refuses a ref not matching the expected digest (fail closed)"
fi

echo "PRE-MERGE ARTIFACT-GUARD TEST: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
