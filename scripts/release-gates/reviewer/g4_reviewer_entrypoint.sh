#!/usr/bin/env bash
# G4_REVIEWER_ENTRYPOINT — independent-reviewer install-acceptance entrypoint.
# Conforms to docs/release/acceptance-contract.md reviewer interface:
#   input env: CANDIDATE_IMAGE_DIGEST, CANDIDATE_CHART_DIGEST
#   exit 0 = install acceptance passed against the digests; non-zero = fail.
#   must cover: clean Docker + Compose + Helm; JKL shape (2×PG + 1×MySQL +
#   shared storage); external connectivity.
#
# Digest-bound: FAILS CLOSED when CANDIDATE_IMAGE_DIGEST is unset.
set -uo pipefail
DIGEST="${CANDIDATE_IMAGE_DIGEST:-}"
CHART="${CANDIDATE_CHART_DIGEST:-}"
if [ -z "$DIGEST" ]; then
  echo "G4: REJECT — CANDIDATE_IMAGE_DIGEST empty; install qualification requires a pinned image digest." >&2
  exit 1
fi
case "$DIGEST" in *@sha256:*) : ;; *) echo "G4: REJECT — image digest must be <ref>@sha256:… (got $DIGEST)" >&2; exit 1;; esac
here="$(cd "$(dirname "$0")" && pwd)"
fail=0

# G4.a external inbound connectivity (owner-G1): runnable now against the digest.
IMAGE="$DIGEST" HOST_PORT="${HOST_PORT:-38091}" "$here/g1_inbound_connectivity.sh" || fail=1

# G4.b clean Helm install against the chart digest — requires a cluster (CI).
if [ -z "$CHART" ]; then
  echo "G4: REJECT — CANDIDATE_CHART_DIGEST empty; Helm install acceptance cannot run." >&2; fail=1
elif [ -z "${G4_K8S_WIRED:-}" ]; then
  echo "G4: REJECT — actual Helm/Kubernetes install not yet exercised (render is not install)." >&2; fail=1
fi

# G4.c JKL-shape end-to-end (2×PG + 1×MySQL + shared storage + external signalsctl)
if [ -z "${G4_JKL_WIRED:-}" ]; then
  echo "G4: REJECT — JKL-shape clean-room install not yet exercised against the digest." >&2; fail=1
fi

[ "$fail" = 0 ] && echo "G4: PASS (image $DIGEST chart $CHART)" || echo "G4: FAIL"
exit "$fail"
