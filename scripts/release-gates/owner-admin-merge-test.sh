#!/usr/bin/env bash
#
# owner-admin-merge-test.sh — regression selftest for the hardened canonical
# owner-admin merge procedure (OAM-R001..R008; Elevarq/Signals#918, D8 from
# #995; acceptance AC-OAM-01..12).
#
# Drives the REAL scripts/release-gates/owner-admin-merge.sh against a stub
# `gh` on PATH, so every defect class is proven fail-closed without touching a
# live repository. Assertions are observable behavior only: recorded gh calls,
# exit codes, and audit/log content.

set -uo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SCRIPT="${HERE}/owner-admin-merge.sh"

fail=0
ok()  { printf 'ok  %s\n' "$*"; }
bad() { printf 'BAD %s\n' "$*"; fail=1; }

TMP="$(mktemp -d)"
trap 'rm -rf "${TMP}"' EXIT
CALLS="${TMP}/gh-calls.log"
CFG="${TMP}/cfg"          # per-case stub behavior knobs
mkdir -p "${TMP}/bin" "${CFG}"

GOOD_SHA="1111111111111111111111111111111111111111"

# ---------------------------------------------------------------------------
# Stub gh: records every invocation; answers from ${CFG}/* knobs.
cat > "${TMP}/bin/gh" <<'STUB'
#!/usr/bin/env bash
CFG="${OAM_TEST_CFG:?}"
printf '%s\n' "$*" >> "${OAM_TEST_CALLS:?}"
k() { cat "${CFG}/$1" 2>/dev/null; }
args="$*"
case "${args}" in
  "api user --jq .login") echo "owner-stub"; exit 0 ;;
  "api repos/Elevarq/Signals --jq .permissions.admin") k admin; exit 0 ;;
  *"--json state --jq .state"*) k pr_state; exit 0 ;;
  *"--json baseRefName --jq .baseRefName"*) k pr_base; exit 0 ;;
  *"--json headRefOid --jq .headRefOid"*) k pr_head; exit 0 ;;
  *"issues/comments/"*) k accept_body; exit 0 ;;
  *"pulls/42/reviews/"*) k accept_body; exit 0 ;;
  *"--json statusCheckRollup"*) k rollup; exit 0 ;;
  "api -X DELETE repos/Elevarq/Signals/branches/main/protection/enforce_admins")
    if [ -x "${CFG}/on_delete" ]; then "${CFG}/on_delete"; fi
    exit 0 ;;
  "api -X POST repos/Elevarq/Signals/branches/main/protection/enforce_admins") exit 0 ;;
  "api repos/Elevarq/Signals/branches/main/protection")
    # First read = snapshot; after a restore POST, serve the post-restore view.
    if grep -q "api -X POST repos/Elevarq/Signals/branches/main/protection/enforce_admins" "${OAM_TEST_CALLS}"; then
      k protection_after
    else
      k protection_before
    fi
    exit 0 ;;
  "pr merge 42 --repo Elevarq/Signals --merge --admin --match-head-commit"*)
    if [ -x "${CFG}/on_merge" ]; then "${CFG}/on_merge"; fi
    exit 0 ;;
  "pr merge 42"*)
    # Any merge invocation NOT carrying the full hardened argv is a defect.
    echo "stub: merge invoked without --admin/--match-head-commit: ${args}" >&2
    exit 97 ;;
  *) echo "stub gh: unmatched: ${args}" >&2; exit 98 ;;
esac
STUB
chmod +x "${TMP}/bin/gh"

PROTECTION='{"url":"u","enforce_admins":{"url":"u2","enabled":true},"required_status_checks":{"url":"u3","contexts_url":"u4","strict":true,"contexts":["test","ci-gate"]},"allow_force_pushes":{"enabled":false}}'
ROLLUP_OK='{"statusCheckRollup":[{"name":"test","conclusion":"SUCCESS"},{"name":"ci-gate","conclusion":"SUCCESS"},{"name":"extra","conclusion":"FAILURE"}]}'

