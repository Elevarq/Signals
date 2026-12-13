#!/usr/bin/env bash
# g3-fixture-id-binding-test.sh — BEHAVIORAL regression (#1000) that the single-node
# ClickHouse signed binding carries fixture_id="single-node".
#
# This does NOT substitute a structural assertion (that is the verification approach
# that let the #998 defect through). It exercises the ACTUAL producer->binding-signing
# path: it sources g3-produce-evidence.sh and runs the REAL `produce_leg` with only the
# docker/collect I/O stubbed (docker, admin_sql, verify_least_priv, fixture_digest,
# run_candidate_collect, verify_manifest) — the env-wiring, the REAL `place_leg_evidence`,
# and the REAL `g3-sign-binding.py` run unchanged, with a THROWAWAY qualification key
# (no live ClickHouse, no real signing secret). It then inspects the signed binding and
# verifies it with the REAL `g3-verify.py`.
#
# Proof obligations (owner #1000):
#   - reproduce the defect behaviorally (producer with the pre-fix wiring -> fixture_id
#     empty -> g3-verify REJECT);
#   - corrected producer -> fixture_id="single-node" -> g3-verify PASS, signature valid;
#   - replicated ClickHouse binding remains correct (fixture_id=replicated-keeper-ch1-ch2);
#   - same regression FAILS on the pre-fix implementation and PASSES on the corrected one.
#
# Run as the mandatory CI job `g3-fixture-id-binding-selftest`. Fail-loud.
set -uo pipefail
# The docker/admin_sql/etc. overrides below are invoked INDIRECTLY by the sourced
# produce_leg, so shellcheck's "never invoked" check does not apply.
# shellcheck disable=SC2329
here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "${here}/../../.." && pwd)"
PRODUCER="${here}/g3-produce-evidence.sh"
VERIFY="${root}/scripts/release-gates/reviewer/g3-verify.py"
EXP="${root}/scripts/release-gates/reviewer/g3-expected.json"
DIGEST="ghcr.io/elevarq/signals@sha256:$(printf 'a%.0s' $(seq 1 64))"
pass=0; fail=0
ok()  { echo "  OK  $1"; pass=$((pass + 1)); }
bad() { echo "  FAIL $1"; fail=$((fail + 1)); }
command -v python3 >/dev/null || { echo "python3 required"; exit 1; }
ROOTTMP="$(mktemp -d)"; trap 'rm -rf "${ROOTTMP}"' EXIT

# Throwaway SIGNALS (snapshot) + QUAL (binding) Ed25519 keys.
keys="$(python3 - "${ROOTTMP}" <<'PY'
import sys,os
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
for n in ("signals","qual"):
    k=Ed25519PrivateKey.generate()
    open(os.path.join(sys.argv[1],n+".seed"),"w").write(k.private_bytes_raw().hex())
    print(k.public_key().public_bytes_raw().hex())
PY
)"
SIG_PUB="$(echo "${keys}" | sed -n 1p)"; QUAL_PUB="$(echo "${keys}" | sed -n 2p)"
QUAL_SEED="$(cat "${ROOTTMP}/qual.seed")"; SIG_SEED="$(cat "${ROOTTMP}/signals.seed")"

