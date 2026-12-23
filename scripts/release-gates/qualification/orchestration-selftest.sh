#!/usr/bin/env bash
# orchestration-selftest.sh — BEHAVIOURAL regression for the #936 orchestration
# semantics built on the #935 evidence/decision schema: per-gate requalification
# WITHOUT rebuild, no silent reuse of obsolete evidence, and the promotion-side
# fail-closed decision consumer. It drives the ACTUAL shared scripts
# (emit-gate-evidence.py, aggregate-decision.py, consume-decision.py,
# verify-inventory.py) — never a reimplemented equivalent. Run as CI job
# `qualification-orchestration-selftest`.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
EMIT="${here}/emit-gate-evidence.py"
AGG="${here}/aggregate-decision.py"
CONSUME="${here}/consume-decision.py"
VERIFY="${here}/verify-inventory.py"
pass=0; fail=0
ok()  { echo "  OK  $1"; pass=$((pass + 1)); }
bad() { echo "  FAIL $1"; fail=$((fail + 1)); }
work="$(mktemp -d)"; trap 'rm -rf "${work}" 2>/dev/null || true' EXIT

IMG="sha256:$(printf '9fb7da76%056d' 0)"; CHART="sha256:$(printf '15658e48%056d' 0)"
SRC="df37b0bdbc1411294fbc614d4d0301c89d7780f7"; RUNID="48664000000"
# A fully-satisfied release-control evidence set bound to the candidate (IMG+SRC).
# R3/R4 exercise the qualification-consumption + contract-verification properties;
# this scaffolds the #954/elevarq-ops#71 release-control bindings (CI/scan/signature/
# identity) so those cases stay green. The dedicated adversarial suite that drives
# EACH binding to BLOCK is promote-authz-negatives.sh.
REL_OK=(--promote-source-sha "${SRC}" --ci-status success --ci-source-sha "${SRC}" \
        --scan-status clean --scan-image-digest "${IMG}" \
        --image-sig-verified true --chart-sig-verified true --sbom-attested true \
        --identity-version "v2.0.0-beta.4" --identity-image-digest "${IMG}")
cat > "${work}/inventory.json" <<JSON
{"release_version":"v2.0.0-beta.4","source_sha":"${SRC}","artifacts":[{"name":"image","digest":"123456789012.dkr.ecr.us-east-1.amazonaws.com/elevarq/signals-candidates@${IMG}"},{"name":"chart","digest":"${CHART}"},{"name":"_inventory_complete","sha256":"0"}]}
JSON
cand="${work}/candidate.json"
python3 "${VERIFY}" --built-inventory "${work}/inventory.json" --image-digest "${IMG}" \
  --chart-digest "${CHART}" --build-source-sha "${SRC}" --build-run-id "${RUNID}" \
  --emit-candidate "${cand}" >/dev/null

emit() { # <dir> <gate> <result> <harness> [contract]
  python3 "${EMIT}" --gate "$2" --result "$3" --candidate-file "${cand}" \
    --harness-sha "$4" --contract-version "${5:-1}" --run-id "${RUNID}-1" \
    --out "$1/gate-evidence-$2.json" >/dev/null
}
agg() { python3 "${AGG}" --evidence-dir "$1" --candidate-file "${cand}" \
          --harness-sha "$2" --run-id "${RUNID}-1" "${@:3}"; }
rejected() { local d="$1" pat="$2" out rc; out="$(agg "$d" "$3" "${@:4}" 2>/dev/null)"; rc=$?; [ "$rc" != 0 ] && printf '%s' "$out" | grep -q "$pat"; }
qualified() { local d="$1" out rc; out="$(agg "$d" "$2" "${@:3}" 2>/dev/null)"; rc=$?; [ "$rc" = 0 ] && printf '%s' "$out" | grep -q '"decision": "qualified"'; }

H1="1111111111111111111111111111111111111111"   # original harness
H2="2222222222222222222222222222222222222222"   # subsequently-accepted harness

# --- R1: per-gate requalification WITHOUT rebuild ------------------------------
# Original run: G4 failed; a later run requalifies ONLY G4 (same immutable
# candidate, new harness) and the merged evidence re-aggregates to qualified.
d="${work}/requal"; mkdir -p "$d"
for g in G1 G2 G3 G5 G6; do emit "$d" "$g" success "$H1"; done
emit "$d" G4 failure "$H1"
if rejected "$d" "G4: result='failure'" "$H1"; then
  ok "R1 original run with a failed G4 -> rejected"
