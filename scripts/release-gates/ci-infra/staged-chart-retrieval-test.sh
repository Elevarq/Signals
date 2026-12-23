#!/usr/bin/env bash
# staged-chart-retrieval-test.sh — BEHAVIOURAL regression for the candidate-chart
# retrieval contract used by the qualify-candidate.yml release gates G_HELM_HET
# and G_CLEANROOM (#989). A grep-only structural check is insufficient: this
# drives the ACTUAL retrieval commands (validate-digest.sh + helm pull by OCI
# digest) against a REAL local OCI registry and asserts:
#
#   POSITIVE  — the candidate chart is pulled BY DIGEST from the ISOLATED staging
#               repo; helm's content-addressed fetch verifies the retrieved
#               identity equals the requested digest.
#   NEGATIVE 1 — incorrect repository (correct digest, production repo) FAILS.
#   NEGATIVE 2 — missing artifact (correct repo, absent digest) FAILS.
#   NEGATIVE 3 — non-immutable reference: a mutable tag (not a pinned
#               <ref>@sha256:<hex>) is REJECTED by validate-digest.sh before any
#               pull, so a digest mismatch cannot be masked by a tag.
#
# The #989 defect was that the gates pulled from the production `charts` repo,
# where the candidate chart does not exist until promote (#913); the contract
# here mirrors the corrected staging retrieval. `--plain-http` is a local-registry
# transport detail only; the real gates pull from ghcr over HTTPS. CI-ONLY
# (docker + helm); fail-loud; tears the registry down on exit.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
VALIDATE="${here}/../validate-digest.sh"
pass=0; fail=0
ok()  { echo "  OK  $1"; pass=$((pass + 1)); }
bad() { echo "  FAIL $1"; fail=$((fail + 1)); }

command -v docker >/dev/null 2>&1 || { echo "docker required"; exit 1; }
command -v helm   >/dev/null 2>&1 || { echo "helm required"; exit 1; }

# High host port — NEVER 8080/8443 (conflicts with SSH forwards / CI ergonomics).
PORT=35000
REG="localhost:${PORT}"
CID="staged-chart-reg-$$"
WORK="$(mktemp -d)"
cleanup() { docker rm -f "${CID}" >/dev/null 2>&1 || true; rm -rf "${WORK}" 2>/dev/null || true; }
trap cleanup EXIT

echo "== start a local OCI registry (${REG}) =="
if ! docker run -d --rm --name "${CID}" -p "127.0.0.1:${PORT}:5000" registry:2 >/dev/null; then
  echo "could not start registry:2"; exit 1
fi
ready=""
for _ in $(seq 1 30); do
  if curl -fsS "http://${REG}/v2/" >/dev/null 2>&1; then ready=1; break; fi
  sleep 1
done
if [ -z "${ready}" ]; then echo "registry never became ready"; docker logs "${CID}" 2>&1 | tail -20; exit 1; fi

# A throwaway chart — content is irrelevant; only the retrieval contract matters.
mkdir -p "${WORK}/chart"
cat > "${WORK}/chart/Chart.yaml" <<YAML
apiVersion: v2
name: signals
version: 0.0.0-staged-test
YAML
if ! helm package "${WORK}/chart" -d "${WORK}/pkg" >/dev/null 2>&1; then
  bad "helm package failed"; echo "STAGED-CHART-RETRIEVAL TEST: ${pass} passed, ${fail} failed"; exit 1
fi

# Push ONLY to the ISOLATED staging repo (never the production repo) — mirrors
# build-stage (#913). Capture the immutable digest.
if ! helm push "${WORK}/pkg/signals-0.0.0-staged-test.tgz" "oci://${REG}/charts-candidates" --plain-http > "${WORK}/push.log" 2>&1; then
  bad "helm push to charts-candidates failed"; cat "${WORK}/push.log"
  echo "STAGED-CHART-RETRIEVAL TEST: ${pass} passed, ${fail} failed"; exit 1
fi
D="$(grep -oE 'sha256:[0-9a-f]{64}' "${WORK}/push.log" | head -1)"
if [ -z "${D}" ]; then
  bad "could not capture pushed chart digest"; cat "${WORK}/push.log"
  echo "STAGED-CHART-RETRIEVAL TEST: ${pass} passed, ${fail} failed"; exit 1
fi
echo "  staged chart digest: ${D}"

# ---------- POSITIVE: validate + pull by digest from staging ----------
staging_ref="oci://${REG}/charts-candidates/signals@${D}"
if bash "${VALIDATE}" "${staging_ref}" chart >/dev/null 2>&1; then
  ok "validate-digest accepts the pinned staging ref"
else
  bad "validate-digest rejected a valid pinned staging ref"
fi
mkdir -p "${WORK}/dest"
# helm pull @digest is content-addressed: success means the fetched bytes hash
# to the requested digest (identity verified by construction).
if helm pull "${staging_ref}" --plain-http --destination "${WORK}/dest" > "${WORK}/pull.log" 2>&1; then
  ok "candidate chart pulled BY DIGEST from charts-candidates; retrieved identity == requested ${D}"
else
  bad "could not pull the candidate chart by digest from charts-candidates"; cat "${WORK}/pull.log"
fi

# ---------- NEGATIVE 1: incorrect repository (production `charts`) ----------
if helm pull "oci://${REG}/charts/signals@${D}" --plain-http --destination "${WORK}/n1" >/dev/null 2>&1; then
  bad "NEG1: pulling the candidate chart from the PRODUCTION repo unexpectedly succeeded (the #989 bypass)"
else
  ok "NEG1: incorrect repository (production charts) fails — chart is isolated to charts-candidates (#913/#989)"
fi

# ---------- NEGATIVE 2: missing artifact (absent digest, correct repo) ----------
ABSENT="sha256:$(printf '%064d' 0)"
if helm pull "oci://${REG}/charts-candidates/signals@${ABSENT}" --plain-http --destination "${WORK}/n2" >/dev/null 2>&1; then
  bad "NEG2: pulling an absent digest unexpectedly succeeded"
else
  ok "NEG2: missing artifact (absent digest in the staging repo) fails closed"
fi

# ---------- NEGATIVE 3: non-immutable reference rejected before pull ----------
if bash "${VALIDATE}" "oci://${REG}/charts-candidates/signals:0.0.0-staged-test" chart >/dev/null 2>&1; then
  bad "NEG3: validate-digest ACCEPTED a mutable tag (not a pinned digest) — a mismatch could be masked"
else
  ok "NEG3: a mutable tag (non-pinned, not @sha256) is rejected before any pull (immutability)"
fi

echo "STAGED-CHART-RETRIEVAL TEST: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
