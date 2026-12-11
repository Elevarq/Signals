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
 "assertions":{"real_export_written":true,"mode_0644":true,"consumer_read_ok":true,"no_root_no_0777":true},
 "backends":["bind-022","bind-077","nfs","smb"]}
JSON
expect "full g5 evidence (incl. nfs+smb) accepted" 0 --require-assertions real_export_written,mode_0644,consumer_read_ok --require-backends bind-022,nfs,smb
# nfs/smb backend missing -> reject (the exact thing G5_NFS_SMB_WIRED used to assert)
cat > "${EV}" <<JSON
{"candidate_image_digest":"${DIG}","assertions":{"real_export_written":true,"mode_0644":true,"consumer_read_ok":true,"no_root_no_0777":true},"backends":["bind-022"]}
JSON
expect "missing nfs/smb backend REJECTED" 1 --require-assertions real_export_written --require-backends nfs,smb

# --- structural failures -----------------------------------------------------
EV="${tmp}/absent.json"   # never created
expect "absent evidence file REJECTED" 1 --require-assertions x
EV="${tmp}/garbage.json"; printf 'not json {' > "${EV}"
expect "garbage JSON REJECTED" 1 --require-assertions x

echo "VERIFY-PROVISION-EVIDENCE TEST: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