else
  bad "R1 original run not rejected"
fi
emit "$d" G4 success "$H2"   # requalify G4 only, at the accepted harness; candidate unchanged
if qualified "$d" "$H2"; then
  ok "R1 requalifying ONLY G4 against the same immutable candidate -> qualified (no rebuild; other gates' evidence retained)"
else
  bad "R1 requalification did not flip the decision to qualified"
fi

# --- R2: no silent reuse of obsolete evidence ----------------------------------
# A gate acceptance-contract bump (G3=2) rejects G3 evidence recorded at v1 until
# G3 is requalified at v2.
d="${work}/obsolete"; mkdir -p "$d"
for g in G1 G2 G3 G4 G5 G6; do emit "$d" "$g" success "$H2"; done   # all at contract v1
if rejected "$d" "G3: gate_contract_version '1' != required '2'" "$H2" --require-contract "G3=2"; then
  ok "R2 obsolete G3 evidence (contract v1) rejected when v2 is required (no silent reuse)"
else
  bad "R2 did not reject obsolete contract-version evidence"
fi
emit "$d" G3 success "$H2" 2   # requalify G3 at contract v2
if qualified "$d" "$H2" --require-contract "G3=2"; then
  ok "R2 requalifying G3 at contract v2 -> qualified"
else
  bad "R2 requalified contract-v2 evidence not accepted"
fi

# --- R2c: --require-contract-version enforces the CURRENT version for EVERY gate
# (#941/#944). The live qualify aggregate passes this by default, so a harness
# correction (which bumps GATE_CONTRACT_VERSION) invalidates ALL stale evidence
# at once — not just one named gate.
d="${work}/contractver"; mkdir -p "$d"
for g in G1 G2 G3 G4 G5 G6; do emit "$d" "$g" success "$H2"; done   # all at contract v1
if rejected "$d" "gate_contract_version '1' != required '2'" "$H2" --require-contract-version 2; then
  ok "R2c --require-contract-version 2 rejects stale v1 evidence for EVERY gate (harness bump forces requalification)"
else
  bad "R2c --require-contract-version did not reject stale v1 evidence"
fi
for g in G1 G2 G3 G4 G5 G6; do emit "$d" "$g" success "$H2" 2; done   # requalify every gate at v2
if qualified "$d" "$H2" --require-contract-version 2; then
  ok "R2c requalifying every gate at contract v2 -> qualified"
else
  bad "R2c v2 evidence not accepted under --require-contract-version 2"
fi

# --- R2b: TWO independent gate failures are BOTH reported in one execution -----
# The parallel architecture must surface every failing gate at once (not stop at
# the first), so a single qualification run diagnoses all failures together.
d="${work}/twofail"; mkdir -p "$d"
for g in G1 G2 G4 G6; do emit "$d" "$g" success "$H2"; done
emit "$d" G3 failure "$H2"; emit "$d" G5 failure "$H2"
twofail_out="$(agg "$d" "$H2" 2>/dev/null)"; twofail_rc=$?
if [ "${twofail_rc}" != 0 ] \
   && printf '%s' "${twofail_out}" | grep -q "G3: result='failure'" \
   && printf '%s' "${twofail_out}" | grep -q "G5: result='failure'"; then
  ok "R2b two independent gate failures (G3 AND G5) are BOTH reported in one aggregation (rejected)"
else
  bad "R2b did not report both independent gate failures together"
fi

# --- R3: promotion consumer is fail-closed -------------------------------------
dq="${work}/prom"; mkdir -p "$dq"
required=G1,G2,G3,G4,G5,G6,G6_PVC,G_HELM_HET,G_CLEANROOM
dr="${work}/promr"; mkdir -p "$dr"
for g in G1 G2 G3 G4 G5 G6 G6_PVC G_HELM_HET G_CLEANROOM; do
  emit "$dq" "$g" success "$H2" 2
  if [ "$g" = G4 ]; then emit "$dr" "$g" failure "$H2" 2
  else emit "$dr" "$g" success "$H2" 2; fi
done
agg "$dq" "$H2" --mandatory "$required" --out "${work}/decision.ok.json" >/dev/null 2>&1
agg "$dr" "$H2" --mandatory "$required" --out "${work}/decision.bad.json" >/dev/null 2>&1

