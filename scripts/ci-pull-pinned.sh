#!/usr/bin/env bash
# CI only (#958). Never wrap a seed, build, docker run or test in this loop.
set -euo pipefail

transient() {
  case "$1" in
    *"unauthorized:"*|*"denied:"*|*"manifest unknown"*|*"digest mismatch"*) return 1 ;;
    *"context deadline exceeded"*|*"Client.Timeout exceeded"*|*"i/o timeout"*|\
    *"TLS handshake timeout"*|*"connection reset by peer"*|\
    *"500 Internal Server Error"*|*"502 Bad Gateway"*|\
    *"503 Service Unavailable"*|*"504 Gateway Timeout"*) return 0 ;;
    *) return 1 ;;
  esac
}

(( $# )) || { echo "Expected a digest-pinned image" >&2; exit 2; }
for image in "$@"; do
  [[ "$image" =~ ^[a-z0-9][a-z0-9._/:-]*@sha256:[0-9a-f]{64}$ ]] ||
    { echo "Expected a digest-pinned image" >&2; exit 2; }
  for attempt in 1 2 3; do
    echo "Pulling $image (attempt $attempt/3)"
    if error=$(docker pull "$image" 2>&1 >/dev/null); then
      break
    else
      rc=$?
    fi
    printf '%s\n' "$error" >&2
    if [ "$attempt" -eq 3 ] || ! transient "$error"; then exit "$rc"; fi
    sleep "$((attempt * 5))"
  done
  # Inspect the exact reference, including when Docker normalized repo:tag@digest.
  refs=$(docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$image")
  grep -Eq "@${image##*@}$" <<< "$refs" ||
    { echo "Docker did not resolve the requested digest for $image" >&2; exit 1; }
done
