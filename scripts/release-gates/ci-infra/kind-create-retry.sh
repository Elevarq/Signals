#!/usr/bin/env bash
# kind_create_with_retry (#983): bounded hardening of the kind-based
# mandatory gates against transient control-plane unavailability (etcd
# "request timed out" on shared runners). One recreate attempt: delete
# the half-born cluster, re-create, and verify the first API handshake.
# Deterministic bound — never an unbounded loop; a second failure is a
# real failure and propagates.
#
# Usage: kind_create_with_retry <cluster-name> [wait]
kind_create_with_retry() {
  local cluster="${1:?cluster name required}"
  local wait="${2:-120s}"
  local attempt
  for attempt in 1 2; do
    # The literal `kind create cluster` below is also load-bearing for
    # the g6 provisioning-guard grep.
    if kind create cluster --name "${cluster}" --wait "${wait}" \
       && kubectl --context "kind-${cluster}" get --raw /readyz >/dev/null 2>&1; then
      return 0
    fi
    echo "kind_create_with_retry: attempt ${attempt} failed for ${cluster} (transient etcd/apiserver?); cleaning up" >&2
    kind delete cluster --name "${cluster}" >/dev/null 2>&1 || true
    [ "${attempt}" = "2" ] && return 1
    sleep 5
  done
}
