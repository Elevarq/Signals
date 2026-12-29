#!/usr/bin/env bash
# g6-k8s-pvc-upgrade-test.sh — regression for the #961 G6 KUBERNETES-PVC upgrade
# runner. The live helm-upgrade-on-a-real-PVC path runs in CI's `g6-k8s-pvc` job
# (needs a kind cluster); this selftest guards the runner's INVARIANTS statically so
# the K8s-specific hazards (torn live capture, pod-disappearance-as-graceful,
# shared-PVC writers, a Docker-result masquerading as a K8s-PVC result) cannot
# silently return, and asserts it reuses the shared #945 preservation ORACLE whose
# behavioural negatives (lost snapshot / changed identity / incomplete migration /
# ledger drift REJECTED) are exercised by g6-upgrade-helpers-selftest. Run as CI job
# `g6-k8s-pvc-upgrade-selftest`. Analogous to g3-producer-readiness-test.sh.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
ps="${here}/provision-g6-k8s-pvc-upgrade.sh"
pass=0; fail=0
ok()  { echo "  OK  $1"; pass=$((pass + 1)); }
bad() { echo "  FAIL $1"; fail=$((fail + 1)); }

[ -f "${ps}" ] || { echo "provision-g6-k8s-pvc-upgrade.sh not found"; exit 1; }
[ -x "${ps}" ] || bad "runner is not executable (it is the G6_PVC_ENTRYPOINT target — must be +x)"
code="$(grep -vE '^\s*#' "${ps}")"   # executable lines only

# 1) Reuses the shared #945 oracle (no reimplemented equivalent, #931 req 4): sources
#    provision-g6-upgrade.sh and drives its assert_* functions.
if printf '%s' "${code}" | grep -q 'provision-g6-upgrade.sh' \
   && printf '%s' "${code}" | grep -q 'assert_migrated' \
   && printf '%s' "${code}" | grep -q 'assert_preserved' \
   && printf '%s' "${code}" | grep -q 'assert_idempotent'; then
  ok "reuses the shared #945 preservation oracle (sources provision-g6-upgrade.sh; assert_migrated/preserved/idempotent)"
else
  bad "does not reuse the shared #945 oracle (reimplemented equivalent or missing assertions)"
fi

# 2) It is a REAL Kubernetes-PVC helm upgrade: kind cluster + helm upgrade + the
#    chart's PVC, against the candidate image.
# #983: the bounded retry wrapper (kind-create-retry.sh) is the
# canonical create path; it contains the literal kind create cluster.
if printf '%s' "${code}" | grep -qE 'kind create cluster|kind_create_with_retry' \
   && printf '%s' "${code}" | grep -qE 'helm_release upgrade|helm (upgrade|"\$\{mode\}")'; then
  ok "stands up a real kind cluster and performs a helm upgrade (not an offline/data-layer substitute)"
else
  bad "does not perform a real kind + helm upgrade"
fi

# 3) Candidate pinned by DIGEST + loaded into kind (immutable, air-gapped,
#    pullPolicy=Never) — never a floating tag.
if printf '%s' "${code}" | grep -q 'CANDIDATE_IMAGE_DIGEST' \
   && printf '%s' "${code}" | grep -q 'kind load docker-image' \
   && printf '%s' "${code}" | grep -q 'pullPolicy=Never'; then
  ok "candidate + historical images are digest-pinned and loaded into kind (pullPolicy=Never)"
else
  bad "images are not digest-pinned/kind-loaded (floating-tag risk)"
fi

# 4) WRITER-QUIESCE before capture: the deployment is scaled to 0 and the DB is read
#    from a DEDICATED reader pod (g6-reader) mounting the released PVC — NEVER copied
#    or exec'd out of the live signals deployment pod.
if printf '%s' "${code}" | grep -qE 'scale deploy/.*--replicas=0' \
   && printf '%s' "${code}" | grep -q 'g6-reader:/data/signals.db' \
   && ! printf '%s' "${code}" | grep -qE 'kubectl +(-n[^|]*)?exec[^|]*signals\.db'; then
  ok "captures only after quiescing the writer (scale to 0), via a dedicated reader pod — no live-pod DB copy"
