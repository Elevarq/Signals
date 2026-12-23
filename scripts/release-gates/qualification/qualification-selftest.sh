#!/usr/bin/env bash
# qualification-selftest.sh — BEHAVIOURAL regression for the shared candidate-
# qualification scripts (#935): verify-inventory.py, emit-gate-evidence.py,
# aggregate-decision.py. It exercises the ACTUAL scripts the qualify-candidate
# workflow invokes — never a reimplemented equivalent — proving inventory
# verification rejects a mismatched dispatch and the aggregator is fail-closed.
#
# The #936 orchestration tests (per-gate requalification, promotion refusal,
# G4-fails-while-others-continue) build on these same scripts and the same
# evidence/decision schema. Run as CI job `qualification-selftest`.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
VERIFY="${here}/verify-inventory.py"
EMIT="${here}/emit-gate-evidence.py"
AGG="${here}/aggregate-decision.py"
WF="${here}/../../../.github/workflows/qualify-candidate.yml"
# The REAL mandatory-gate set the workflow enforces, read FROM the workflow so
# this selftest cannot drift from it. The aggregator's own default is only
# G1-G6; the recovery added G6_PVC (#961) and G_HELM_HET (#978) via the
# workflow's MANDATORY_GATES. The enforcement tests below run against THIS set,
# so a gate that is wired but silently not listed as mandatory fails this test.
MG="$(grep -E '^[[:space:]]*MANDATORY_GATES:' "${WF}" 2>/dev/null | head -1 | sed -E 's/.*MANDATORY_GATES:[[:space:]]*//; s/[[:space:]]+$//')"
[ -n "${MG}" ] || MG="G1,G2,G3,G4,G5,G6"
MG_LIST="$(printf '%s' "${MG}" | tr ',' ' ')"
pass=0; fail=0
ok()  { echo "  OK  $1"; pass=$((pass + 1)); }
bad() { echo "  FAIL $1"; fail=$((fail + 1)); }
work="$(mktemp -d)"; trap 'rm -rf "${work}" 2>/dev/null || true' EXIT

IMG="sha256:$(printf '9fb7da76%056d' 0)"
CHART="sha256:$(printf '15658e48%056d' 0)"
SRC="df37b0bdbc1411294fbc614d4d0301c89d7780f7"
RUNID="48664000000"
HARNESS="40bc78c0000000000000000000000000000000aa"

# A build-stage inventory.json shaped exactly like release-staged.yml emits.
cat > "${work}/inventory.json" <<JSON
{
  "release_version": "v2.0.0-beta.4",
  "source_sha": "${SRC}",
  "artifacts": [
    {"name": "image", "digest": "123456789012.dkr.ecr.us-east-1.amazonaws.com/elevarq/signals-candidates@${IMG}"},
    {"name": "chart", "digest": "${CHART}"},
    {"name": "sbom", "sha256": "0"},
    {"name": "binary:signals-linux-amd64", "sha256": "0"},
    {"name": "_inventory_complete", "sha256": "0"}
  ]
}
JSON

# --- verify-inventory: matching dispatch verifies + emits the candidate --------
cand="${work}/candidate.json"
if invsha="$(python3 "${VERIFY}" --built-inventory "${work}/inventory.json" \
      --image-digest "${IMG}" --chart-digest "${CHART}" --build-source-sha "${SRC}" \
      --build-run-id "${RUNID}" --emit-candidate "${cand}" 2>/dev/null)" \
   && [ -n "${invsha}" ] && [ -f "${cand}" ]; then
  ok "verify-inventory accepts a matching dispatch and emits the verified candidate"
else
  bad "verify-inventory rejected a matching dispatch"
fi
# the emitted candidate carries the canonical inventory sha
if grep -q "${invsha}" "${cand}"; then ok "verified candidate records artifact_inventory_sha256"; else bad "candidate missing inventory sha"; fi

# --- verify-inventory: each mismatched field fails closed ----------------------
mm() { python3 "${VERIFY}" --built-inventory "${work}/inventory.json" "$@" >/dev/null 2>&1; [ "$?" = 2 ]; }
if mm --image-digest "sha256:$(printf 'bad%061d' 0)" --chart-digest "${CHART}" --build-source-sha "${SRC}"; then ok "verify-inventory rejects a wrong image digest (exit 2)"; else bad "wrong image digest not rejected"; fi
if mm --image-digest "${IMG}" --chart-digest "sha256:$(printf 'bad%061d' 0)" --build-source-sha "${SRC}"; then ok "verify-inventory rejects a wrong chart digest (exit 2)"; else bad "wrong chart digest not rejected"; fi
if mm --image-digest "${IMG}" --chart-digest "${CHART}" --build-source-sha "0000000000000000000000000000000000000000"; then ok "verify-inventory rejects a wrong source sha (exit 2)"; else bad "wrong source sha not rejected"; fi

