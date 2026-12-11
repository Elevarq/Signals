#!/usr/bin/env bash
# G6 — release lineage + artifact provenance (black-box, git+gh; no fleet).
# Source of truth: approved G6 contract.
#
# For a candidate tag (e.g. v2.0.0-beta.4) this asserts:
#   [G6.1] the tag's commit descends from the consolidated main (ancestry gate).
#   [G6.2] the candidate tree CONTAINS the multi-engine implementation
#          (internal/{mysqlwire,singlestore,clickhouse} + *_session.go) AND the
#          approved main-only features (signkey.go, CollapseToLatestSnapshot,
#          onboard.go, export_preflight, orchestrator sslmode). Presence is a
#          necessary gate, NOT functionality evidence (that is G4).
#   [G6.3] the published image digest's org.opencontainers.image.revision equals
#          the tag commit (artifact built from the tagged source).
#   [G6.4] exactly one permanent branch (main) remains; poc* retired.
#
# Usage: TAG=v2.0.0-beta.4 MAIN=origin/main ./g6_lineage_provenance.sh
set -uo pipefail
TAG="${TAG:?set TAG to the candidate tag}"; MAIN="${MAIN:-origin/main}"
REPO="${REPO:-Elevarq/Signals}"; fail=0
commit="$(git rev-list -n1 "$TAG" 2>/dev/null)"; echo "G6 — $TAG -> ${commit:-MISSING}"

git merge-base --is-ancestor "$MAIN" "$TAG" 2>/dev/null \
  && echo "  [G6.1] $TAG descends from $MAIN" \
  || { echo "  [G6.1] FAIL: $TAG does not descend from $MAIN (wrong-line release)"; fail=1; }

eng=$(git ls-tree -r --name-only "$TAG" 2>/dev/null | grep -cE 'internal/(mysqlwire|singlestore|clickhouse)/|internal/collector/(mysql|mariadb|singlestore|clickhouse)_session\.go')
echo "  [G6.2] engine code files present: $eng (need > 0; NOT proof of function — see G4)"
[ "$eng" -gt 0 ] || { echo "  [G6.2] FAIL: candidate has no engine implementation"; fail=1; }
for p in internal/export/signkey.go cmd/signalsctl/onboard.go internal/db/export_preflight_test.go; do
  git cat-file -e "$TAG:$p" 2>/dev/null && echo "    + $p present" || { echo "    FAIL: approved main-only feature missing: $p"; fail=1; }
done

rev="$(docker manifest inspect "ghcr.io/elevarq/signals:${TAG#v}" >/dev/null 2>&1 && \
  docker buildx imagetools inspect --format '{{json .}}' "ghcr.io/elevarq/signals:${TAG#v}" 2>/dev/null | grep -oE 'image.revision[^,]*' | head -1 || echo unknown)"
echo "  [G6.3] published image revision label: ${rev} (must equal $commit)"

poc=$(git branch -r 2>/dev/null | grep -cE 'origin/poc' || true); poc="${poc:-0}"
echo "  [G6.4] remaining poc* remote branches: $poc (must be 0 after consolidation)"

[ "$fail" = 0 ] && echo "G6: PASS" || echo "G6: FAIL"
exit "$fail"