reset_case() {
  : > "${CALLS}"
  rm -f "${CFG}"/*
  printf 'true' > "${CFG}/admin"
  printf 'OPEN' > "${CFG}/pr_state"
  printf 'main' > "${CFG}/pr_base"
  printf '%s' "${GOOD_SHA}" > "${CFG}/pr_head"
  printf 'Reviewed %s in full. Verdict: ACCEPT.' "${GOOD_SHA}" > "${CFG}/accept_body"
  printf '%s' "${PROTECTION}" > "${CFG}/protection_before"
  printf '%s' "${PROTECTION}" > "${CFG}/protection_after"
  printf '%s' "${ROLLUP_OK}" > "${CFG}/rollup"
}

run_script() {  # extra env assignments as args; returns script rc; output in ${TMP}/out
  env PATH="${TMP}/bin:${PATH}" OAM_TEST_CFG="${CFG}" OAM_TEST_CALLS="${CALLS}" \
      HOME="${TMP}" \
      REPO=Elevarq/Signals PR=42 SHA="${GOOD_SHA}" ACCEPT_ID=777 \
      AUTH="owner authorization: ${GOOD_SHA}, single-maintainer, this merge only" \
      "$@" bash "${SCRIPT}" > "${TMP}/out" 2>&1
}
deletes() { grep -c -- "-X DELETE repos/Elevarq/Signals/branches/main/protection/enforce_admins" "${CALLS}" || true; }
posts()   { grep -c -- "-X POST repos/Elevarq/Signals/branches/main/protection/enforce_admins" "${CALLS}" || true; }
merges()  { grep -c -- "^pr merge 42 --repo Elevarq/Signals --merge --admin --match-head-commit ${GOOD_SHA}" "${CALLS}" || true; }

# --- AC-OAM-01: happy path, comment acceptance (D1/D2 wiring) ----------------
reset_case
if run_script; then
  [ "$(merges)" = "1" ] && ok "AC-OAM-01: merge ran with --merge --admin --match-head-commit (D1)" \
    || bad "AC-OAM-01: hardened merge argv not recorded; calls: $(cat "${CALLS}")"
  [ "$(deletes)" = "1" ] && [ "$(posts)" = "1" ] && ok "AC-OAM-01: exactly one exemption + one restore" \
    || bad "AC-OAM-01: deletes=$(deletes) posts=$(posts)"
  grep -q "issues/comments/777" "${CALLS}" && ok "AC-OAM-01: comment acceptance artifact read" \
    || bad "AC-OAM-01: comment artifact endpoint not called"
  grep -qi "restored protection matches" "${TMP}/out" && ok "AC-OAM-01: full-config restore verified (D2)" \
    || bad "AC-OAM-01: no full-config restore verification in output"
  audit="$(ls "${TMP}"/owner-admin-merge-audit-pr42-* 2>/dev/null | head -1)"
  [ -n "${audit}" ] && [ -s "${audit}" ] && ok "AC-OAM-01: audit record saved non-empty under \$HOME (INV-OAM-03)" \
    || bad "AC-OAM-01: no audit record under \$HOME"
else
  bad "AC-OAM-01: happy path failed rc=$?: $(tail -3 "${TMP}/out")"
fi

# --- AC-OAM-02: D8 review acceptance artifact --------------------------------
reset_case
if run_script ACCEPT_TYPE=review; then
  grep -q "pulls/42/reviews/777" "${CALLS}" && ok "AC-OAM-02: review acceptance artifact read (D8)" \
    || bad "AC-OAM-02: pulls/42/reviews/777 not called; calls: $(grep api "${CALLS}" | head -4)"
  [ "$(merges)" = "1" ] && ok "AC-OAM-02: merge proceeded" || bad "AC-OAM-02: merge did not run"
else
  bad "AC-OAM-02: review-acceptance happy path failed: $(tail -3 "${TMP}/out")"
fi

# --- AC-OAM-03: D6 non-admin aborts before any mutation ----------------------
reset_case; printf 'false' > "${CFG}/admin"
rm -f "${TMP}"/owner-admin-merge-audit-pr42-*
if run_script; then bad "AC-OAM-03: non-admin actor must abort"; else
  [ "$(deletes)" = "0" ] && ok "AC-OAM-03: non-admin abort, protection untouched (D6)" \
    || bad "AC-OAM-03: protection was mutated by a non-admin run"
  audit="$(ls "${TMP}"/owner-admin-merge-audit-pr42-* 2>/dev/null | head -1)"
  [ -n "${audit}" ] && [ -s "${audit}" ] && ok "AC-OAM-03: audit record saved on abort too (INV-OAM-03)" \
    || bad "AC-OAM-03: aborted run left no audit record"
fi

# --- AC-OAM-04/05/06: D7 PR preconditions ------------------------------------
for case_spec in "closed-pr:pr_state:MERGED" "wrong-base:pr_base:develop" "head-moved:pr_head:2222222222222222222222222222222222222222"; do
  name="${case_spec%%:*}"; rest="${case_spec#*:}"; knob="${rest%%:*}"; val="${rest#*:}"
  reset_case; printf '%s' "${val}" > "${CFG}/${knob}"
  if run_script; then bad "AC-OAM-0x ${name}: must abort"; else
    [ "$(deletes)" = "0" ] && ok "${name}: abort with protection untouched (D7)" \
      || bad "${name}: protection mutated on a failed precondition"
  fi
done

# --- AC-OAM-07: acceptance body must bind SHA + ACCEPT -----------------------
reset_case; printf 'Verdict: ACCEPT, but of some other change.' > "${CFG}/accept_body"
if run_script; then bad "accept-no-sha: must abort"; else
  [ "$(deletes)" = "0" ] && ok "accept-no-sha: abort, protection untouched (D7)" || bad "accept-no-sha: protection mutated"
fi
reset_case; printf 'I looked at %s. Needs work.' "${GOOD_SHA}" > "${CFG}/accept_body"
if run_script; then bad "accept-no-verdict: must abort"; else
  [ "$(deletes)" = "0" ] && ok "accept-no-verdict: abort, protection untouched (D7)" || bad "accept-no-verdict: protection mutated"
fi

# --- AC-OAM-08: D3 required context missing / not SUCCESS --------------------
reset_case; printf '{"statusCheckRollup":[{"name":"test","conclusion":"SUCCESS"}]}' > "${CFG}/rollup"
if run_script; then bad "required-missing: must abort (ci-gate never reported)"; else
  [ "$(deletes)" = "0" ] && ok "required-missing: unreported required context aborts before exemption (D3)" \
    || bad "required-missing: exemption opened despite a missing required context"
fi
reset_case; printf '{"statusCheckRollup":[{"name":"test","conclusion":"SUCCESS"},{"name":"ci-gate","conclusion":"FAILURE"}]}' > "${CFG}/rollup"
if run_script; then bad "required-failed: must abort"; else
  [ "$(deletes)" = "0" ] && ok "required-failed: non-SUCCESS required context aborts before exemption (D3)" \
    || bad "required-failed: exemption opened despite a failed required context"
fi

# --- AC-OAM-09: D2 restored config drift -> CRITICAL -------------------------
reset_case
printf '%s' "${PROTECTION/\"strict\":true/\"strict\":false}" > "${CFG}/protection_after"
run_script || true
grep -q "CRITICAL" "${TMP}/out" && ok "restore-drift: post-restore mismatch logged CRITICAL (D2)" \
  || bad "restore-drift: silent on a drifted restored configuration"

# --- AC-OAM-10: D4 TERM during the exempt window restores exactly once -------
reset_case
printf '#!/usr/bin/env bash\nsleep 30\n' > "${CFG}/on_merge"; chmod +x "${CFG}/on_merge"
env PATH="${TMP}/bin:${PATH}" OAM_TEST_CFG="${CFG}" OAM_TEST_CALLS="${CALLS}" HOME="${TMP}" \
    REPO=Elevarq/Signals PR=42 SHA="${GOOD_SHA}" ACCEPT_ID=777 AUTH="auth ${GOOD_SHA}" \
    bash "${SCRIPT}" > "${TMP}/out" 2>&1 &
pid=$!
for _ in $(seq 1 50); do [ "$(deletes)" = "1" ] && break; sleep 0.2; done
kill -TERM "${pid}" 2>/dev/null
wait "${pid}"; rc=$?
[ "${rc}" = "143" ] && ok "term-restores: exits 143 on TERM (D4)" || bad "term-restores: rc=${rc}, want 143"
for _ in $(seq 1 50); do [ "$(posts)" = "1" ] && break; sleep 0.2; done
[ "$(posts)" = "1" ] && ok "term-restores: enforce_admins restored exactly once after TERM (D4)" \
  || bad "term-restores: posts=$(posts) after TERM, want exactly 1"

# --- AC-OAM-11: D5 source-guard ----------------------------------------------
reset_case
src_out="$(env PATH="${TMP}/bin:${PATH}" OAM_TEST_CFG="${CFG}" OAM_TEST_CALLS="${CALLS}" HOME="${TMP}" \
  bash -c ". '${SCRIPT}'" 2>&1)"; src_rc=$?
[ "${src_rc}" -ne 0 ] && ok "source-guard: sourcing refused rc=${src_rc} (D5)" || bad "source-guard: sourcing did not refuse"
grep -qi "do not source" <<< "${src_out}" && ok "source-guard: refusal names the misuse" \
  || bad "source-guard: no refusal message; got: ${src_out}"
[ ! -s "${CALLS}" ] && ok "source-guard: no gh calls when sourced" || bad "source-guard: gh was called from a sourced run"

# --- AC-OAM-13: D7 unexpected starting state (enforce_admins already off) ----
reset_case
printf '%s' "${PROTECTION/\"enabled\":true/\"enabled\":false}" > "${CFG}/protection_before"
if run_script; then bad "enforce-already-off: must abort"; else
  [ "$(deletes)" = "0" ] && ok "enforce-already-off: unexpected starting state aborts, protection untouched (D7)" \
    || bad "enforce-already-off: protection mutated from an unexpected starting state"
fi

# --- AC-OAM-14: D3 empty required-contexts set fails closed ------------------
reset_case
printf '%s' "${PROTECTION/\[\"test\",\"ci-gate\"\]/[]}" > "${CFG}/protection_before"
if run_script; then bad "required-empty: must abort (empty required set is never a pass)"; else
  [ "$(deletes)" = "0" ] && ok "required-empty: empty required-contexts set aborts before exemption (D3)" \
    || bad "required-empty: exemption opened on an empty required set"
fi

# --- AC-OAM-15: D2 normalization tolerates volatile URL churn ----------------
reset_case
churned="${PROTECTION//\"url\":\"u\"/\"url\":\"u-changed\"}"
churned="${churned//\"contexts_url\":\"u4\"/\"contexts_url\":\"u4-changed\"}"
printf '%s' "${churned}" > "${CFG}/protection_after"
if run_script; then
  grep -q "CRITICAL" "${TMP}/out" && bad "restore-url-churn: false CRITICAL on volatile url churn" \
    || ok "restore-url-churn: url/contexts_url churn tolerated, no CRITICAL (D2 normalization)"
  grep -qi "restored protection matches" "${TMP}/out" && ok "restore-url-churn: restore still verified equal" \
    || bad "restore-url-churn: restore not verified equal under url churn"
else
  bad "restore-url-churn: happy path with url churn failed: $(tail -3 "${TMP}/out")"
fi

# --- AC-OAM-12: D8 unknown ACCEPT_TYPE ---------------------------------------
reset_case
if run_script ACCEPT_TYPE=signedletter; then bad "bad-accept-type: must abort"; else
  [ "$(deletes)" = "0" ] && ok "bad-accept-type: unknown ACCEPT_TYPE aborts, protection untouched (D8)" \
    || bad "bad-accept-type: protection mutated"
fi

if [ "${fail}" -ne 0 ]; then
  echo "FAIL: owner-admin-merge-test"
  exit 1
fi
echo "PASS: owner-admin-merge-test (OAM-R001..R008 / #918)"