# --- emit helper: produce per-gate evidence into a clean dir -------------------
# Emits one evidence doc for EVERY gate in the real workflow mandatory set
# (${MG_LIST}), so the full-mandatory tests below exercise G6_PVC + G_HELM_HET,
# not only the aggregator's G1-G6 default.
emit_all() { # <dir> <result-for-each: G1=..,...>  (default all success)
  local d="$1"; shift
  mkdir -p "$d"
  local g res kv
  for g in ${MG_LIST}; do
    res=success
    for kv in "$@"; do [ "${kv%%=*}" = "$g" ] && res="${kv#*=}"; done
    python3 "${EMIT}" --gate "$g" --result "$res" --candidate-file "${cand}" \
      --harness-sha "${HARNESS}" --run-id "${RUNID}-1" \
      --run-url "https://x/runs/${RUNID}" --out "${d}/gate-evidence-${g}.json" >/dev/null
  done
}

agg() { # <dir> [extra-args] -> prints decision, returns aggregator exit code
  python3 "${AGG}" --evidence-dir "$1" --candidate-file "${cand}" \
    --harness-sha "${HARNESS}" --run-id "${RUNID}-1" --run-url "https://x" "${@:2}"
}

# agg_full runs the aggregator with the REAL workflow mandatory set, so a gate
# that the workflow marks mandatory (G6_PVC, G_HELM_HET) is actually required.
agg_full() { # <dir> -> prints decision, returns aggregator exit code
  agg "$1" --mandatory "${MG}"
}

# assert_rejected <dir> <reason-substring> [--full]: the aggregator exits
# non-zero AND the decision carries the reason. Output is captured FIRST (not
# piped) so pipefail does not make a matching grep inherit the aggregator's
# intended non-zero exit.
assert_rejected() {
  local d="$1" pat="$2" mode="${3:-}" out rc
  if [ "$mode" = "--full" ]; then out="$(agg_full "$d" 2>/dev/null)"; else out="$(agg "$d" 2>/dev/null)"; fi
  rc=$?
  [ "$rc" != 0 ] && printf '%s' "$out" | grep -q "$pat"
}

# --- aggregate: all six success -> qualified (exit 0) --------------------------
d="${work}/happy"; emit_all "$d"
if out="$(agg "$d" 2>/dev/null)" && printf '%s' "$out" | grep -q '"decision": "qualified"'; then
  ok "aggregate: all six gates success -> qualified (exit 0)"
else
  bad "aggregate did not qualify an all-success evidence set"
fi
# the DECISION itself records each gate's harness_sha + contract_version + run_id
if printf '%s' "$out" | python3 -c '
import json, sys
d = json.load(sys.stdin)
for g in ("G1","G2","G3","G4","G5","G6"):
    e = d["gates"][g]
    assert e.get("qualification_harness_sha"), "%s missing harness_sha" % g
    assert e.get("gate_contract_version"), "%s missing gate_contract_version" % g
    assert e.get("run_id"), "%s missing run_id" % g
' >/dev/null 2>&1; then
  ok "aggregate: decision records per-gate qualification_harness_sha + contract_version + run_id"
else
  bad "decision does not record full per-gate provenance"
fi

# --- aggregate: a failed gate -> rejected (exit 2) -----------------------------
d="${work}/g4fail"; emit_all "$d" "G4=failure"
if assert_rejected "$d" "G4: result='failure'"; then
  ok "aggregate: a failed gate -> rejected (fail closed)"
else
  bad "aggregate did not reject a failed gate"
fi

# --- aggregate: a MISSING gate -> rejected -------------------------------------
d="${work}/missing"; emit_all "$d"; rm -f "${d}/gate-evidence-G5.json"
if assert_rejected "$d" "G5: no evidence"; then
  ok "aggregate: a missing gate -> rejected (missing)"
else
  bad "aggregate did not reject a missing gate"
fi

# --- aggregate (FULL workflow mandatory set): release-authorization gate ------
# #978 systemic prevention: prove that the gates the workflow marks mandatory —
# including G6_PVC (#961) and G_HELM_HET (#978) — actually BLOCK release. These
# run the aggregator with --mandatory "${MG}" read from the workflow, so they
# fail if a recovery gate is wired but silently absent from MANDATORY_GATES.
d="${work}/full-happy"; emit_all "$d"
if out="$(agg_full "$d" 2>/dev/null)" && printf '%s' "$out" | grep -q '"decision": "qualified"'; then
  ok "aggregate(full ${MG}): every mandatory gate success -> qualified"
