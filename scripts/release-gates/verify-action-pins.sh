#!/usr/bin/env bash
# RAP-R001..003 (#921). Verify workflow Git pins locally and in CI.
# Use a local gh login or the CI step's read-only GH_TOKEN.
set -euo pipefail
if [ "$#" -gt 1 ]; then
  echo "usage: $0 [workflow-dir]" >&2
  exit 2
fi
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
dir="$(cd "${1-"$root/.github/workflows"}" && pwd)"
cd "$root"
# Finish parsing every file before the first API request. Do not pipe the
# parser into a loop where a failed scan could leave a partial inventory.
pins="$(go run ./scripts/release-gates/action-pins "$dir")"
command -v gh >/dev/null || { echo "verify-action-pins: GitHub CLI required" >&2; exit 1; }
checked=0
while IFS=@ read -r repo sha; do
  if ! actual="$(gh api "repos/$repo/commits/$sha" --hostname github.com --jq .sha 2>/dev/null)" || [ "$actual" != "$sha" ]; then
    echo "verify-action-pins: cannot verify $repo@$sha. Check the commit, GitHub access and API limits." >&2
    exit 1
  fi
  checked=$((checked + 1))
done <<< "$pins"
[ "$checked" -gt 0 ]
echo "verify-action-pins: verified $checked distinct repository and commit pairs"