else
  bad "captures from a live/unquiesced pod (torn-copy risk) or never scales the writer down"
fi

# 5) Terminated exit status of the EXACT instance (containerID match) captured BEFORE
#    pod removal, reading state.terminated only (NEVER the ambiguous lastState of an
#    earlier restart); pod disappearance / mismatch fails closed; non-zero/137 fails.
if printf '%s' "${code}" | grep -q 'containerID' \
   && printf '%s' "${code}" | grep -qiE 'before pod removal|removed before' \
   && printf '%s' "${code}" | grep -qE '\[ "\$\{ec\}" = "0" \]' \
   && ! printf '%s' "${code}" | grep -q 'lastState'; then
  ok "captures the exact instance's terminated exit status (containerID match, state.terminated only, no lastState) before pod removal; fails closed otherwise"
else
  bad "capture is ambiguous (uses lastState / no containerID match) or does not fail closed on pod disappearance"
fi

# 6) Exclusive PVC access verified before mounting a reader (does NOT assume
#    RWO => single-pod): asserts no pod still references the claim.
if printf '%s' "${code}" | grep -q 'signals-data' \
   && printf '%s' "${code}" | grep -qi 'still referenced by writer'; then
  ok "verifies no remaining writer references the PVC before mounting a reader (no RWO=>single-pod assumption)"
else
  bad "does not verify exclusive PVC access before mounting the reader"
fi

# 7) integrity_check gate on the captured DB.
if printf '%s' "${code}" | grep -q 'PRAGMA integrity_check'; then
  ok "gates the captured DB on PRAGMA integrity_check"
else
  bad "no integrity_check on the captured DB"
fi

# 8) Recreate strategy (single-writer-safe stop-before-start) is the upgrade model.
if printf '%s' "${code}" | grep -qi 'Recreate'; then
  ok "upgrade relies on the chart's Recreate strategy (stop-before-start)"
else
  bad "does not reference the Recreate upgrade strategy"
fi

# 9) NON-INTERCHANGEABLE: evidence is stamped kubernetes-pvc and NEVER claims the
#    Docker named-volume variant (acceptance-contract proof #3 vs #2).
if printf '%s' "${code}" | grep -q 'variant=kubernetes-pvc' \
   && ! printf '%s' "${code}" | grep -q 'docker-named-volume'; then
  ok "evidence stamps variant=kubernetes-pvc and does not claim the Docker named-volume result"
else
  bad "evidence does not distinctly stamp kubernetes-pvc (silent-substitution risk)"
fi

# 10) Full source matrix (1.9.0/beta.1/beta.2/beta.3 + clean) via the shared pinned
#     digests G6_HISTORICAL (one source of truth with the Docker variant).
if printf '%s' "${code}" | grep -q 'G6_HISTORICAL' \
   && printf '%s' "${code}" | grep -qi 'clean candidate install'; then
  ok "covers the full source matrix (G6_HISTORICAL: 1.9.0/beta.1/beta.2/beta.3) + a clean install"
else
  bad "does not cover the full source matrix + clean install"
fi

# 11) The in-cluster PG target is TLS-less (sslmode=disable); the daemon hard-fails
#     config validation on a weak sslmode in non-prod unless SIGNALS_ALLOW_INSECURE_
#     PG_TLS=true. The runner MUST inject it (else the pod crash-loops at boot and the
#     helm install times out — the first live-run failure).
if printf '%s' "${code}" | grep -q 'sslmode=disable' \
   && printf '%s' "${code}" | grep -q 'SIGNALS_ALLOW_INSECURE_PG_TLS'; then
  ok "runner injects SIGNALS_ALLOW_INSECURE_PG_TLS for the sslmode=disable target (no boot-time config-validation crash)"
else
  bad "runner uses sslmode=disable without SIGNALS_ALLOW_INSECURE_PG_TLS — daemon will hard-fail config validation at boot"
fi

echo "G6-K8S-PVC-UPGRADE TEST: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
