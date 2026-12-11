#!/usr/bin/env bash
# promote-authz-negatives.sh — the adversarial promotion-authorization suite
# (#954 / elevarq-ops#71 Release-Control Preservation Standard). Drives the REAL
# promotion entry point (consume-decision.py) and asserts it REFUSES (exit 2)
# for every one of the nine canonical conditions, plus a POSITIVE CONTROL that a
# fully-satisfied input is AUTHORIZED (exit 0). Mirrors the g3-verifier-negatives
# pattern: a validation that is never invoked, or whose failure is ignored, does
# not count — so each condition is exercised against the actual gate here, and
# this runs as a MANDATORY ci-gate job (promote-authz-negatives-selftest).
#
# The nine conditions (elevarq-ops#71): missing CI evidence, red CI, mismatched
# source SHA, missing/failed vuln scan, invalid signature, mismatched artifact
# digest, incorrect release identity, incomplete qualification, missing owner
# authorization.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
CONSUME="${here}/consume-decision.py"
pass=0; fail=0
ok()  { echo "  OK  $1"; pass=$((pass + 1)); }
bad() { echo "  FAIL $1"; fail=$((fail + 1)); }

[ -f "${CONSUME}" ] || { echo "consume-decision.py not found"; exit 1; }
work="$(mktemp -d)"; trap 'rm -rf "${work}" 2>/dev/null || true' EXIT

IMG="sha256:$(printf '9fb7da76%056d' 0)"
CHART="sha256:$(printf '15658e48%056d' 0)"
WRONG="sha256:$(printf 'dead%060d' 0)"
SRC="df37b0bdbc1411294fbc614d4d0301c89d7780f7"
WRONG_SHA="0000000000000000000000000000000000000000"
VER="v2.0.0-beta.4"

# A VALID, qualified decision binding the candidate (image+chart+source SHA) with
# per-gate contract provenance.
cat > "${work}/decision.ok.json" <<JSON
{
  "schema_version": "1",
  "decision": "qualified",
  "all_mandatory_satisfied": true,
  "candidate": {"image_digest": "ghcr.io/elevarq/signals@${IMG}", "chart_digest": "${CHART}",
                "build_source_sha": "${SRC}", "build_run_id": "48664000000"},
  "gates": {"G1": {"gate_contract_version": "1"}, "G2": {"gate_contract_version": "1"},
            "G3": {"gate_contract_version": "1"}, "G4": {"gate_contract_version": "1"},
            "G5": {"gate_contract_version": "1"}, "G6": {"gate_contract_version": "1"}}
}
JSON
# A decision that did NOT qualify (G4 failed) — incomplete qualification.
cat > "${work}/decision.rejected.json" <<JSON
{
  "schema_version": "1",
  "decision": "rejected",
  "all_mandatory_satisfied": false,
  "candidate": {"image_digest": "ghcr.io/elevarq/signals@${IMG}", "chart_digest": "${CHART}",
                "build_source_sha": "${SRC}", "build_run_id": "48664000000"},
  "gates": {"G4": {"gate_contract_version": "1"}}
}
JSON

# The fully-satisfied release-control evidence + promotion inputs (the positive set).
BASE=(--promote-image "${IMG}" --promote-chart "${CHART}" --promote-source-sha "${SRC}"
      --authorization "owner-approved-token"
      --ci-status success --ci-source-sha "${SRC}"
      --scan-status clean --scan-image-digest "${IMG}"
      --image-sig-verified true --chart-sig-verified true --sbom-attested true
      --identity-version "${VER}" --identity-image-digest "${IMG}")

# neg <label> <expected-reason-substring> <extra args...> — appended AFTER BASE so
# argparse's last-value-wins turns one satisfied input into a violated one. Asserts
# exit 2 (REFUSED, fail closed) AND that the expected reason is reported.
neg() {
  local label="$1" pat="$2"; shift 2
  local out rc
  out="$(python3 "${CONSUME}" --decision "${work}/decision.ok.json" "${BASE[@]}" "$@" 2>&1)"; rc=$?
  if [ "${rc}" = 2 ] && printf '%s' "${out}" | grep -q "${pat}"; then
    ok "${label} -> REFUSED (exit 2) for the right reason"
  else
    bad "${label} (rc=${rc}; expected 2 + '${pat}') :: $(printf '%s' "${out}" | tail -1)"
  fi
}

echo "promote-authz-negatives: adversarial promotion-authorization suite"

# POSITIVE CONTROL — a fully-satisfied input must be AUTHORIZED (exit 0). Without
# it, an always-REFUSE gate would pass every negative while blocking real releases.
if python3 "${CONSUME}" --decision "${work}/decision.ok.json" "${BASE[@]}" >/dev/null 2>&1; then
  ok "POSITIVE CONTROL: fully-satisfied promotion is AUTHORIZED (exit 0)"
else
  bad "POSITIVE CONTROL: a fully-satisfied promotion was REFUSED ($(python3 "${CONSUME}" --decision "${work}/decision.ok.json" "${BASE[@]}" 2>&1 | tail -1))"
fi

# The nine canonical BLOCK conditions.
neg "1. missing CI evidence"          "CI evidence"                     --ci-status "" --ci-source-sha ""
neg "2. red CI"                       "not success"                     --ci-status failure
neg "3. mismatched source SHA"        "source SHA to promote"           --promote-source-sha "${WRONG_SHA}"
neg "4a. missing/failed vuln scan"    "not clean"                       --scan-status failed
neg "4b. scan not bound to digest"    "scan not bound"                  --scan-image-digest "${WRONG}"
neg "5a. invalid image signature"     "image signature not verified"    --image-sig-verified false
neg "5b. chart signature unverified"  "chart signature not verified"    --chart-sig-verified false
neg "5c. SBOM not attested"           "SBOM attestation not verified"   --sbom-attested false
neg "6. mismatched artifact digest"   "image digest to promote"         --promote-image "${WRONG}"
neg "7. incorrect release identity"   "un-injected fallback"            --identity-version dev
neg "9. missing owner authorization"  "authorization is absent"         --authorization ""

# 8. incomplete qualification uses the rejected decision (not an arg override).
out="$(python3 "${CONSUME}" --decision "${work}/decision.rejected.json" "${BASE[@]}" 2>&1)"; rc=$?
if [ "${rc}" = 2 ] && printf '%s' "${out}" | grep -q "not 'qualified'"; then
  ok "8. incomplete qualification (rejected decision) -> REFUSED (exit 2)"
else
  bad "8. incomplete qualification (rc=${rc}) :: $(printf '%s' "${out}" | tail -1)"
fi

# CI-not-bound-to-SHA is a distinct source-binding failure (CI green but for a
# different source than the candidate).
neg "3b. CI not bound to candidate SHA" "CI evidence source_sha"        --ci-source-sha "${WRONG_SHA}"

echo "PROMOTE-AUTHZ-NEGATIVES: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