# Build a controlled, test-SIGNALS-signed ClickHouse snapshot into <dir>/export.
# $1=export-parent  $2=engine  $3=server_version  $4=python-list-of-collector-rows
build_snapshot() {
  local d="$1/export"; mkdir -p "${d}"
  printf 'runs\n' > "${d}/query_runs.ndjson"
  printf '%s' "{\"engine\":\"$2\",\"server_version\":\"$3\",\"snapshot_count\":1}" > "${d}/metadata.json"
  printf '%s' "$4" > "${d}/collector_status.json"
  SIG_SEED="${SIG_SEED}" SIG_PUB="${SIG_PUB}" python3 - "${d}" <<'PY'
import os,sys,json,hashlib
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
d=sys.argv[1]
files={n:hashlib.sha256(open(os.path.join(d,n),"rb").read()).hexdigest()
       for n in ("query_runs.ndjson","metadata.json","collector_status.json")}
man={"manifest_version":3,"signals_version":"2.0.0-beta.4","generated_at":"2026-12-13T00:00:00Z",
     "algorithm":"sha256","signature_alg":"ed25519","public_key":os.environ["SIG_PUB"],"files":files}
mb=json.dumps(man,indent=2,sort_keys=True).encode(); open(os.path.join(d,"manifest.json"),"wb").write(mb)
sk=Ed25519PrivateKey.from_private_bytes(bytes.fromhex(os.environ["SIG_SEED"]))
open(os.path.join(d,"manifest.json.sig"),"w").write(sk.sign(mb).hex())
PY
}

ch_rows() {  # $1..=collector names -> JSON array of {collector,status:success}
  python3 -c 'import json,sys;json.dump([{"collector":c,"status":"success"} for c in sys.argv[1:]],sys.stdout)' "$@"
}
CH_SINGLE_MAND=(clickhouse_asynchronous_metrics_v1 clickhouse_databases_v1 clickhouse_events_v1 clickhouse_identity_v1 clickhouse_merges_v1 clickhouse_metrics_v1 clickhouse_mutations_v1 clickhouse_parts_v1 clickhouse_query_log_v1 clickhouse_settings_v1 clickhouse_tables_v1)
CH_REPL_MAND=(clickhouse_asynchronous_metrics_v1 clickhouse_clusters_v1 clickhouse_databases_v1 clickhouse_events_v1 clickhouse_identity_v1 clickhouse_merges_v1 clickhouse_metrics_v1 clickhouse_mutations_v1 clickhouse_parts_v1 clickhouse_query_log_v1 clickhouse_replicas_v1 clickhouse_settings_v1 clickhouse_tables_v1)

# Drive the REAL produce_leg of a given producer script for the single-node ClickHouse
# leg, with docker/collect stubbed and the binding signer REAL. Echoes the leg dir.
drive_single_node() {
  local producer="$1" evdir; evdir="$(mktemp -d)"
  local snapsrc; snapsrc="$(mktemp -d)"
  build_snapshot "${snapsrc}" clickhouse 24.8.14.39 "$(ch_rows "${CH_SINGLE_MAND[@]}")"
  (
    # shellcheck disable=SC1090
    source "${producer}"
    docker() { return 0; }
    sudo() { "$@"; }
    admin_sql() { echo "24.8.14.39"; }
    verify_least_priv() { return 0; }
    fixture_digest() { echo "clickhouse/clickhouse-server@sha256:$(printf 'c%.0s' $(seq 1 64))"; }
    verify_manifest() { return 0; }
    run_candidate_collect() { mkdir -p "$1/export"; cp -R "${snapsrc}/export/." "$1/export/"; return 0; }
    export G3_EVIDENCE_DIR="${evdir}" CANDIDATE_IMAGE_DIGEST="${DIGEST}" \
           G3_QUALIFICATION_RUN_ID="test-run-1000" G3_QUAL_SIGNING_KEY="${QUAL_SEED}"
    produce_leg clickhouse 24.8 "clickhouse/clickhouse-server:24.8" 8123 >/dev/null 2>&1
  )
  echo "${evdir}/clickhouse-24.8"
}

binding_fixture_id() { python3 -c 'import json,sys;print(json.load(open(sys.argv[1]+"/binding.json")).get("fixture_id"))' "$1" 2>/dev/null; }
run_verify() { python3 "${VERIFY}" --evidence "$1" --expected "${EXP}" --leg "$2" --digest "${DIGEST}" --pubkey "${SIG_PUB}" --qual-pubkey "${QUAL_PUB}" >/dev/null 2>&1; }

echo "== #1000 behavioural fixture-id binding regression (real produce_leg -> real binding signer) =="

