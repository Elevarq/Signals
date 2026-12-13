#!/usr/bin/env bash
# verify-image-digest.sh <image_ref> <expected_digest>
#
# Fail-closed guard that the image at <image_ref> resolves (registry metadata,
# no layer pull) to EXACTLY <expected_digest>. Shared by the pre-merge
# helm-heterogeneous-runtime acceptance and (optionally) other gates (#991).
#
# Contract:
#   - BOTH arguments are REQUIRED; an empty ref or expected digest fails closed
#     (a missing/invalid approved-artifact configuration must never pass).
#   - The expected digest is supplied by an INDEPENDENT source — the central
#     pre-merge test-artifact config (.github/pre-merge-test-image.env) for
#     pre-merge, or the candidate inventory for release — NEVER derived from the
#     artifact under test, and NEVER from a floating tag.
#   - Moving a mutable tag cannot affect the result: callers pass a digest-pinned
#     ref, and the expected digest comes from the config/inventory, so a
#     newly-staged candidate does not change what this verifies.
set -euo pipefail
ref="${1:?image ref required (from the approved pre-merge config or the candidate inventory; no default, #991)}"
exp="${2:?expected digest required (independent source: config/inventory; no default, #991)}"

got=""
if command -v docker >/dev/null 2>&1; then
  got="$(docker buildx imagetools inspect --format '{{.Manifest.Digest}}' "$ref" 2>/dev/null || true)"
  if [ -z "$got" ]; then
    docker pull "$ref" >/dev/null 2>&1 || true
    got="$(docker inspect --format '{{index .RepoDigests 0}}' "$ref" 2>/dev/null | sed 's/.*@//' || true)"
  fi
fi
[ -n "$got" ] || { echo "FAIL: could not resolve the registry digest of '${ref}' — refusing an acceptance not bound to an approved artifact" >&2; exit 1; }
[ "$got" = "$exp" ] || { echo "FAIL: '${ref}' resolves to ${got}, not the approved/expected ${exp} — refusing a non-approved artifact" >&2; exit 1; }
echo "verified: ${ref} == approved immutable digest ${exp}"
