#!/usr/bin/env bash
# Independent negative control. Only an explicit failure on the inaccessible
# exchange counts. The image defaults must pass private store initialization.
set -euo pipefail
: "${IMAGE:?missing candidate}"
if docker info --format '{{.OperatingSystem}}' | grep -qi 'docker desktop'; then exit 2; fi
root=$(mktemp -d)
trap 'rm -d "$root"' EXIT
chmod 0500 "$root"
rc=0
log=$(timeout -k 5 45 docker run --rm --network none \
  -e SIGNALS_API_TOKEN=test-token-32-characters-minimum-xx \
  -e SIGNALS_EXPORT_ON_COLLECT=true -e SIGNALS_EXPORT_DEST=/inbox \
  -v "$root:/inbox" "$IMAGE" 2>&1) || rc=$?
if [[ $rc != 1 || $log != *"export_dest directory /inbox is not writable"* ||
      $log == *"data directory /data is not writable"* ]]; then
  echo "G5 failed to establish the expected /inbox rejection (exit $rc)" >&2
  exit 1
fi
echo "G5 independent negative control passed at /inbox"