con() { python3 "${CONSUME}" --decision "$1" --promote-image "$2" --promote-chart "$3" --authorization "$4" "${REL_OK[@]}"; }

if con "${work}/decision.ok.json" "${IMG}" "${CHART}" "owner-approved-token" >/dev/null 2>&1; then
  ok "R3 promotion AUTHORIZED for a qualified decision + matching digests + explicit authorization"
else
  bad "R3 promotion refused a valid qualified decision"
fi
if ! con "${work}/decision.bad.json" "${IMG}" "${CHART}" "owner-approved-token" >/dev/null 2>&1; then
  ok "R3 promotion REFUSED for a rejected decision (fail closed)"
else
  bad "R3 promotion authorized a rejected decision"
fi
if ! con "${work}/decision.ok.json" "sha256:$(printf 'dead%060d' 0)" "${CHART}" "owner-approved-token" >/dev/null 2>&1; then
  ok "R3 promotion REFUSED when the image to promote != the qualified candidate (identity binding; no rebuild)"
else
  bad "R3 promotion authorized a mismatched image"
fi
if ! con "${work}/decision.ok.json" "${IMG}" "${CHART}" "" >/dev/null 2>&1; then
  ok "R3 promotion REFUSED without explicit owner authorization (never automatic)"
else
  bad "R3 promotion authorized without owner authorization"
fi

# --- R4: promotion-side CONTRACT VERIFICATION over the decision ---------------
# The decision records each gate's gate_contract_version (per-gate provenance);
# the promotion consumer refuses unless the required contract versions match.
conc() { python3 "${CONSUME}" --decision "$1" --promote-image "${IMG}" --promote-chart "${CHART}" --authorization "owner-approved-token" --require-contract "$2" "${REL_OK[@]}"; }
if conc "${work}/decision.ok.json" "G3=2" >/dev/null 2>&1; then
  ok "R4 promotion AUTHORIZED when the decision's gate contract versions match the required (G3=2)"
else
  bad "R4 promotion refused a decision whose contract versions match"
fi
if ! conc "${work}/decision.ok.json" "G3=3" >/dev/null 2>&1; then
  ok "R4 promotion REFUSED when a required gate contract version (G3=3) is not met by the decision (contract verification)"
else
  bad "R4 promotion authorized despite a contract-version mismatch"
fi

