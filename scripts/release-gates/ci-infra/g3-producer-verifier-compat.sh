#!/usr/bin/env bash
# g3-producer-verifier-compat.sh — prove ACTUAL compatibility between the Signals
# G3 evidence PRODUCER (our g3-sign-binding.py v2 signed binding) and the
# independent reviewer's VERIFIER (reviewer/g3-verify.py), end to end, with real
# Ed25519 keys and no live databases (#916).
#
# This closes the "test the seam between repos" gap: the producer and the
# verifier are green in isolation, but only this exercises the CONTRACT between
# them — the producer's binding.json + binding.json.sig must be accepted by the
# verifier under the pinned SIGNALS + QUALIFICATION keys, and a tampered binding
# must be rejected.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
reviewer="$(cd "${here}/../reviewer" && pwd)"
EXP="${reviewer}/g3-expected.json"
VERIFY="${reviewer}/g3-verify.py"
SIGN="${here}/g3-sign-binding.py"
LEG="clickhouse:24.8"   # 11 mandatory collectors, lenient version, no extension/fixture
DIGEST="ghcr.io/elevarq/signals@sha256:$(printf 'a%.0s' $(seq 1 64))"
root="$(mktemp -d)"; trap 'rm -rf "$root"' EXIT

# Two throwaway keys: SIGNALS (snapshot signing) + QUAL (binding signing). The
# QUAL key here plays the role of the pinned qualification key.
keys="$(python3 - "$root" <<'PY'
import sys, os
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
for n in ("signals", "qual"):
    k = Ed25519PrivateKey.generate()
    open(os.path.join(sys.argv[1], n + ".sk"), "wb").write(k.private_bytes_raw())
    print(k.public_key().public_bytes_raw().hex())
PY
)"
SIG_PUB="$(echo "$keys" | sed -n 1p)"
QUAL_PUB="$(echo "$keys" | sed -n 2p)"
QUAL_SK_HEX="$(python3 -c 'import sys;print(open(sys.argv[1],"rb").read().hex())' "$root/qual.sk")"

pass=0; fail=0
chk(){ if [ "$2" = "$3" ]; then echo "  OK  $1 (exit $2)"; pass=$((pass+1)); else echo "  FAIL $1 (exit $2 want $3)"; fail=$((fail+1)); fi; }

# Build a valid signed SNAPSHOT for the leg (the exporter's output shape): the
# signed metadata.json carries the engine/server_version the verifier reads
# (#915), collector_status.json carries every mandatory collector as success.
build_snapshot(){
  local d="$1"; mkdir -p "$d"
  printf 'runs\n' > "$d/query_runs.ndjson"
  printf '%s' '{"engine":"clickhouse","server_version":"24.8.4","snapshot_count":1,"extensions":{}}' > "$d/metadata.json"
  LEG="$LEG" EXP="$EXP" python3 - "$d/collector_status.json" <<'PYC'
import os, json, sys
exp = json.load(open(os.environ["EXP"]))[os.environ["LEG"]]
json.dump([{"collector": c, "status": "success"} for c in exp["mandatory_collectors"]], open(sys.argv[1], "w"))
PYC
  python3 - "$d" "$root/signals.sk" "$SIG_PUB" <<'PY'
import sys, os, json, hashlib
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
d, sk, pub = sys.argv[1:4]
files = {n: hashlib.sha256(open(os.path.join(d, n), "rb").read()).hexdigest()
         for n in ("query_runs.ndjson", "metadata.json", "collector_status.json")}
man = {"manifest_version": 3, "signals_version": "2.0.0-beta.4", "generated_at": "2026-12-09T10:00:00Z",
       "algorithm": "sha256", "signature_alg": "ed25519", "public_key": pub, "files": files}
mb = json.dumps(man, indent=2, sort_keys=True).encode()
open(os.path.join(d, "manifest.json"), "wb").write(mb)
open(os.path.join(d, "manifest.json.sig"), "w").write(Ed25519PrivateKey.from_private_bytes(open(sk, "rb").read()).sign(mb).hex())
PY
}

# Run the PRODUCER's signer exactly as the live producer invokes it.
produce_binding(){
  local d="$1"
  G3_QUAL_SIGNING_KEY="$QUAL_SK_HEX" \
  G3_QUALIFICATION_RUN_ID="compat-run-123" \
  G3_DIGEST="$DIGEST" \
  G3_CFG_ENGINE="clickhouse" G3_SERVER_VERSION="24.8.4" \
  G3_FIXTURE_IMAGE="clickhouse/clickhouse-server:24.8" \
  G3_FIXTURE_ID="single-node" \
  python3 "$SIGN" "$d"
}

verify(){ python3 "$VERIFY" --evidence "$1" --expected "$EXP" --leg "$LEG" --digest "$DIGEST" --pubkey "$SIG_PUB" --qual-pubkey "$QUAL_PUB" >/dev/null 2>&1; echo $?; }

echo ">> producer→verifier compatibility ($LEG)"

# POSITIVE: the producer's signed binding is accepted by the verifier.
G="$root/valid"; build_snapshot "$G"
produce_binding "$G" >/dev/null 2>&1 || { echo "  FAIL producer g3-sign-binding.py errored"; fail=$((fail+1)); }
[ -f "$G/binding.json" ] && [ -f "$G/binding.json.sig" ] || { echo "  FAIL producer did not emit binding.json + .sig"; fail=$((fail+1)); }
cv="$(python3 -c 'import json,sys;print(json.load(open(sys.argv[1]+"/binding.json"))["contract_version"])' "$G")"
chk "producer emits contract_version 2" "$cv" "2"
chk "POSITIVE producer binding ACCEPTED by verifier" "$(verify "$G")" 0

# NEGATIVE 1: fail-closed when the qualification key is absent (no unsigned binding).
N0="$root/nokey"; build_snapshot "$N0"
G3_QUALIFICATION_RUN_ID="x" G3_DIGEST="$DIGEST" G3_CFG_ENGINE="clickhouse" G3_SERVER_VERSION="24.8.4" \
  python3 "$SIGN" "$N0" >/dev/null 2>&1; rc=$?
chk "producer FAIL-CLOSED without qualification key" "$rc" 1

# NEGATIVE 2: tampering the produced binding breaks the signature → verifier rejects.
N1="$root/tampered"; build_snapshot "$N1"; produce_binding "$N1" >/dev/null 2>&1
python3 -c 'import json,sys;f=sys.argv[1]+"/binding.json";b=json.load(open(f));b["image_digest"]="ghcr.io/elevarq/signals@sha256:"+("b"*64);json.dump(b,open(f,"w"))' "$N1"
chk "NEGATIVE tampered binding REJECTED by verifier" "$(verify "$N1")" 1

echo "PRODUCER-VERIFIER COMPAT: $pass passed, $fail failed"
[ "$fail" = 0 ] || exit 1
