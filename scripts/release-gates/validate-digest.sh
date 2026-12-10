#!/usr/bin/env bash
#
# Artifact-digest binding validator (#899).
#
# Qualification evidence must bind to an EXACT immutable artifact digest. This
# rejects — immediately, fail-closed — a digest that is empty, malformed, or not
# a pinned `<ref>@sha256:<64-hex>` reference. A floating tag (`:latest`, `:v1`)
# is NOT a digest and is rejected. Used by the acceptance summary and by the
# staged promote step so no gate can "pass" against a non-pinned artifact.
#
# Usage: validate-digest.sh <digest> [label]
# Exit 0 = valid pinned digest; 2 = invalid (empty/malformed/tag).

set -euo pipefail

digest="${1-}"
label="${2:-artifact}"

if [ -z "${digest}" ]; then
  echo "digest(${label}): REJECT — empty; qualification requires a pinned <ref>@sha256:<hex> digest" >&2
  exit 2
fi

# Must be <ref>@sha256:<64 lowercase hex>. Reject tags and malformed refs.
if printf '%s' "${digest}" | grep -qE '^[A-Za-z0-9._/:-]+@sha256:[0-9a-f]{64}$'; then
  echo "digest(${label}): OK — ${digest}"
  exit 0
fi

echo "digest(${label}): REJECT — not a pinned <ref>@sha256:<64-hex> reference (got: ${digest})." >&2
echo "A floating tag (:latest, :vX) or a truncated/malformed digest is never a qualified artifact." >&2
exit 2
