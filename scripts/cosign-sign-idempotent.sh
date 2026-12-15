#!/usr/bin/env bash
# Elevarq/Signals#675, #1046. Sign and verify at this exact registry.
# An existing Rekor entry alone cannot prove that a signature reached
# the destination, including when the same digest is mirrored elsewhere.
set -euo pipefail

if [[ $# -ne 1 || -z "${1:-}" ]]; then
  echo "usage: ${0##*/} <ref>" >&2
  exit 2
fi

ref="$1"
status=0
output="$(cosign sign --yes "${ref}" 2>&1)" || status=$?
if [[ ${status} -ne 0 ]]; then
  printf '%s\n' "${output}" >&2
  # A digest, status from another service or registry error may contain
  # 409. Require both a Rekor conflict and its duplicate-entry message.
  if ! grep -qiE 'createLogEntryConflict|rekor\.sigstore\.dev/api/v1/log/entries.*409 Conflict' <<< "${output}" ||
     ! grep -qiF 'An equivalent entry already exists in the transparency log' <<< "${output}"; then
    exit "${status}"
  fi
else
  printf '%s\n' "${output}"
fi

# The original staged signature or the authorized promotion signature
# must verify at the actual destination. Do not trust other repositories.
cosign verify \
  --certificate-identity-regexp '^https://github\.com/Elevarq/Signals/\.github/workflows/(release-staged|promote-candidate)\.yml@refs/.*$' \
  --certificate-oidc-issuer 'https://token.actions.githubusercontent.com' \
  "${ref}" >/dev/null
if [[ ${status} -ne 0 ]]; then
  echo "cosign-sign-idempotent: verified ${ref} after Rekor duplicate, treating as success"
fi
