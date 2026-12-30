#!/usr/bin/env bash
# verify-provision-evidence-test.sh — behavioural regression for the #944
# evidence verifier that REPLACES the bare *_WIRED flags. Invokes the ACTUAL
# verify-provision-evidence.py (shared code path, #931 req 4) against good and
# adversarial fixtures: a wrong-digest, false-assertion, missing-assertion,
# missing-backend, absent-file, and garbage-JSON evidence must each be REJECTED
# (fail closed); only genuine full evidence is accepted.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
V="${here}/verify-provision-evidence.py"
DIG="ghcr.io/elevarq/signals@sha256:5172fb82ce5aa2fbfd9a8787a91c9993442a357a823db3e08a215cc1125bc50c"
OTHER="ghcr.io/elevarq/signals@sha256:deadbeef00000000000000000000000000000000000000000000000000000000"
tmp="$(mktemp -d)"; trap 'rm -rf "${tmp}"' EXIT
pass=0; fail=0
ok()  { echo "  OK  $1"; pass=$((pass + 1)); }
bad() { echo "  FAIL $1"; fail=$((fail + 1)); }

# expect_rc DESC WANT_RC  (reads the evidence path from $EV, extra args from $@)
run() { python3 "${V}" --expect-digest "${DIG}" --evidence "${EV}" "$@" >/dev/null 2>&1; echo $?; }
expect() {
  local desc="$1" want="$2"; shift 2
  local got; got="$(run "$@")"
  if [ "${got}" = "${want}" ]; then ok "${desc} (rc=${got})"; else bad "${desc} (want rc=${want} got ${got})"; fi
}

# --- G4-K8s shaped evidence --------------------------------------------------
EV="${tmp}/g4-k8s.json"
cat > "${EV}" <<JSON
{"gate":"G4.k8s","candidate_image_digest":"${DIG}",
 "assertions":{"zero_target_ready":true,"unreachable_target_ready":true,"deployment_image_is_candidate":true}}
JSON
expect "full g4-k8s evidence accepted" 0 --require-assertions zero_target_ready,unreachable_target_ready,deployment_image_is_candidate

# wrong candidate digest -> reject
cat > "${EV}" <<JSON
{"candidate_image_digest":"${OTHER}","assertions":{"zero_target_ready":true,"unreachable_target_ready":true,"deployment_image_is_candidate":true}}
JSON
expect "wrong-digest evidence REJECTED" 1 --require-assertions zero_target_ready

# a required assertion false -> reject
cat > "${EV}" <<JSON
{"candidate_image_digest":"${DIG}","assertions":{"zero_target_ready":true,"unreachable_target_ready":false,"deployment_image_is_candidate":true}}
JSON
expect "false-assertion evidence REJECTED" 1 --require-assertions zero_target_ready,unreachable_target_ready

# a required assertion missing -> reject (no defaulting to pass)
cat > "${EV}" <<JSON
{"candidate_image_digest":"${DIG}","assertions":{"zero_target_ready":true}}
JSON
expect "missing-assertion evidence REJECTED" 1 --require-assertions zero_target_ready,unreachable_target_ready

# --- G4-JKL shaped evidence (targets) ----------------------------------------
EV="${tmp}/g4-jkl.json"
cat > "${EV}" <<JSON
{"candidate_image_digest":"${DIG}",
 "assertions":{"external_admin_ok":true,"per_target_engine_identity_ok":true,"cross_uid_read_ok":true,"restart_persistence_ok":true,"snapshot_freshness_ok":true,"partial_failure_isolation_ok":true},
 "targets":["pg-primary","pg-reporting","mysql-orders"]}
JSON
expect "full g4-jkl evidence accepted" 0 --require-assertions external_admin_ok,snapshot_freshness_ok,partial_failure_isolation_ok --require-targets pg-primary,pg-reporting,mysql-orders
# a required target absent -> reject
cat > "${EV}" <<JSON
{"candidate_image_digest":"${DIG}","assertions":{"snapshot_freshness_ok":true},"targets":["pg-primary"]}
JSON
expect "missing-target evidence REJECTED" 1 --require-assertions snapshot_freshness_ok --require-targets pg-primary,mysql-orders

# --- G5 storage shaped evidence (backends) -----------------------------------
EV="${tmp}/g5.json"
cat > "${EV}" <<JSON
{"candidate_image_digest":"${DIG}",
 "assertions":{"real_export_written":true,"mode_0640":true,"consumer_read_ok":true,"no_root_no_0777":true},
 "backends":["bind-022","bind-077","nfs","smb"]}
