#!/usr/bin/env bash
# owner-admin-merge.sh — controlled owner-admin merge of a single-maintainer PR
# (Option B of docs/release/single-maintainer-merge-authorization.md).
#
# The sole code owner is also the PR author + last pusher and cannot satisfy
# require_code_owner_reviews / require_last_push_approval, and enforce_admins is
# true — so even an owner-admin merge needs a TEMPORARY exemption. This script
# does that safely: snapshot protection -> temporarily exempt admins -> merge the
# EXACT accepted HEAD with a MERGE COMMIT (ancestry preserved; no squash/rebase)
# -> ALWAYS restore protection (including on failure/interrupt, via trap) ->
# verify the restore via the API -> emit a complete audit record.
#
# THE OWNER RUNS THIS. It is not run by automation. It must only be run AFTER
# independent source acceptance of the exact HEAD.
#
# Usage:
#   REPO=Elevarq/Signals PR=902 SHA=<exact-accepted-head-sha> \
#   ACCEPTANCE_URL=<reviewer acceptance comment/verdict URL> \
#   AUTH="<owner authorization statement naming SHA, reason, scope>" \
#   bash scripts/release-gates/owner-admin-merge.sh
set -euo pipefail

: "${REPO:?set REPO=owner/name}"
: "${PR:?set PR=<number>}"
: "${SHA:?set SHA=<exact accepted HEAD sha>}"
: "${ACCEPTANCE_URL:?set ACCEPTANCE_URL=<independent source-acceptance verdict URL>}"
: "${AUTH:?set AUTH=<owner authorization statement>}"

ts() { date -u +%Y-%m-%dT%H:%M:%SZ; }
AUDIT="$(mktemp -t owner-admin-merge-audit.XXXXXX).md"
log() { printf '%s\n' "$*" | tee -a "$AUDIT"; }

log "# Owner-admin merge audit — ${REPO} PR #${PR}"
log "- started: $(ts)"
log "- actor: $(gh api user --jq .login)"
log "- target SHA: ${SHA}"
log "- independent acceptance: ${ACCEPTANCE_URL}"
log "- authorization: ${AUTH}"

# 1. Exact accepted HEAD — refuse if the PR HEAD moved.
head_now="$(gh pr view "$PR" --repo "$REPO" --json headRefOid --jq .headRefOid)"
[ "$head_now" = "$SHA" ] || { log "ABORT: PR HEAD ${head_now} != accepted ${SHA}"; exit 1; }
log "- verified: PR HEAD == accepted SHA"

# 2. All mandatory CI satisfied on that exact SHA (every required check green).
#    rollup must be SUCCESS; a SHA-scoped check-run scan would also work.
rollup="$(gh pr view "$PR" --repo "$REPO" --json statusCheckRollup \
  --jq '[.statusCheckRollup[] | select(.__typename=="CheckRun") | .conclusion] | (all(. == "SUCCESS"))' 2>/dev/null || echo false)"
state="$(gh pr view "$PR" --repo "$REPO" --json mergeStateStatus --jq .mergeStateStatus)"
log "- CI rollup all-success: ${rollup}; mergeStateStatus: ${state}"
[ "$rollup" = "true" ] || { log "ABORT: not all required checks are green on ${SHA}"; exit 1; }

# 3. Snapshot the FULL current protection so the restore is exact + auditable.
SNAP="$(mktemp -t main-protection.before.XXXXXX.json)"
gh api "repos/${REPO}/branches/main/protection" > "$SNAP"
log "- protection snapshot: ${SNAP}"
enforce_before="$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1]))["enforce_admins"]["enabled"])' "$SNAP")"
log "- enforce_admins before: ${enforce_before}"

# 4. ALWAYS restore admin enforcement — even on error/interrupt.
restore() {
  local rc=$?
  log "- restore (trap, rc=${rc}): re-enabling enforce_admins @ $(ts)"
  gh api -X POST "repos/${REPO}/branches/main/protection/enforce_admins" >/dev/null 2>&1 || \
    log "  WARNING: enforce_admins POST failed — restore MANUALLY: gh api -X POST repos/${REPO}/branches/main/protection/enforce_admins"
  # 6. Verify the restore via the API.
  local ea
  ea="$(gh api "repos/${REPO}/branches/main/protection" --jq '.enforce_admins.enabled' 2>/dev/null || echo unknown)"
  log "- verified enforce_admins after restore: ${ea}"
  [ "$ea" = "true" ] || log "  CRITICAL: enforce_admins is ${ea}, expected true — RESTORE MANUALLY NOW."
  log "- audit record: ${AUDIT}"
}
trap restore EXIT

# 5. Temporarily exempt admins (the ONLY change), then merge the exact HEAD with a
#    MERGE COMMIT — ancestry preserved, no squash, no rebase.
log "- temporarily disabling enforce_admins @ $(ts)"
gh api -X DELETE "repos/${REPO}/branches/main/protection/enforce_admins" >/dev/null
log "- merging (merge commit, --match-head-commit ${SHA}) @ $(ts)"
gh pr merge "$PR" --repo "$REPO" --merge --match-head-commit "$SHA"
log "- merge succeeded @ $(ts)"
# trap restores + verifies enforce_admins on exit.
