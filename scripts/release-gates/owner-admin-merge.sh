#!/usr/bin/env bash
# owner-admin-merge.sh — controlled owner-admin merge of a single-maintainer PR
# (Option B of docs/release/single-maintainer-merge-authorization.md;
# spec: specifications/owner-admin-merge.md, OAM-R001..R008).
#
# The sole code owner is also the PR author + last pusher and cannot satisfy
# require_code_owner_reviews / require_last_push_approval, and enforce_admins is
# true — so even an owner-admin merge needs a TEMPORARY exemption. This script
# does that safely: verify actor/PR/acceptance/check preconditions (all BEFORE
# any mutation) -> snapshot the FULL protection -> temporarily exempt admins ->
# merge the EXACT accepted HEAD with a MERGE COMMIT (--admin; ancestry
# preserved; no squash/rebase) -> ALWAYS restore (EXIT trap; INT/TERM trapped)
# -> verify the COMPLETE restored configuration byte-for-byte (normalized) ->
# emit a complete audit record.
#
# This is the hardened canonical: the proven standalone owner-merge script that
# executed the Beta4 merges (#973/#977/#978/#980/#985) folded back in, closing
# defects D1-D8 of #918 (D8 from #995). THE OWNER RUNS THIS; never automation,
# and only AFTER independent source acceptance of the exact HEAD.
#
# Usage (do NOT `source` it):
#   REPO=Elevarq/Signals PR=902 SHA=<exact-accepted-head-sha> \
#   ACCEPT_ID=<acceptance artifact id> \
#   ACCEPT_TYPE=comment|review \
#   AUTH="<owner authorization statement naming SHA, reason, scope>" \
#   bash scripts/release-gates/owner-admin-merge.sh
#
# ACCEPT_TYPE=comment (default): ACCEPT_ID is an issue-comment id, read via
#   repos/{REPO}/issues/comments/{id}.
# ACCEPT_TYPE=review: ACCEPT_ID is a PR-review id, read via
#   repos/{REPO}/pulls/{PR}/reviews/{id} (the #994 FINAL ACCEPT was a review).

# OAM-R005 (D5): refuse to run sourced — before set/traps can leak into the
# caller's interactive shell and risk a half-applied protection state.
if (return 0 2>/dev/null); then
  echo "ERROR: run with 'bash scripts/release-gates/owner-admin-merge.sh', do not source it." >&2
  return 1
fi

set -euo pipefail

: "${REPO:?set REPO=owner/name}"
: "${PR:?set PR=<number>}"
: "${SHA:?set SHA=<exact accepted HEAD sha>}"
: "${ACCEPT_ID:?set ACCEPT_ID=<independent acceptance artifact id (comment or review)>}"
: "${AUTH:?set AUTH=<owner authorization statement naming SHA, reason, scope>}"
ACCEPT_TYPE="${ACCEPT_TYPE:-comment}"

die() { echo "ABORT: $*" >&2; exit 1; }
ts()  { date -u +%Y-%m-%dT%H:%M:%SZ; }

WORK="$(mktemp -d)" || die "cannot create work dir"
AUDIT="${WORK}/merge-audit.md"
SNAP="${WORK}/main-protection.before.json"
AFTER="${WORK}/main-protection.after.json"
AUDIT_SAVE="${HOME}/owner-admin-merge-audit-pr${PR}-$(printf '%.7s' "${SHA}").md"
log() { printf '%s\n' "$*" | tee -a "${AUDIT}"; }

# INV-OAM-03: the audit record is saved on EVERY exit path, including aborts
# before the protection-restore trap replaces this one.
save_audit() { cp "${AUDIT}" "${AUDIT_SAVE}" 2>/dev/null || true; }
trap save_audit EXIT

log "# Owner-admin merge audit — ${REPO} PR #${PR}"
log "- target HEAD: ${SHA}"
log "- started: $(ts)"
log "- authorization: ${AUTH}"

command -v gh      >/dev/null || die "gh not found on PATH"
command -v python3 >/dev/null || die "python3 not found on PATH"
log "- actor: $(gh api user --jq .login 2>/dev/null || echo UNKNOWN)"

# OAM-R006 (D6): the actor must be able to complete an admin override BEFORE
# anything is touched — never fail mid-flight in an exposed state.
[ "$(gh api "repos/${REPO}" --jq '.permissions.admin' 2>/dev/null || echo false)" = "true" ] \
  || die "the authenticated account is not a repo admin (admin override requires it)"

# OAM-R007 (D7): PR state / base / exact accepted HEAD.
state="$(gh pr view "${PR}" --repo "${REPO}" --json state --jq .state)"
[ "${state}" = "OPEN" ] || die "PR #${PR} state is ${state} (want OPEN)"
base="$(gh pr view "${PR}" --repo "${REPO}" --json baseRefName --jq .baseRefName)"
[ "${base}" = "main" ] || die "PR #${PR} base is ${base} (want main)"
head_now="$(gh pr view "${PR}" --repo "${REPO}" --json headRefOid --jq .headRefOid)"
[ "${head_now}" = "${SHA}" ] || die "PR HEAD ${head_now} != accepted ${SHA}"
log "- verified: PR OPEN, base main, HEAD == accepted ${SHA}"

# OAM-R008 (D8): the acceptance artifact is an issue comment OR a PR review;
# both must reference the exact SHA and record an ACCEPT.
case "${ACCEPT_TYPE}" in
  comment) acc="$(gh api "repos/${REPO}/issues/comments/${ACCEPT_ID}" --jq '.body' 2>/dev/null || echo '')" ;;
  review)  acc="$(gh api "repos/${REPO}/pulls/${PR}/reviews/${ACCEPT_ID}" --jq '.body' 2>/dev/null || echo '')" ;;
  *) die "ACCEPT_TYPE must be 'comment' or 'review' (got '${ACCEPT_TYPE}')" ;;
