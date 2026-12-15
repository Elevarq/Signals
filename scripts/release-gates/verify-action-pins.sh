#!/usr/bin/env bash
# RAP-R001..003 (#921). Verify public GitHub action commits without tokens.
set -euo pipefail
if [ "$#" -gt 1 ]; then
  echo "usage: $0 [workflow-dir]" >&2
  exit 2
fi
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
dir="$(cd "${1-"$root/.github/workflows"}" && pwd)"
cd "$root"
# Finish parsing every file before the first fetch. A failed scan must
# never leave a partial inventory that can pass the guard.
pins="$(go run -buildvcs=false ./scripts/release-gates/action-pins "$dir")"
command -v git >/dev/null || { echo "verify-action-pins: Git required" >&2; exit 1; }
scratch="$(mktemp -d)"
trap 'rm -rf -- "$scratch"' EXIT

# No inherited helpers, auth headers, URL rewrites, proxies, .netrc or prompts.
# Keep the Git object store separate for each repository and SHA. An existing
# object in another repository cannot satisfy a fetch for a missing pin.
public_git() {
  env -i PATH="$PATH" HOME="$scratch" LC_ALL=C GIT_CONFIG_NOSYSTEM=1 \
    GIT_CONFIG_GLOBAL=/dev/null GIT_TERMINAL_PROMPT=0 \
    git -c http.followRedirects=false -c http.lowSpeedLimit=1 -c http.lowSpeedTime=30 \
    -C "$store" "$@" </dev/null
}

fail() {
  echo "verify-action-pins: cannot verify $repo@$sha ($1)" >&2
  exit 1
}

checked=0
while IFS=@ read -r repo sha; do
  store="$scratch/$checked"
  mkdir "$store"
  public_git init --bare --quiet --template= >/dev/null 2>&1 || fail "Git initialization failed"
  if ! error="$(public_git fetch --quiet --depth=1 --filter=tree:0 --no-tags --no-recurse-submodules \
      "https://github.com/$repo.git" "$sha" 2>&1)"; then
    # Classify only. Never print a raw server or client response.
    case "$error" in
      *"not our ref"*|*"couldn't find remote ref"*) fail "commit unavailable" ;;
      *"could not read Username"*|*"error: 40"[134]*) fail "public access denied" ;;
      *"error: 30"[12378]*) fail "redirect rejected" ;;
      *"error: 429"*) fail "rate limited" ;;
      *) fail "Git transport failed" ;;
    esac
  fi
  if ! actual="$(public_git rev-parse --verify 'FETCH_HEAD^{commit}' 2>/dev/null)" || [ "$actual" != "$sha" ]; then
    fail "expected exact commit object"
  fi
  checked=$((checked + 1))
done <<< "$pins"
[ "$checked" -gt 0 ]
echo "verify-action-pins: verified $checked distinct repository and commit pairs"
