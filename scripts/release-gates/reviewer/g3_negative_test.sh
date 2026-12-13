#!/usr/bin/env bash
# Negative tests for g3-verify.py evidence-contract v2 (signed snapshot + signed
# binding sidecar). Two throwaway Ed25519 keys: SIGNALS (snapshot) + QUAL (binding).
# Builds a valid replicated-ClickHouse bundle, then tampered variants; asserts each
# is rejected and the valid one accepted.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
EXP="$here/g3-expected.json"; LEG="clickhouse-replicated:24.8"
DIGEST="ghcr.io/elevarq/signals@sha256:$(printf 'a%.0s' $(seq 1 64))"
root="$(mktemp -d)"; trap 'rm -rf "$root"' EXIT
keys="$(python3 - "$root" <<'PY'
import sys,os
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
for n in ("signals","qual"):
    k=Ed25519PrivateKey.generate()
    open(os.path.join(sys.argv[1],n+".sk"),"wb").write(k.private_bytes_raw())
    print(k.public_key().public_bytes_raw().hex())
PY
)"
SIG_PUB="$(echo "$keys" | sed -n 1p)"; QUAL_PUB="$(echo "$keys" | sed -n 2p)"

sign_snapshot(){ python3 - "$1" "$root/signals.sk" "$SIG_PUB" <<'PY'
import sys,os,json,hashlib
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
d,sk,pub=sys.argv[1:4]
files={n:hashlib.sha256(open(os.path.join(d,n),"rb").read()).hexdigest() for n in ("query_runs.ndjson","metadata.json","collector_status.json")}
man={"manifest_version":3,"signals_version":"2.0.0-beta.4","generated_at":"2026-12-09T10:00:00Z","algorithm":"sha256","signature_alg":"ed25519","public_key":pub,"files":files}
mb=json.dumps(man,indent=2,sort_keys=True).encode(); open(os.path.join(d,"manifest.json"),"wb").write(mb)
open(os.path.join(d,"manifest.json.sig"),"w").write(Ed25519PrivateKey.from_private_bytes(open(sk,"rb").read()).sign(mb).hex())
PY
}
sign_binding(){ python3 - "$1" "$root/qual.sk" "$QUAL_PUB" "$DIGEST" <<'PY'
import sys,os,json,hashlib
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
d,sk,pub,digest=sys.argv[1:5]
snap=hashlib.sha256(open(os.path.join(d,"manifest.json"),"rb").read()).hexdigest()
b={"contract_version":2,"image_digest":digest,"snapshot_manifest_sha256":snap,
   "fixture_id":"replicated-keeper-ch1-ch2","replica_count":2,
   "execution_timestamp":"2026-12-09T10:00:00Z","qualification_run_id":"run-abc123"}
bb=json.dumps(b,indent=2,sort_keys=True).encode(); open(os.path.join(d,"binding.json"),"wb").write(bb)
open(os.path.join(d,"binding.json.sig"),"w").write(Ed25519PrivateKey.from_private_bytes(open(sk,"rb").read()).sign(bb).hex())
PY
}
build(){ local d="$1"; mkdir -p "$d"; printf 'runs\n' >"$d/query_runs.ndjson"
  printf '%s' '{"engine":"clickhouse","server_version":"24.8.4","snapshot_count":1}' >"$d/metadata.json"
  LEG="$LEG" EXP="$EXP" python3 - "$d/collector_status.json" <<'PYC'
import os,json,sys
exp=json.load(open(os.environ["EXP"]))[os.environ["LEG"]]
json.dump([{"collector":c,"status":"success"} for c in exp["mandatory_collectors"]],open(sys.argv[1],"w"))
PYC
  sign_snapshot "$d"; sign_binding "$d"; }
run(){ python3 "$here/g3-verify.py" --evidence "$1" --expected "$EXP" --leg "$LEG" --digest "$DIGEST" --pubkey "$SIG_PUB" --qual-pubkey "$QUAL_PUB" >/dev/null 2>&1; echo $?; }
mk(){ local d="$root/$1"; build "$d"; echo "$d"; }
editmeta(){ python3 -c 'import json,sys;f=sys.argv[1]+"/metadata.json";m=json.load(open(f));k,v=sys.argv[2],sys.argv[3];(m.pop(k,None) if v=="__DEL__" else m.__setitem__(k,(int(v) if v.lstrip("-").isdigit() else v)));json.dump(m,open(f,"w"))' "$1" "$2" "$3"; }
editcs(){ python3 -c "$2" "$1/collector_status.json"; }
pass=0; fail=0; chk(){ [ "$2" = "$3" ] && { echo "  OK $1 (exit $2)"; pass=$((pass+1)); } || { echo "  FAIL $1 (exit $2 want $3)"; fail=$((fail+1)); }; }