esac
printf '%s' "${acc}" | grep -q "${SHA}" || die "acceptance ${ACCEPT_TYPE} ${ACCEPT_ID} does not reference ${SHA}"
printf '%s' "${acc}" | grep -qiE 'ACCEPT' || die "acceptance ${ACCEPT_TYPE} ${ACCEPT_ID} does not record an ACCEPT"
log "- verified: independent acceptance ${ACCEPT_TYPE} ${ACCEPT_ID} ACCEPTs ${SHA}"

# OAM-R002 (D2) snapshot + OAM-R007 starting-state check.
gh api "repos/${REPO}/branches/main/protection" > "${SNAP}" || die "cannot read branch protection"
python3 -c 'import json,sys;json.load(open(sys.argv[1]))' "${SNAP}" || die "protection snapshot is not valid JSON"
ea_before="$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1]))["enforce_admins"]["enabled"])' "${SNAP}")"
[ "${ea_before}" = "True" ] || die "enforce_admins is ${ea_before}, expected True — refusing to proceed from an unexpected state"
log "- captured original protection (${SNAP}); enforce_admins before: ${ea_before}"

# OAM-R002 (D2) + OAM-R004 (D4): ALWAYS restore, verify the COMPLETE restored
# configuration (normalized; volatile url/contexts_url stripped), and save the
# audit — on success, failure, and interrupt alike.
restore() {
  local rc=$?
  log "- restore (rc=${rc}) @ $(ts): re-enabling enforce_admins"
  if ! gh api -X POST "repos/${REPO}/branches/main/protection/enforce_admins" >/dev/null 2>&1; then
    log "  WARNING: enforce_admins POST failed — restore MANUALLY: gh api -X POST repos/${REPO}/branches/main/protection/enforce_admins"
  fi
  if ! gh api "repos/${REPO}/branches/main/protection" > "${AFTER}" 2>/dev/null; then
    log "  WARNING: could not re-read protection to verify"
  else
    if python3 - "${SNAP}" "${AFTER}" <<'PY'
import json, sys
def norm(path):
    d = json.load(open(path))
    def strip(o):
        if isinstance(o, dict):
            for k in ("url", "contexts_url"): o.pop(k, None)
            for v in o.values(): strip(v)
        elif isinstance(o, list):
            for v in o: strip(v)
    strip(d)
    return json.dumps(d, sort_keys=True)
sys.exit(0 if norm(sys.argv[1]) == norm(sys.argv[2]) else 1)
PY
    then
      log "- VERIFIED: restored protection matches the original configuration exactly"
    else
      log "  CRITICAL: restored protection DIFFERS from the original — diff ${SNAP} vs ${AFTER} and restore MANUALLY NOW"
    fi
  fi
  save_audit && log "- audit saved: ${AUDIT_SAVE}"
  log "- work dir (snapshots): ${WORK}"
}
trap restore EXIT
trap 'echo "INT received — aborting; protection will be restored by the EXIT trap" >&2; exit 130' INT
trap 'echo "TERM received — aborting; protection will be restored by the EXIT trap" >&2; exit 143' TERM

# OAM-R003 (D3): every REQUIRED context from the captured protection must be
# PRESENT in the HEAD rollup AND SUCCESS — a required check that never reported
# is an abort, not a pass; an empty required set fails closed.
ROLLUP_FILE="${WORK}/statusCheckRollup.json"
gh pr view "${PR}" --repo "${REPO}" --json statusCheckRollup > "${ROLLUP_FILE}" || die "cannot read status checks"
python3 - "${SNAP}" "${ROLLUP_FILE}" <<'PY' || die "required status checks not all present+SUCCESS — refusing override"
import json, sys
snap = json.load(open(sys.argv[1]))
required = (snap.get("required_status_checks") or {}).get("contexts") or []
rollup = (json.load(open(sys.argv[2])) or {}).get("statusCheckRollup") or []
status = {}
for c in rollup:
    name = c.get("name") or c.get("context")
    st = (c.get("conclusion") or c.get("state") or "").upper()
    if name:
        status[name] = st
if not required:
    print("no required status checks in captured protection", file=sys.stderr); sys.exit(1)
missing = [r for r in required if r not in status]
if missing:
    print("required checks MISSING from HEAD: %s" % missing, file=sys.stderr); sys.exit(1)
notok = {r: status[r] for r in required if status[r] != "SUCCESS"}
if notok:
    print("required checks not SUCCESS: %s" % notok, file=sys.stderr); sys.exit(1)
print("all %d required checks present + SUCCESS: %s" % (len(required), ", ".join(required)))
PY
log "- verified: every required check from the captured protection is present + SUCCESS @ $(ts) (immediately before override)"

# INV-OAM-01: enforce_admins is the ONLY setting mutated.
log "- temporarily disabling enforce_admins @ $(ts)"
gh api -X DELETE "repos/${REPO}/branches/main/protection/enforce_admins" >/dev/null
# OAM-R001 (D1): merge commit, --admin, bound to the exact accepted HEAD.
log "- merging (merge commit, --admin, --match-head-commit ${SHA}) @ $(ts)"
gh pr merge "${PR}" --repo "${REPO}" --merge --admin --match-head-commit "${SHA}"
log "- MERGE SUCCEEDED @ $(ts)"
# trap restores + verifies the complete protection configuration on exit.
