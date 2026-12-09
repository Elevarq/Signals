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
#   CANDIDATE_IMAGE_DIGEST  ghcr.io/elevarq/signals@sha256:...
#   CANDIDATE_CHART_REF     oci://ghcr.io/elevarq/charts/signals (+ --version)
#   CANDIDATE_CHART_VERSION chart version/digest to install
# Exit 0 = Helm install came up and /readyz passed; non-zero = failure.

set -euo pipefail

: "${CANDIDATE_IMAGE_DIGEST:?G4 K8s requires CANDIDATE_IMAGE_DIGEST}"
bash "$(dirname "$0")/../validate-digest.sh" "${CANDIDATE_IMAGE_DIGEST}" image
: "${CANDIDATE_CHART_REF:?G4 K8s requires CANDIDATE_CHART_REF (oci chart location)}"
: "${CANDIDATE_CHART_VERSION:?G4 K8s requires CANDIDATE_CHART_VERSION}"

need() { command -v "$1" >/dev/null 2>&1 || { echo "G4 K8s: required tool '$1' not installed" >&2; exit 1; }; }
need kind; need kubectl; need helm; need docker

CLUSTER="signals-g4"
NS="signals-g4"
cleanup() { kind delete cluster --name "${CLUSTER}" >/dev/null 2>&1 || true; }
trap cleanup EXIT

echo "G4 K8s: create ephemeral kind cluster"
kind create cluster --name "${CLUSTER}" --wait 120s

echo "G4 K8s: load the EXACT candidate image into the cluster (digest-bound)"
docker pull "${CANDIDATE_IMAGE_DIGEST}"
# kind needs a tag to load; tag the pulled digest locally, then load.
docker tag "${CANDIDATE_IMAGE_DIGEST}" "signals-candidate:g4"
kind load docker-image "signals-candidate:g4" --name "${CLUSTER}"

echo "G4 K8s: helm install the candidate chart (image overridden to the loaded candidate)"
kubectl create namespace "${NS}" >/dev/null 2>&1 || true
helm install signals "${CANDIDATE_CHART_REF}" --version "${CANDIDATE_CHART_VERSION}" \
  --namespace "${NS}" \
  --set image.repository=signals-candidate \
  --set image.tag=g4 \
  --set image.pullPolicy=Never \
  --wait --timeout 180s

echo "G4 K8s: assert the deployment rolled out and is ready"
kubectl -n "${NS}" rollout status deploy/signals --timeout 120s
# Readiness probe must actually report ready (store reachable + >=1 cycle path).
kubectl -n "${NS}" wait --for=condition=available deploy/signals --timeout 120s

echo "G4 K8s: PASS — real Helm install of ${CANDIDATE_IMAGE_DIGEST} came up and is ready"