else
  bad "aggregate(full) did not qualify a complete evidence set for ${MG}"
fi
# missing heterogeneous-Helm qualification -> release REJECTED (#978)
d="${work}/het-missing"; emit_all "$d"; rm -f "${d}/gate-evidence-G_HELM_HET.json"
if assert_rejected "$d" "G_HELM_HET: no evidence" --full; then
  ok "aggregate(full): MISSING G_HELM_HET -> release rejected (#978)"
else
  bad "aggregate(full) did not reject a missing G_HELM_HET — release authorization is hollow"
fi
# failed heterogeneous-Helm qualification -> release REJECTED (#978)
d="${work}/het-fail"; emit_all "$d" "G_HELM_HET=failure"
if assert_rejected "$d" "G_HELM_HET: result='failure'" --full; then
  ok "aggregate(full): FAILED G_HELM_HET -> release rejected (#978)"
else
  bad "aggregate(full) did not reject a failed G_HELM_HET — release authorization is hollow"
fi
# the recovery's K8s-PVC gate is enforced too: missing G6_PVC -> rejected (#961)
d="${work}/pvc-missing"; emit_all "$d"; rm -f "${d}/gate-evidence-G6_PVC.json"
if assert_rejected "$d" "G6_PVC: no evidence" --full; then
  ok "aggregate(full): MISSING G6_PVC -> release rejected (#961 enforced)"
else
  bad "aggregate(full) did not reject a missing G6_PVC — gate wired but not release-mandatory"
fi
# standalone clean-room gate (#947/#980): missing OR failed G_CLEANROOM -> rejected
d="${work}/cr-missing"; emit_all "$d"; rm -f "${d}/gate-evidence-G_CLEANROOM.json"
if assert_rejected "$d" "G_CLEANROOM: no evidence" --full; then
  ok "aggregate(full): MISSING G_CLEANROOM -> release rejected (#947/#980)"
else
  bad "aggregate(full) did not reject a missing G_CLEANROOM — standalone acceptance not release-mandatory"
fi
d="${work}/cr-fail"; emit_all "$d" "G_CLEANROOM=failure"
if assert_rejected "$d" "G_CLEANROOM: result='failure'" --full; then
  ok "aggregate(full): FAILED G_CLEANROOM -> release rejected (#947/#980)"
else
  bad "aggregate(full) did not reject a failed G_CLEANROOM — standalone acceptance is hollow"
fi

# --- aggregate: AMBIGUOUS (duplicate) gate evidence -> rejected ----------------
d="${work}/dup"; emit_all "$d"; cp "${d}/gate-evidence-G3.json" "${d}/gate-evidence-G3-dup.json"
if assert_rejected "$d" "ambiguous"; then
  ok "aggregate: duplicate evidence for a gate -> rejected (ambiguous)"
else
  bad "aggregate did not reject ambiguous evidence"
fi

# --- aggregate: MISMATCHED candidate identity -> rejected ----------------------
d="${work}/mismatch"; emit_all "$d"
python3 - "${d}/gate-evidence-G2.json" <<'PY'
import json, sys
p = sys.argv[1]; ev = json.load(open(p))
ev["candidate"]["image_digest"] = "sha256:" + "0" * 64
json.dump(ev, open(p, "w"), indent=2)
PY
if assert_rejected "$d" "G2: candidate image_digest mismatch"; then
  ok "aggregate: a gate qualifying a DIFFERENT artifact -> rejected (identity mismatch)"
else
  bad "aggregate did not reject a mismatched artifact identity"
fi

# --- aggregate: OBSOLETE inventory binding -> rejected -------------------------
d="${work}/obsolete"; emit_all "$d"
python3 - "${d}/gate-evidence-G6.json" <<'PY'
import json, sys
p = sys.argv[1]; ev = json.load(open(p))
ev["artifact_inventory_sha256"] = "f" * 64
json.dump(ev, open(p, "w"), indent=2)
PY
if assert_rejected "$d" "G6: artifact_inventory_sha256 mismatch"; then
  ok "aggregate: evidence bound to a different inventory -> rejected (obsolete/unverified)"
else
  bad "aggregate did not reject obsolete inventory binding"
fi

