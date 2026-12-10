#!/usr/bin/env bash
#
# Acceptance-test reference validator (#896).
#
# Every `test:` name declared in an acceptance case (specifications/**.acceptance.md)
# MUST resolve to a real Go test function `func <Name>(`. A dangling reference —
# a renamed/removed/typo'd test the acceptance case still points at — is a hole
# in the knowledge layer: the criterion looks covered but nothing executes it.
# check-traceability.sh enforces rule->test-cell presence; this enforces that
# those named tests actually EXIST in source. Both run in CI.
#
# Exit 0 = every reference resolves; 1 = one or more dangling references.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"
cd "${REPO_ROOT}"

echo "==> acceptance-test references: every 'test:' name resolves to a real Go test"

missing=0
checked=0
while IFS= read -r name; do
  [ -n "${name}" ] || continue
  checked=$((checked + 1))
  if grep -rqE "func ${name}\(" --include='*_test.go' tests internal cmd 2>/dev/null; then
    continue
  fi
  echo "   ✗ DANGLING: an acceptance case references ${name} — no 'func ${name}(' in source"
  missing=$((missing + 1))
done < <(grep -rhoE 'test:[[:space:]]*\[?[A-Za-z0-9_, ]+' specifications --include='*.acceptance.md' 2>/dev/null \
  | grep -oE 'Test[A-Za-z0-9_]+' | sort -u)

if [ "${missing}" -gt 0 ]; then
  echo "acceptance-test references: ${missing} dangling (of ${checked} checked) — FAIL"
  exit 1
fi

echo "   ✓ acceptance-test references: all ${checked} resolve to a real Go test"