G="$root/valid"; build "$G"; chk "POSITIVE valid v2 bundle ACCEPTED" "$(run "$G")" 0
d=$(mk s1); editmeta "$d" server_version 23.3.1; sign_snapshot "$d"; sign_binding "$d"; chk "1  wrong DB version" "$(run "$d")" 1
d=$(mk s2); editmeta "$d" engine mysql; sign_snapshot "$d"; sign_binding "$d"; chk "2  wrong engine" "$(run "$d")" 1
d=$(mk s3); editmeta "$d" engine postgresql; editmeta "$d" server_version 17.2; sign_snapshot "$d"; sign_binding "$d"; python3 "$here/g3-verify.py" --evidence "$d" --expected "$EXP" --leg timescaledb:2.x-pg17 --digest "$DIGEST" --pubkey "$SIG_PUB" --qual-pubkey "$QUAL_PUB" >/dev/null 2>&1; chk "3  plain PG as TimescaleDB" "$?" 1
d=$(mk s4); editcs "$d" 'import json,sys;f=sys.argv[1];r=[x for x in json.load(open(f)) if x["collector"]!="clickhouse_replicas_v1"];json.dump(r,open(f,"w"))'; sign_snapshot "$d"; sign_binding "$d"; chk "4  missing mandatory collector" "$(run "$d")" 1
d=$(mk s5); editcs "$d" 'import json,sys;json.dump([{"collector":"clickhouse_identity_v1","status":"success"}],open(sys.argv[1],"w"))'; sign_snapshot "$d"; sign_binding "$d"; chk "5  only one successful collector" "$(run "$d")" 1
d=$(mk s6); editcs "$d" 'import json,sys;f=sys.argv[1];r=json.load(open(f));r.append({"collector":"clickhouse_merges_v1","status":"skipped","reason":""});json.dump(r,open(f,"w"))'; sign_snapshot "$d"; sign_binding "$d"; chk "6  unexpected skipped collector" "$(run "$d")" 1
d=$(mk s7); editmeta "$d" snapshot_count __DEL__; sign_snapshot "$d"; sign_binding "$d"; chk "7  missing snapshot count" "$(run "$d")" 1
d=$(mk s8); printf 'tampered' >>"$d/metadata.json"; chk "8  snapshot file tampered (hash/sig stale)" "$(run "$d")" 1
d=$(mk s9); python3 - "$d" <<'PY'
import sys,os
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
d=sys.argv[1]; open(os.path.join(d,"manifest.json.sig"),"w").write(Ed25519PrivateKey.generate().sign(open(os.path.join(d,"manifest.json"),"rb").read()).hex())
PY
chk "9  untrusted SNAPSHOT signature (wrong signals key)" "$(run "$d")" 1
d=$(mk b1); python3 -c 'import json,sys;f=sys.argv[1]+"/binding.json";b=json.load(open(f));b["replica_count"]=9;json.dump(b,open(f,"w"))' "$d"; chk "10 MODIFIED binding metadata (sig stale)" "$(run "$d")" 1
d=$(mk b2); OTHER=$(mk b2snap); editmeta "$OTHER" server_version 24.8.5; sign_snapshot "$OTHER"
# swap in OTHER's validly-signed-but-DIFFERENT snapshot (all signed files), keep b2's original binding -> snapshot_manifest_sha256 mismatch
python3 -c 'import shutil,sys
for f in ("manifest.json","manifest.json.sig","metadata.json","collector_status.json","query_runs.ndjson"):
    shutil.copy(sys.argv[1]+"/"+f, sys.argv[2]+"/"+f)' "$OTHER" "$d"
