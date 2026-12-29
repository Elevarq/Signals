#!/usr/bin/env bash
#
# G4 Kubernetes/Helm provisioning + ACTUAL install assertions (#2).
#
# Owner-side CI execution infrastructure for the reviewer's G4 gate. It performs
# a REAL Helm install of the candidate chart+image into an ephemeral kind
# cluster on a GitHub-hosted runner and asserts the deployment actually comes up
# (rollout + readiness) — it does NOT merely set G4_K8S_WIRED. On success the
# caller may set G4_K8S_WIRED=1; on any failure this exits non-zero and the flag
# must NOT be set.
#
# Inputs (env):
#   CANDIDATE_IMAGE_DIGEST  signed candidate image reference with digest
#   CANDIDATE_CHART_REF     candidate OCI chart repository
#   CANDIDATE_CHART_VERSION expected chart and application version
#   CANDIDATE_CHART_DIGEST  immutable digest to install
# Exit 0 = Helm install came up and /readyz passed; non-zero = failure.

set -euo pipefail
. "$(dirname "$0")/kind-create-retry.sh"  # #983: bounded kind-create retry

: "${CANDIDATE_IMAGE_DIGEST:?G4 K8s requires CANDIDATE_IMAGE_DIGEST}"
bash "$(dirname "$0")/../validate-digest.sh" "${CANDIDATE_IMAGE_DIGEST}" image
: "${CANDIDATE_CHART_REF:?G4 K8s requires CANDIDATE_CHART_REF (oci chart location)}"
: "${CANDIDATE_CHART_VERSION:?G4 K8s requires CANDIDATE_CHART_VERSION}"

need() { command -v "$1" >/dev/null 2>&1 || { echo "G4 K8s: required tool '$1' not installed" >&2; exit 1; }; }
need kind; need kubectl; need helm; need docker

CLUSTER="signals-g4"
NS="signals-g4"
cleanup() { kind delete cluster --name "${CLUSTER}" >/dev/null 2>&1 || true; }
# shellcheck source=scripts/release-gates/ci-infra/capture-gate-diagnostics.sh
. "$(dirname "$0")/capture-gate-diagnostics.sh"
# #925: resolve the chart-generated Deployment by Helm instance labels (never a
# hardcoded `deploy/signals` — the chart names it `<release>-signals`), asserting
# exactly one owned match running the candidate image, before rollout/readiness.
# shellcheck source=scripts/release-gates/ci-infra/resolve-candidate-deployment.sh
. "$(dirname "$0")/resolve-candidate-deployment.sh"
# The candidate image the chart runs in G4 (loaded into kind as this local ref).
CANDIDATE_LOCAL_IMAGE="signals-candidate:g4"
# On ANY exit, capture the full diagnostic bundle BEFORE teardown, then restore
# the original exit code (#923): a failed install (e.g. a pod that never becomes
# Ready) is diagnosable from the preserved artifacts, never an opaque timeout.
on_exit() { local rc=$?; capture_gate_diagnostics g4-k8s "${NS}" signals || true; cleanup; exit "${rc}"; }
trap on_exit EXIT

echo "G4 K8s: create ephemeral kind cluster"
kind_create_with_retry "${CLUSTER}" 120s

echo "G4 K8s: load the EXACT candidate image into the cluster (digest-bound)"
docker pull "${CANDIDATE_IMAGE_DIGEST}"
# kind needs a tag to load; tag the pulled digest locally, then load.
docker tag "${CANDIDATE_IMAGE_DIGEST}" "signals-candidate:g4"
kind load docker-image "signals-candidate:g4" --name "${CLUSTER}"

echo "G4 K8s [leg 1/2]: helm install the candidate chart with ZERO targets (chart default)"
kubectl create namespace "${NS}" >/dev/null 2>&1 || true
chart_ref="${CANDIDATE_CHART_REF}@${CANDIDATE_CHART_DIGEST:?missing digest}"
bash "$(dirname "$0")/../validate-digest.sh" "$chart_ref" chart
mkdir "$RUNNER_TEMP/g4-chart"
helm pull "$chart_ref" --destination "$RUNNER_TEMP/g4-chart"
chart="$(bash "$(dirname "$0")/candidate-runtime.sh" chart "$RUNNER_TEMP/g4-chart" "$CANDIDATE_CHART_VERSION")"
helm install signals "$chart" \
  --namespace "${NS}" \
  --set image.repository=signals-candidate \
  --set image.tag=g4 \
  --set image.pullPolicy=Never \
  --wait --timeout 180s

echo "G4 K8s [leg 1/2]: assert the zero-target deployment rolled out and is Ready"
# Service readiness (#922): a target-less instance MUST become Ready — readiness
# is store+init+subsystem health, never collection. --wait above already gates on
# the readiness probe; this resolves the exact chart-generated Deployment (#925),
# asserts it is the one owned candidate-image Deployment, then rollout + ready.
assert_deployment_ready "${NS}" signals "${CANDIDATE_LOCAL_IMAGE}"

echo "G4 K8s [leg 2/2]: helm upgrade with an UNREACHABLE configured target — must STILL become Ready (#922)"
# Readiness must be independent of target reachability: configuring a target that
# can never be reached must not keep the pod out of Ready (the pre-#922 defect
# would hang here forever). The target config must be DAEMON-VALID so the process
# starts — otherwise it fail-loud-exits at config validation and never reaches the
# readiness question (#927). This uses a PRODUCTION-SAFE config — sslmode=verify-full
# with a CA (the image's own ca-certificates bundle) — NOT a security-policy
# override. verify-full validates offline (the CA file is only read when a
# connection is built, which never succeeds here), so the daemon starts and the
# target is simply unreachable. Verified against the candidate binary at env=prod:
# /readyz=200 while collection fails-loud on the host. The CA path exists in the
# image (Dockerfile: apk add ca-certificates).
helm upgrade signals "$chart" \
  --namespace "${NS}" --reuse-values \
  --set target.host=unreachable.invalid.example \
  --set target.sslmode=verify-full \
  --set target.sslRootCertFile=/etc/ssl/certs/ca-certificates.crt \
  --wait --timeout 180s
assert_deployment_ready "${NS}" signals "${CANDIDATE_LOCAL_IMAGE}"

echo "G4 K8s: PASS — real Helm install of ${CANDIDATE_IMAGE_DIGEST} is Ready both target-less and with an unreachable target (readiness decoupled from collection, #922). Collection acceptance is proven independently by G3."

# #944: record REAL-execution evidence (digest-bound), replacing the bare
# G4_K8S_WIRED env flag. Reaching this line means both legs' fail-loud
# assert_deployment_ready calls passed. The reviewer entrypoint verifies this
# file (digest + assertions) rather than trusting an unverified boolean.
python3 "$(dirname "$0")/emit-provision-evidence.py" \
  --out "${GATE_DIAG_DIR:-$(pwd)/gate-diagnostics}/g4-k8s/g4-k8s-evidence.json" \
  --digest "${CANDIDATE_IMAGE_DIGEST}" --gate G4.k8s \
  --assertions zero_target_ready,unreachable_target_ready,deployment_image_is_candidate \
  --observed "namespace=${NS},local_image=${CANDIDATE_LOCAL_IMAGE}"
