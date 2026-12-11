#!/usr/bin/env bash
# G4_REVIEWER_ENTRYPOINT — independent-reviewer install-acceptance entrypoint.
# Conforms to docs/release/acceptance-contract.md reviewer interface:
#   input env: CANDIDATE_IMAGE_DIGEST, CANDIDATE_CHART_DIGEST
#   exit 0 = install acceptance passed against the digests; non-zero = fail.
#   must cover: clean Docker + Compose + Helm; JKL shape (2×PG + 1×MySQL +
#   shared storage); external connectivity.
#
# Digest-bound: FAILS CLOSED when CANDIDATE_IMAGE_DIGEST is unset.
#
# #944: the Helm-install (G4.b) and JKL-e2e (G4.c) legs are proven by VERIFYING
# the digest-bound evidence that provision-k8s.sh / provision-jkl.sh write ONLY on
# their real success path — NOT by trusting the bare G4_K8S_WIRED / G4_JKL_WIRED
# env flags (an unverified "it happened" claim). A missing/mismatched/false
# evidence file fails closed. Evidence lives under the same gate-diagnostics dir
# the provision scripts write to (GATE_DIAG_DIR default == capture-gate-diagnostics).
set -uo pipefail
DIGEST="${CANDIDATE_IMAGE_DIGEST:-}"
CHART="${CANDIDATE_CHART_DIGEST:-}"
if [ -z "$DIGEST" ]; then
  echo "G4: REJECT — CANDIDATE_IMAGE_DIGEST empty; install qualification requires a pinned image digest." >&2
  exit 1
fi
case "$DIGEST" in *@sha256:*) : ;; *) echo "G4: REJECT — image digest must be <ref>@sha256:… (got $DIGEST)" >&2; exit 1;; esac
here="$(cd "$(dirname "$0")" && pwd)"
DIAG="${GATE_DIAG_DIR:-$(pwd)/gate-diagnostics}"
fail=0

# G4.a external inbound connectivity (owner-G1): runnable now against the digest.
IMAGE="$DIGEST" HOST_PORT="${HOST_PORT:-38091}" "$here/g1_inbound_connectivity.sh" || fail=1

# G4.b clean Helm/Kubernetes install — verify provision-k8s.sh's real-execution
# evidence (digest-bound). A chart digest is still required input.
if [ -z "$CHART" ]; then
  echo "G4: REJECT — CANDIDATE_CHART_DIGEST empty; Helm install acceptance cannot run." >&2; fail=1
elif ! python3 "$here/verify-provision-evidence.py" --label "G4.k8s(Helm install)" \
        --expect-digest "$DIGEST" \
        --evidence "${DIAG}/g4-k8s/g4-k8s-evidence.json" \
        --require-assertions zero_target_ready,unreachable_target_ready,deployment_image_is_candidate; then
  echo "G4: REJECT — real Helm/Kubernetes install not verified (provision-k8s.sh evidence missing/mismatched)." >&2; fail=1
fi

# G4.c JKL-shape end-to-end (2×PG + 1×MySQL + shared storage + external signalsctl)
# — verify provision-jkl.sh's real-execution evidence (digest-bound).
if ! python3 "$here/verify-provision-evidence.py" --label "G4.jkl(e2e)" \
      --expect-digest "$DIGEST" \
      --evidence "${DIAG}/g4-jkl/g4-jkl-evidence.json" \
      --require-assertions external_admin_ok,per_target_engine_identity_ok,cross_uid_read_ok,restart_persistence_ok,snapshot_freshness_ok,partial_failure_isolation_ok \
      --require-targets pg-primary,pg-reporting,mysql-orders; then
  echo "G4: REJECT — JKL-shape clean-room e2e not verified (provision-jkl.sh evidence missing/mismatched)." >&2; fail=1
fi

if [ "$fail" = 0 ]; then echo "G4: PASS (image $DIGEST chart $CHART)"; else echo "G4: FAIL"; fi
exit "$fail"
