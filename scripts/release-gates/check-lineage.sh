#!/usr/bin/env bash
#
# G1 lineage gate (docs/release/acceptance-contract.md).
#
# Rejects a release candidate whose commit does not descend from the recovery
# baseline db45491 (v2.0.0-beta.1, the multi-engine functional baseline). This
# is the structural guard against the beta.2/beta.3 failure — a candidate cut
# from a line that never contained the multi-engine baseline is rejected here.
#
# Usage: check-lineage.sh [candidate-ref]   (default: HEAD)
# Exit 0 = on-lineage; 1 = off-lineage / rejection; 2 = usage/repo error.

set -euo pipefail

# The recovery baseline. The candidate MUST descend from this commit.
BASELINE="db45491"

candidate="${1:-HEAD}"

if ! git rev-parse --git-dir >/dev/null 2>&1; then
  echo "G1 lineage: not a git repository" >&2
  exit 2
fi

if ! git cat-file -e "${BASELINE}^{commit}" 2>/dev/null; then
  echo "G1 lineage: recovery baseline ${BASELINE} not found in this repository" >&2
  exit 2
fi

if ! git cat-file -e "${candidate}^{commit}" 2>/dev/null; then
  echo "G1 lineage: candidate ref ${candidate} not found" >&2
  exit 2
fi

candidate_sha="$(git rev-parse --short "${candidate}")"

if git merge-base --is-ancestor "${BASELINE}" "${candidate}"; then
  echo "G1 lineage: OK — candidate ${candidate_sha} descends from recovery baseline ${BASELINE}"
  exit 0
fi

echo "G1 lineage: REJECT — candidate ${candidate_sha} does NOT descend from the recovery" >&2
echo "baseline ${BASELINE} (v2.0.0-beta.1, multi-engine). A candidate off this lineage" >&2
echo "repeats the beta.2/beta.3 release-engineering failure. Rebuild from main." >&2
exit 1