JSON
expect "old four-backend G5 evidence rejected" 1 --storage --require-assertions real_export_written,mode_0640,consumer_read_ok --require-backends bind-022,nfs,smb
# nfs/smb backend missing -> reject (the exact thing G5_NFS_SMB_WIRED used to assert)
cat > "${EV}" <<JSON
{"candidate_image_digest":"${DIG}","assertions":{"real_export_written":true,"mode_0640":true,"consumer_read_ok":true,"no_root_no_0777":true},"backends":["bind-022"]}
JSON
expect "missing nfs/smb backend REJECTED" 1 --storage --require-assertions real_export_written --require-backends nfs,smb

# The former reviewer counted a /data boot failure as an exchange denial.
# Drive the real control with deterministic Docker responses on every OS.
mkdir "$tmp/bin"
cat >"$tmp/bin/docker" <<'SH'
#!/usr/bin/env bash
if [[ $1 == info ]]; then echo Linux; exit; fi
echo "$RESPONSE"
exit "$STATUS"
SH
cat >"$tmp/bin/timeout" <<'SH'
#!/usr/bin/env bash
shift 3
exec "$@"
SH
chmod +x "$tmp/bin/"*
negative() {
  local rc=0
  PATH="$tmp/bin:$PATH" IMAGE="$DIG" RESPONSE="$2" STATUS="$3" bash "$here/g2_shared_storage_write.sh" >/dev/null 2>&1 || rc=$?
  if [[ $rc == "$1" ]]; then ok "negative control $2 exit $3"; else bad "unexpected negative control exit $rc"; fi
}
message="export_dest directory /inbox is not writable"
negative 0 "$message" 1
negative 1 "$message" 0
negative 1 "$message" 124
negative 1 "data directory /data is not writable" 1
negative 1 "export_dest directory /elsewhere is not writable" 1

# --- structural failures -----------------------------------------------------
EV="${tmp}/absent.json"   # never created
expect "absent evidence file REJECTED" 1 --require-assertions x
EV="${tmp}/garbage.json"; printf 'not json {' > "${EV}"
expect "garbage JSON REJECTED" 1 --require-assertions x

# --- wiring guard: the retired *_WIRED claim flags must not silently return, and
# the reviewer entrypoints must VERIFY evidence (the #944 structural regression) --
root="$(cd "${here}/../../.." && pwd)"
grep_code() { grep -vE '^\s*#' "$1" 2>/dev/null; }   # executable lines only (ignore doc comments)
assert_has()   { if grep_code "$1" | grep -q "$2"; then ok "$3"; else bad "$3"; fi; }
assert_absent(){ if grep_code "$1" | grep -q "$2"; then bad "$3"; else ok "$3"; fi; }

g4="${here}/g4_reviewer_entrypoint.sh"; g5="${here}/g5_reviewer_entrypoint.sh"
assert_has    "${g4}" "verify-provision-evidence.py" "g4 entrypoint VERIFIES provisioning evidence"
assert_absent "${g4}" "G4_K8S_WIRED"  "g4 entrypoint no longer trusts the retired G4_K8S_WIRED flag"
assert_absent "${g4}" "G4_JKL_WIRED"  "g4 entrypoint no longer trusts the retired G4_JKL_WIRED flag"
assert_has    "${g5}" "verify-provision-evidence.py" "g5 entrypoint VERIFIES provisioning evidence"
assert_absent "${g5}" "G5_NFS_SMB_WIRED" "g5 entrypoint no longer trusts the retired G5_NFS_SMB_WIRED flag"
for ps in provision-k8s provision-jkl provision-storage; do
  assert_has "${here}/../ci-infra/${ps}.sh" "emit-provision-evidence.py" "${ps}.sh emits digest-bound evidence"
done
# no workflow may re-introduce a *_WIRED echo as the gate's authorization
for wf in qualify-candidate release-staged; do
  assert_absent "${root}/.github/workflows/${wf}.yml" "_WIRED=1" "${wf}.yml does not set a retired *_WIRED claim flag"
done
assert_has "${root}/.github/workflows/qualify-candidate.yml" "require-contract-version" "qualify aggregate enforces the contract version (#941)"

echo "VERIFY-PROVISION-EVIDENCE TEST: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