# --- R5: the ACTUAL promotion workflow wiring (not just the helper) -----------
# finding 5 + RQ-R007: the production promotion workflow consumes the decision as
# the single authoritative authorization, ordered before any publish, under the
# production environment, with no legacy OWNER_APPROVED bypass and no rebuild.
wf="${here}/../../../.github/workflows/promote-candidate.yml"
if [ -f "${wf}" ]; then
  if grep -q 'qualification-decision-' "${wf}"; then ok "R5 promote workflow downloads the qualification-decision artifact"; else bad "R5 promote workflow does not download the decision"; fi
  if grep -q 'consume-decision.py' "${wf}"; then ok "R5 promote workflow runs consume-decision.py (the single authorization gate)"; else bad "R5 promote workflow does not run consume-decision.py"; fi
  if grep -q 'environment: production' "${wf}"; then ok "R5 promote workflow runs under the production protected environment"; else bad "R5 promote workflow not under environment: production"; fi
  authz_line="$(grep -n 'consume-decision.py' "${wf}" | head -1 | cut -d: -f1)"
  pub_line="$(grep -n 'imagetools create' "${wf}" | head -1 | cut -d: -f1)"
  if [ -n "${authz_line}" ] && [ -n "${pub_line}" ] && [ "${authz_line}" -lt "${pub_line}" ]; then
    ok "R5 the decision authorization runs BEFORE any publish/retag step"
  else
    bad "R5 authorization does not clearly precede publication"
  fi
  # ignore comment lines (which legitimately explain the ABSENCE of these) and
  # match real usage; 'docker buildx' must not trip a 'docker build' match.
  wfcode="$(grep -vE '^\s*#' "${wf}")"
  if printf '%s' "${wfcode}" | grep -Eiq 'OWNER_APPROVED|QUALIFICATION_EVIDENCE'; then
    bad "R5 promote workflow carries a legacy OWNER_APPROVED/evidence authorization (bypass)"
  else
    ok "R5 promote workflow has NO legacy OWNER_APPROVED/evidence authorization bypass (single decision contract)"
  fi
  if printf '%s' "${wfcode}" | grep -Eiq 'build-push-action|docker build |docker build$|helm package|go build'; then
    bad "R5 promote workflow rebuilds an artifact (must only retag/push the qualified digest)"
  else
    ok "R5 promote workflow performs NO rebuild (retag/push the exact qualified digest)"
  fi
  # complete inventory (RQ-R008): image + chart + binaries/SBOM + signature
  if grep -q 'imagetools create' "${wf}"; then ok "R5 inventory: promotes the container image (retag)"; else bad "R5 inventory: no image promotion"; fi
  # #1002: the chart is promoted by COPYING the qualified OCI manifest by digest
  # (ORAS, from the isolated charts-candidates repo) — never `helm push` of a .tgz,
  # which re-ingests and does not reproduce the qualified digest.
  # shellcheck disable=SC2016  # intentional: grep for the LITERAL ${SRC} / SRC=... text in the workflow
  if grep -Fq 'oras cp --from-registry-config "$RUNNER_TEMP/candidate-read.json" "${SRC}" "${DST_REPO}:${REL}"' "${wf}" && grep -Fq 'SRC="${CANDIDATE_REGISTRY}/elevarq/charts-candidates/signals@' "${wf}"; then
    ok "R5 inventory: promotes the Helm chart by digest (ORAS copy from charts-candidates@<digest>, no repackage)"
  else
    bad "R5 inventory: no chart copy-by-digest promotion"
  fi
  if grep -q 'action-gh-release' "${wf}" && grep -q 'dist/signals-\*' "${wf}" && grep -q 'dist/sbom.spdx.json' "${wf}"; then ok "R5 inventory: publishes binaries + SBOM + checksums as release assets"; else bad "R5 inventory: binaries/SBOM/checksums not published"; fi
  if grep -q 'cosign-sign-idempotent.sh' "${wf}"; then ok "R5 inventory: signs the qualified digest (signature/provenance)"; else bad "R5 inventory: no signature step"; fi
  if grep -q 'release-artifacts-' "${wf}"; then ok "R5 inventory: distributes the ALREADY-BUILT artifacts from the build run (no rebuild)"; else bad "R5 inventory: does not reuse the built-once artifacts"; fi
else
  bad "R5 promote-candidate.yml not found at ${wf}"
fi

# --- R6: NO alternative production publication path bypasses the decision -----
# release.yml + release-staged.yml's promote must be retired in favour of the
# decision contract; no other workflow may publish production artifacts.
wfdir="${here}/../../../.github/workflows"
if grep -q 'retired-path' "${wfdir}/release.yml" && grep -q 'no longer publishes customer artifacts' "${wfdir}/release.yml"; then
  ok "R6 release.yml production publish is retired (fail-closed), directs to promote-candidate.yml"
else
  bad "R6 release.yml is not retired (possible bypass)"
fi
# #984: release-staged.yml's integrated qualify/promote were RETIRED by removal
# (stronger than a fenced-but-present job) — it is now BUILD-ONLY. Assert no
# `qualify`/`promote` job exists, so there is no alternative production path.
if ! grep -qE '^  (qualify|promote):' "${wfdir}/release-staged.yml"; then
  ok "R6 release-staged.yml is BUILD-ONLY — qualify/promote retired, no alternative production path (#984)"
else
  bad "R6 release-staged.yml still has a qualify/promote job (alternative production path / bypass)"
fi
# No OTHER workflow carries an independent production publish (retag to release
# tags / chart push / gh-release) without the decision. Allowed publishers:
# promote-candidate.yml (decision-gated), and the retired release*.yml (fenced).
stray=0
for f in "${wfdir}"/*.yml; do
  b="$(basename "$f")"
  case "$b" in promote-candidate.yml|release.yml|release-staged.yml|dockerhub-description.yml) continue ;; esac
  if grep -vE '^\s*#' "$f" | grep -Eq "imagetools create --tag \"\\\$\{IMAGE_NAME\}:|helm push \"dist/signals|softprops/action-gh-release"; then
    bad "R6 ${b} contains an independent production publish step (not decision-gated)"; stray=1
  fi
done
[ "$stray" = 0 ] && ok "R6 no other workflow publishes production artifacts outside the decision contract" || true

echo "QUALIFICATION ORCHESTRATION SELFTEST: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
