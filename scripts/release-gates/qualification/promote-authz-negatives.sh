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
  "inventory_verified": true, "rejected_reasons": [],
  "artifact_inventory_sha256": "$(printf 'f%.0s' {1..64})"
}
JSON
# Use complete records, including a separately requalified G4. Exercise
# the real CLI below with each contradiction in isolation (#931).
python3 - "$work" "$here/../../../.github/workflows/qualify-candidate.yml" <<'PY' || exit 1
import copy, json, pathlib, re, sys
root = pathlib.Path(sys.argv[1])
workflow = pathlib.Path(sys.argv[2]).read_text()
doc = json.loads((root / "decision.ok.json").read_text())
required = "G1 G2 G3 G4 G5 G6 G6_PVC G_HELM_HET G_CLEANROOM".split()
if (re.findall(r'^  MANDATORY_GATES: (\S+)$', workflow, re.M) != [",".join(required)]
        or re.findall(r'^  GATE_CONTRACT_VERSION: "(\d+)"$', workflow, re.M) != ["2"]):
    sys.exit("Reconcile promotion tests and consumer with the mandatory qualification contract")
doc["mandatory_gates"] = required
doc["gates"] = {g: dict(result="success", evidence=f"gate-evidence-{g}.json",
                        qualification_harness_sha="a"*40, run_id="123-1",
                        gate_contract_version="2") for g in required}
doc["qualification"] = dict(harness_sha="a"*40, run_id="123-1")
doc["gates"]["G4"].update(qualification_harness_sha="b"*40, run_id="124-1")

def write(name, obj):
    (root / f"decision.{name}.json").write_text(json.dumps(obj))

write("ok", doc)
for g in required:
    d = copy.deepcopy(doc)
    del d["gates"][g]
    write("missing-"+g, d)
for status in ["failure", "neutral", "skipped", None]:
    d = copy.deepcopy(doc)
    d["gates"]["G5"]["result"] = status
    write(str(status), d)
for key in ("evidence", "qualification_harness_sha", "run_id", "gate_contract_version"):
    d = copy.deepcopy(doc)
    del d["gates"]["G5"][key]
    write(key, d)
d = copy.deepcopy(doc)
d["gates"]["G5"]["gate_contract_version"] = "1"
write("stale", d)
write("omitted", dict(doc, mandatory_gates=required[:-1]))
write("duplicate", dict(doc, mandatory_gates=required+["G5"]))
write("malformed", dict(doc, gates={"G5":"success"}))
write("consistent", dict(doc, candidate=dict(doc["candidate"], artifact_inventory_sha256=doc["artifact_inventory_sha256"])))
write("conflict", dict(doc, candidate=dict(doc["candidate"], artifact_inventory_sha256="0"*64)))
write("run", dict(doc, candidate=dict(doc["candidate"], build_run_id=None)))
write("source", dict(doc, candidate=dict(doc["candidate"], build_source_sha=int("8"*40))))
write("harness-type", dict(doc, qualification=dict(doc["qualification"], harness_sha=int("5"*40))))
write("schema-type", dict(doc, schema_version=1))
write("harness", dict(doc, qualification={}))
write("inventory", dict(doc, inventory_verified=False))
write("hash", dict(doc, artifact_inventory_sha256=""))
write("reasons", dict(doc, rejected_reasons=["failure"]))
PY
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

# A positive summary cannot replace any gate record.
for gate in G1 G2 G3 G4 G5 G6 G6_PVC G_HELM_HET G_CLEANROOM; do
  neg "missing gate $gate" "$gate:" --decision "$work/decision.missing-$gate.json"
done
for kind in failure neutral skipped None evidence qualification_harness_sha run_id gate_contract_version malformed; do
  neg "invalid G5 $kind" "G5:" --decision "$work/decision.$kind.json"
done
neg "downgrade" "G5:" --decision "$work/decision.stale.json" --require-contract G5=1
for kind in omitted duplicate; do
  neg "$kind declaration" "mandatory_gates" --decision "$work/decision.$kind.json"
done
if python3 "$CONSUME" --decision "$work/decision.consistent.json" "${BASE[@]}" >/dev/null 2>&1; then
  ok "matching nested inventory hash allowed"
else
  bad "matching nested inventory hash refused"
fi
neg "inventory conflict" "artifact_inventory_sha256" --decision "$work/decision.conflict.json"
neg "missing build run" "build_run_id" --decision "$work/decision.run.json"
neg "numeric source" "build_source_sha" --decision "$work/decision.source.json"
neg "numeric harness" "qualification provenance" --decision "$work/decision.harness-type.json"
neg "numeric schema" "unsupported decision schema_version" --decision "$work/decision.schema-type.json"
neg "missing qualification" "qualification provenance" --decision "$work/decision.harness.json"
neg "malformed contract" "invalid contract" --require-contract G3
neg "duplicate contract" "invalid contract" --require-contract G3=3,G3=2
neg "inventory unverified" "inventory_verified" --decision "$work/decision.inventory.json"
neg "invalid inventory hash" "artifact_inventory_sha256" --decision "$work/decision.hash.json"
neg "contradictory summary" "rejected_reasons" --decision "$work/decision.reasons.json"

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
