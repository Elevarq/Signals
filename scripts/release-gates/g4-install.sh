#!/usr/bin/env bash
#
# G4 installation-acceptance gate (docs/release/acceptance-contract.md).
#
# Clean-room Docker + Docker Compose + Helm install of the EXACT candidate
# artifacts, JKL-representative deployment (2x PostgreSQL + 1x MySQL + shared
# storage), external signalsctl connectivity, and the artifact-pin check.
#
# This gate overlaps the independent reviewer's acceptance tests. When the
# reviewer-owned entrypoint is present it is executed; otherwise this gate
# FAILS CLOSED — a not-yet-wired mandatory gate is a failure, NEVER a pass
# (acceptance-contract rejection condition 5). It must not be made to exit 0
# until real install acceptance runs against the candidate digest.
#
# Inputs (env): CANDIDATE_IMAGE_DIGEST, CANDIDATE_CHART_DIGEST.
# Exit 0 = pass; non-zero = gate failure / not yet wired.

set -euo pipefail

REVIEWER_ENTRY="${G4_REVIEWER_ENTRYPOINT:-}"

# Artifact-pin check is Signals-side and always runs: no :latest / stale tag in
# customer-facing install surfaces.
echo "G4: artifact-pin check (no :latest in customer install surfaces)"
root="$(git rev-parse --show-toplevel)"
if grep -RInE 'image:\s*\S+:latest' "$root/examples" "$root/deploy/helm" 2>/dev/null; then
  echo "G4: REJECT — a customer install surface references a :latest image" >&2
  exit 1
fi

if [ -n "$REVIEWER_ENTRY" ] && [ -x "$REVIEWER_ENTRY" ]; then
  echo "G4: running reviewer-owned install acceptance: $REVIEWER_ENTRY"
  exec "$REVIEWER_ENTRY"
fi

echo "G4: NOT WIRED — reviewer install-acceptance entrypoint absent." >&2
echo "G4 is a MANDATORY gate; a not-yet-wired mandatory gate fails closed." >&2
echo "Set G4_REVIEWER_ENTRYPOINT to the reviewer's clean-room install runner," >&2
echo "run against CANDIDATE_IMAGE_DIGEST + CANDIDATE_CHART_DIGEST." >&2
exit 1