chk "11 SWAPPED snapshot (binding bound to a different snapshot)" "$(run "$d")" 1
d=$(mk b3); python3 - "$d" "$root/qual.sk" "$QUAL_PUB" <<'PY'
import sys,os,json,hashlib
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
d,sk,pub=sys.argv[1:4]; snap=hashlib.sha256(open(d+"/manifest.json","rb").read()).hexdigest()
b={"contract_version":2,"image_digest":"ghcr.io/elevarq/signals@sha256:"+("c"*64),"snapshot_manifest_sha256":snap,"fixture_id":"replicated-keeper-ch1-ch2","replica_count":2,"execution_timestamp":"2026-12-09T10:00:00Z","qualification_run_id":"run-x"}
bb=json.dumps(b,indent=2,sort_keys=True).encode(); open(d+"/binding.json","wb").write(bb)
open(d+"/binding.json.sig","w").write(Ed25519PrivateKey.from_private_bytes(open(sk,"rb").read()).sign(bb).hex())
PY
chk "12 SUBSTITUTED candidate identity (binding digest != candidate)" "$(run "$d")" 1
d=$(mk b4); python3 - "$d" <<'PY'
import sys,os
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
d=sys.argv[1]; open(os.path.join(d,"binding.json.sig"),"w").write(Ed25519PrivateKey.generate().sign(open(os.path.join(d,"binding.json"),"rb").read()).hex())
PY
chk "13 UNTRUSTED binding signer (wrong qualification key)" "$(run "$d")" 1
d=$(mk b5); REPLAY="ghcr.io/elevarq/signals@sha256:$(printf 'd%.0s' $(seq 1 64))"; python3 "$here/g3-verify.py" --evidence "$G" --expected "$EXP" --leg "$LEG" --digest "$REPLAY" --pubkey "$SIG_PUB" --qual-pubkey "$QUAL_PUB" >/dev/null 2>&1; chk "14 REPLAYED evidence (valid binding vs a different candidate)" "$?" 1

# --- #996: expected_skips (fixture-conditional documented skip) exact-outcome semantics ---
# Reuses the SAME throwaway-key signing harness. A PG leg carries expected_skips
# (pg_hba_file_rules_v1/privilege_restricted, pg_statistic_ext_data_v1/privilege_owner_only);
# under its declared least-privilege fixture the EXPECTED outcome is skipped+exact-reason.
PGLEG="postgresql:16"
pg_build(){ local d="$1" mode="$2"; mkdir -p "$d"; printf 'runs\n' >"$d/query_runs.ndjson"
  printf '%s' '{"engine":"postgresql","server_version":"16.16","snapshot_count":1}' >"$d/metadata.json"
  EXP="$EXP" PGLEG="$PGLEG" MODE="$mode" python3 - "$d/collector_status.json" <<'PYC'
import os,json,sys
e=json.load(open(os.environ["EXP"]))[os.environ["PGLEG"]]
rows=[{"collector":c,"status":"success"} for c in e["mandatory_collectors"]]
mode=os.environ["MODE"]
for coll,reason in e.get("expected_skips",{}).items():
    if mode=="good":        rows.append({"collector":coll,"status":"skipped","reason":reason})
    elif mode=="success":   rows.append({"collector":coll,"status":"success"})                 # drift: unexpected success
    elif mode=="wrongreason":rows.append({"collector":coll,"status":"skipped","reason":"config_disabled"})
    elif mode=="missing":   pass                                                               # omit entirely
json.dump(rows,open(sys.argv[1],"w"))
PYC
  sign_snapshot "$d"; sign_binding "$d"; }
pgrun(){ python3 "$here/g3-verify.py" --evidence "$1" --expected "$EXP" --leg "$PGLEG" --digest "$DIGEST" --pubkey "$SIG_PUB" --qual-pubkey "$QUAL_PUB" >/dev/null 2>&1; echo $?; }
d="$root/e1"; pg_build "$d" good;        chk "E1 expected_skips present + exact reason ACCEPTED" "$(pgrun "$d")" 0
d="$root/e2"; pg_build "$d" success;     chk "E2 expected-skip collector UNEXPECTEDLY SUCCEEDS -> REJECT" "$(pgrun "$d")" 1
d="$root/e3"; pg_build "$d" wrongreason; chk "E3 expected-skip collector WRONG reason -> REJECT" "$(pgrun "$d")" 1
d="$root/e4"; pg_build "$d" missing;     chk "E4 expected-skip collector MISSING -> REJECT" "$(pgrun "$d")" 1

echo "NEGATIVE SUITE v2: $pass passed, $fail failed"; [ "$fail" = 0 ] || exit 1