# --- schema: every emitted gate doc has the required keys ----------------------
if python3 - "${work}/happy/gate-evidence-G1.json" "${here}/evidence-schema.json" <<'PY'
import json, sys
ev = json.load(open(sys.argv[1]))
req = ["schema_version", "gate", "result", "candidate", "qualification", "artifact_inventory_sha256"]
missing = [k for k in req if k not in ev]
assert not missing, "missing keys: %s" % missing
assert ev["schema_version"] == "1"
for k in ("image_digest", "chart_digest", "build_source_sha", "build_run_id"):
    assert k in ev["candidate"], "candidate missing %s" % k
for k in ("harness_sha", "gate_contract_version", "run_id"):
    assert k in ev["qualification"], "qualification missing %s" % k
sys.exit(0)
PY
then ok "emitted evidence conforms to the version-1 schema (required keys present)"; else bad "emitted evidence missing required schema keys"; fi

# --- Part C: static assertions over qualify-candidate.yml (structure) ----------
# QC-R002 (independent parallel gates), QC-R005 (no rebuild), QC-R007 (no
# promotion), and diagnostics/evidence preserved on success AND failure are
# structural properties of the workflow; assert them statically here.
wf="${here}/../../../.github/workflows/qualify-candidate.yml"
if [ -f "${wf}" ]; then
  # each runtime gate is its OWN job that only needs verify-inventory (independent)
  for g in g3 g4 g5 g6; do
    if awk -v job="  ${g}:" '
        $0==job {inj=1; next}
        inj && /^  [a-z]/ {inj=0}
        inj && /needs:/ {print; found=1}
        END {exit found?0:1}' "${wf}" | grep -q "verify-inventory"; then
      ok "C ${g} is an independent job gated only on verify-inventory"
    else
      bad "C ${g} is not an independent verify-inventory-only job"
    fi
  done
  # #961/#978/#980 hollow-gate prevention: the recovery gates (G6_PVC,
  # G_HELM_HET, G_CLEANROOM) must be LISTED as mandatory AND fanned into the
  # aggregate, or they run green yet cannot block a release — the class guarded.
  for g in G6_PVC G_HELM_HET G_CLEANROOM; do
    case ",${MG}," in
      *",${g},"*) ok "C MANDATORY_GATES lists ${g} (release-enforced)" ;;
      *) bad "C MANDATORY_GATES does NOT list ${g} — gate runs but is not release-mandatory (hollow)" ;;
    esac
  done
  # helm-het-runtime (#978): an independent verify-inventory-only job that reuses
  # the SHARED heterogeneous harness and binds the candidate chart BY DIGEST.
  hetblk="$(awk -v job="  helm-het-runtime:" '$0==job{inj=1;next} inj&&/^  [a-z]/{inj=0} inj' "${wf}")"
  if printf '%s\n' "${hetblk}" | grep -q 'needs: verify-inventory'; then
    ok "C helm-het-runtime is an independent verify-inventory-only job"
  else
    bad "C helm-het-runtime is not an independent verify-inventory-only job"
  fi
  if printf '%s\n' "${hetblk}" | grep -q 'helm-heterogeneous-runtime-test.sh'; then
    ok "C helm-het-runtime reuses the shared heterogeneous harness (no divergent impl)"
  else
    bad "C helm-het-runtime does not invoke the shared heterogeneous harness"
  fi
  if printf '%s\n' "${hetblk}" | grep -q 'validate-digest.sh' \
     && printf '%s\n' "${hetblk}" | grep -q 'CANDIDATE_CHART_DIGEST'; then
    ok "C helm-het-runtime validates + pulls the candidate chart BY DIGEST (immutable binding)"
  else
    bad "C helm-het-runtime does not bind the candidate chart by digest"
  fi
  # #989: the candidate chart is in the ISOLATED charts-candidates repo at qualify
  # time (not the production charts repo). The gate MUST pull from staging.
  if printf '%s\n' "${hetblk}" | grep -q 'charts-candidates/signals' \
     && ! printf '%s\n' "${hetblk}" | grep -qE 'charts/signals' ; then
    ok "C helm-het-runtime pulls the chart from charts-candidates, not the production repo (#989)"
  else
    bad "C helm-het-runtime pulls the chart from the production charts repo — absent until promote (#913/#989)"
  fi
  # cleanroom (#947/#980): an independent verify-inventory-only job that runs ALL
  # THREE standalone install methods against the candidate (image+chart digests).
  crblk="$(awk -v job="  cleanroom:" '$0==job{inj=1;next} inj&&/^  [a-z]/{inj=0} inj' "${wf}")"
  if printf '%s\n' "${crblk}" | grep -q 'needs: verify-inventory'; then
    ok "C cleanroom is an independent verify-inventory-only job"
  else
    bad "C cleanroom is not an independent verify-inventory-only job"
  fi
  # grepping for the LITERAL shell tokens "$cr" docker/native/helm in the workflow
  # — the $cr must stay literal, so single quotes are intentional.
  # shellcheck disable=SC2016
  if printf '%s\n' "${crblk}" | grep -q 'standalone-cleanroom.sh' \
     && printf '%s\n' "${crblk}" | grep -qE '"\$cr" docker' \
     && printf '%s\n' "${crblk}" | grep -qE '"\$cr" native' \
     && printf '%s\n' "${crblk}" | grep -qE 'CLEANROOM_CHART=.*"\$cr" helm'; then
    ok "C cleanroom runs all three methods (docker + native + helm-by-digest) via the shared harness"
  else
    bad "C cleanroom does not run all three standalone install methods via the shared harness"
  fi
  if printf '%s\n' "${crblk}" | grep -q 'validate-digest.sh' \
     && printf '%s\n' "${crblk}" | grep -q 'CANDIDATE_CHART_DIGEST'; then
    ok "C cleanroom validates + binds the candidate image+chart BY DIGEST"
  else
    bad "C cleanroom does not bind the candidate artifacts by digest"
  fi
  # #989: the cleanroom gate's Helm leg must pull the candidate chart from the
  # ISOLATED charts-candidates repo (not production, absent until promote).
  if printf '%s\n' "${crblk}" | grep -q 'charts-candidates/signals' \
     && ! printf '%s\n' "${crblk}" | grep -qE 'charts/signals' ; then
    ok "C cleanroom pulls the chart from charts-candidates, not the production repo (#989)"
  else
    bad "C cleanroom pulls the chart from the production charts repo — absent until promote (#913/#989)"
  fi
  # the aggregate must fan in on the recovery gate jobs so their evidence reaches
  # the decision (a gate whose job result is never collected is hollow).
  aggneeds="$(awk '/^  aggregate:/{a=1} a&&/needs:/{print;exit}' "${wf}")"
  for j in g6-k8s-pvc helm-het-runtime cleanroom; do
    if printf '%s' "${aggneeds}" | grep -q "${j}"; then
      ok "C aggregate.needs includes ${j} (its evidence is fanned in)"
    else
      bad "C aggregate.needs is MISSING ${j} — its result never reaches the decision"
    fi
  done
  # exactly ONE needs: line references gate names — the aggregate job. If a gate
  # job coupled to another gate, a second such line would appear (serial chain).
  gate_needs="$(grep -E '^\s+needs:' "${wf}" | grep -Ec '(g1-g2|g3|g4|g5|g6)')"
  if [ "${gate_needs}" = 1 ]; then
    ok "C only the aggregate job fans in on the gates; no gate depends on another (no serial coupling)"
  else
    bad "C unexpected gate coupling — ${gate_needs} needs-lines reference gates (want 1: aggregate)"
  fi
  # aggregate runs even when gates failed
  if awk '/^  aggregate:/{a=1} a && /if: always\(\)/{print; found=1} END{exit found?0:1}' "${wf}" >/dev/null; then
    ok "C aggregate runs with if: always() (fail-closed over whatever evidence exists)"
  else
    bad "C aggregate is not if: always()"
  fi
  # QC-R007: no promotion ACTION in this workflow (match real publish mechanics,
  # not the words "publish"/"promote" that appear in comments and step names).
  if grep -Eiq 'action-gh-release|cosign sign |UpdateVisibility|docker push|^  promote:' "${wf}"; then
    bad "C qualify-candidate.yml contains a promotion/publish action (QC-R007 violated)"
  else
    ok "C qualify-candidate.yml performs NO promotion/publish action (QC-R007)"
  fi
  # QC-R005: no image/chart build in this workflow
  if grep -Eiq 'build-push-action|docker build|helm package|go build' "${wf}"; then
    bad "C qualify-candidate.yml builds an artifact (QC-R005 no-rebuild violated)"
  else
    ok "C qualify-candidate.yml builds nothing — qualifies existing digests (QC-R005)"
  fi
  # diagnostics + evidence preserved on failure too (if: always() on uploads)
  if [ "$(grep -c 'if: always()' "${wf}")" -ge 10 ]; then
    ok "C evidence + diagnostics uploads are guarded if: always() (preserved on failure)"
  else
    bad "C evidence/diagnostics uploads are not all if: always()"
  fi
else
  bad "C qualify-candidate.yml not found at ${wf}"
fi

echo "QUALIFICATION SELFTEST: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
