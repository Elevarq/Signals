#!/usr/bin/env bash
# capture-gate-diagnostics.sh — capture a full diagnostic bundle from a
# qualification provisioning stage BEFORE the stage tears its infrastructure down
# (#923). Invoked from each provisioning script's EXIT trap so a failure (e.g. a
# helm install that never becomes Ready) is diagnosable from the job artifacts
# instead of leaving only an opaque "context deadline exceeded".
#
#   capture_gate_diagnostics <label> [namespace] [release]
#
# Writes to ${GATE_DIAG_DIR:-<cwd>/gate-diagnostics}/<label>/. Everything is
# best-effort (`|| true`) and must NEVER change the caller's exit status — the
# trap captures and restores the original rc around this call. Secret VALUES are
# redacted: we deliberately never dump `kubectl get secret -o yaml`, and all
# captured text is passed through a redaction filter for token/password-shaped
# strings.
set -uo pipefail

# redact_secrets masks credential-shaped values from captured text: key/value
# credentials, Bearer tokens, DSN passwords (scheme://user:pass@host), and PEM
# private-key / signing material. Never exhaustive, but removes the realistic
# exposure surface of pod logs, describe output, and manifests.
redact_secrets() {
  sed -E \
    -e 's/(password|passwd|token|secret|api[_-]?key|signing[_-]?key|seed)([":= ]+)[^"[:space:]]+/\1\2<REDACTED>/Ig' \
    -e 's/(Bearer )[A-Za-z0-9._-]+/\1<REDACTED>/g' \
    -e 's#(://[^:/@[:space:]]+:)[^@/[:space:]]+@#\1<REDACTED>@#g' \
    -e '/-----BEGIN [A-Z ]*PRIVATE KEY-----/,/-----END [A-Z ]*PRIVATE KEY-----/{/-----(BEGIN|END) [A-Z ]*PRIVATE KEY-----/!s/.*/<REDACTED>/;}'
}

capture_gate_diagnostics() {
  local label="${1:-gate}" ns="${2:-}" release="${3:-}"
  local base="${GATE_DIAG_DIR:-$(pwd)/gate-diagnostics}"
  local out="${base}/${label}"
  mkdir -p "${out}" 2>/dev/null || return 0
  {
    echo "# gate diagnostics: ${label} (ns=${ns:-<none>} release=${release:-<none>})"
    echo "# captured before teardown"
  } > "${out}/README.txt" 2>/dev/null || true

  # Container/runtime state (always available — covers the docker-based G4-JKL
  # and G5-storage stages that have no kubectl context).
  docker ps -a 2>&1 | redact_secrets > "${out}/docker-ps.txt" || true
  df -h > "${out}/df.txt" 2>&1 || true
  mount 2>&1 | redact_secrets > "${out}/mounts.txt" || true
  # Per-container logs + inspect (state, exit code, mounts) for every container.
  local cids; cids="$(docker ps -aq 2>/dev/null)"
  for c in ${cids}; do
    local cname; cname="$(docker inspect -f '{{.Name}}' "${c}" 2>/dev/null | tr -d '/')"
    [ -n "${cname}" ] || cname="${c}"
    docker logs --tail 500 "${c}" 2>&1 | redact_secrets > "${out}/container-${cname}.log" || true
    docker inspect -f 'status={{.State.Status}} exit={{.State.ExitCode}} oom={{.State.OOMKilled}} restarts={{.RestartCount}} mounts={{range .Mounts}}{{.Source}}:{{.Destination}} {{end}}' "${c}" 2>&1 | redact_secrets > "${out}/container-${cname}.state.txt" || true
  done

  # Kubernetes state (when a cluster/context is reachable).
  if command -v kubectl >/dev/null && kubectl version >/dev/null 2>&1; then
    kubectl get nodes -o wide 2>&1 | redact_secrets > "${out}/nodes.txt" || true
    kubectl describe nodes 2>&1 | redact_secrets > "${out}/nodes-describe.txt" || true
    kubectl get pods -A -o wide 2>&1 | redact_secrets > "${out}/pods-all.txt" || true
    kubectl get pvc,pv,storageclass -A -o wide 2>&1 | redact_secrets > "${out}/storage.txt" || true
    local nsflag=""; [ -n "${ns}" ] && nsflag="-n ${ns}"
    # shellcheck disable=SC2086
    kubectl get events ${nsflag} --sort-by=.lastTimestamp 2>&1 | redact_secrets > "${out}/events.txt" || true
    # shellcheck disable=SC2086
    kubectl describe pods ${nsflag} 2>&1 | redact_secrets > "${out}/pods-describe.txt" || true
    # Per-pod current + previous logs; effective uid/gid + /data perms.
    if [ -n "${ns}" ]; then
      local pods; pods="$(kubectl get pods -n "${ns}" -o name 2>/dev/null)"
      for p in ${pods}; do
        local safe="${p#pod/}"
        kubectl logs -n "${ns}" "${p}" --all-containers --tail=500 2>&1 | redact_secrets > "${out}/logs-${safe}.txt" || true
        kubectl logs -n "${ns}" "${p}" --all-containers --previous --tail=500 2>&1 | redact_secrets > "${out}/logs-${safe}.previous.txt" || true
        kubectl exec -n "${ns}" "${p}" -- sh -c 'id; echo "---"; ls -ld /data 2>&1; ls -la /data 2>&1' 2>&1 | redact_secrets > "${out}/exec-${safe}-id-perms.txt" || true
      done
    fi
  fi

  # Helm release state.
  if command -v helm >/dev/null && [ -n "${release}" ] && [ -n "${ns}" ]; then
    helm status "${release}" -n "${ns}" 2>&1 | redact_secrets > "${out}/helm-status.txt" || true
    helm get manifest "${release}" -n "${ns}" 2>&1 | redact_secrets > "${out}/helm-manifest.txt" || true
    helm get values "${release}" -n "${ns}" 2>&1 | redact_secrets > "${out}/helm-values.txt" || true
  fi

  echo "gate diagnostics captured: ${out}" >&2
}

# Allow direct invocation: capture-gate-diagnostics.sh <label> [ns] [release]
if [ "${BASH_SOURCE[0]}" = "${0}" ]; then
  capture_gate_diagnostics "$@"
fi