# (1) DEFECT REPRODUCTION — a producer with the PRE-FIX wiring (G3_FIXTURE_ID on
# run_candidate_collect, not place_leg_evidence) must yield fixture_id None and REJECT.
# The defect copy lives in the producer's own dir so its `here`-relative sources
# (jkl-db-readiness.sh, g3-sign-binding.py) resolve exactly as the real producer's.
defect="${here}/.g3-producer-defect-$$.sh"; trap 'rm -rf "${ROOTTMP}" "${defect}"' EXIT
python3 - "${PRODUCER}" "${defect}" <<'PY'
import sys
s=open(sys.argv[1]).read()
# revert the fix: move the prefix back onto run_candidate_collect
s=s.replace('G3_FIXTURE_ID="${g3_fixture_id}" place_leg_evidence','place_leg_evidence')
s=s.replace('  run_candidate_collect "${work}" "${net}" "${pw}" "${leg}" || return 1',
            '  G3_FIXTURE_ID="${g3_fixture_id}" run_candidate_collect "${work}" "${net}" "${pw}" "${leg}" || return 1',1)
open(sys.argv[2],"w").write(s)
PY
dleg="$(drive_single_node "${defect}")"
dfid="$(binding_fixture_id "${dleg}")"
if [ "${dfid}" != "single-node" ] && ! run_verify "${dleg}" clickhouse:24.8; then
  ok "pre-fix wiring reproduces the defect: binding fixture_id=${dfid:-<empty>} -> g3-verify REJECT"
else
  bad "pre-fix wiring did NOT reproduce the defect (fixture_id=${dfid}, verify unexpectedly passed)"
fi

# (2) CORRECTED — the real (fixed) producer must stamp fixture_id=single-node and PASS.
fleg="$(drive_single_node "${PRODUCER}")"
ffid="$(binding_fixture_id "${fleg}")"
if [ "${ffid}" = "single-node" ]; then ok "corrected producer stamps binding fixture_id=\"single-node\""; else bad "corrected producer fixture_id=${ffid:-<empty>} (want single-node)"; fi
if run_verify "${fleg}" clickhouse:24.8; then ok "corrected single-node binding verifies (signature + fixture identity) via g3-verify"; else bad "corrected single-node binding did NOT verify"; fi

# (3) REPLICATED remains correct — the real binding signer, driven with the replicated
# env (unchanged by the fix), stamps fixture_id=replicated-keeper-ch1-ch2 and PASSES.
rleg="$(mktemp -d)/clickhouse-replicated-24.8"; rwork="$(mktemp -d)"
build_snapshot "${rwork}" clickhouse 24.8.14.39 "$(ch_rows "${CH_REPL_MAND[@]}")"
(
  # shellcheck disable=SC1090
  source "${PRODUCER}"; sudo() { "$@"; }  # 'here' is set by the sourced producer -> g3-sign-binding.py resolves
  export CANDIDATE_IMAGE_DIGEST="${DIGEST}" G3_QUALIFICATION_RUN_ID="test-run-1000" G3_QUAL_SIGNING_KEY="${QUAL_SEED}"
  G3_REPLICA_COUNT=2 G3_FIXTURE_ID="replicated-keeper-ch1-ch2" \
    place_leg_evidence "${rwork}" clickhouse clickhouse-replicated 24.8.14.39 "clickhouse/clickhouse-server@sha256:$(printf 'c%.0s' $(seq 1 64))" "" "${rleg}.json" >/dev/null 2>&1
)
rfid="$(binding_fixture_id "${rleg}")"
if [ "${rfid}" = "replicated-keeper-ch1-ch2" ] && run_verify "${rleg}" clickhouse-replicated:24.8; then
  ok "replicated binding remains correct: fixture_id=replicated-keeper-ch1-ch2 -> g3-verify PASS"
else
  bad "replicated binding incorrect (fixture_id=${rfid})"
fi

echo "G3 FIXTURE-ID BINDING REGRESSION: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
