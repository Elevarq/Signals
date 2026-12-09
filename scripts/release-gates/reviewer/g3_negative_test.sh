#!/usr/bin/env bash
# Executable negative tests for the corrected G3 verifier (g3-verify.py).
# Builds a VALID signed replicated-ClickHouse evidence bundle, then 14 tampered
# variants, asserting the verifier REJECTS each (and accepts the valid one).
# Uses a throwaway Ed25519 key as the pinned trusted key.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
EXP="$here/g3-expected.json"; LEG="clickhouse-replicated:24.8"
DIGEST="ghcr.io/elevarq/signals@sha256:$(printf 'a%.0s' $(seq 1 64))"
root="$(mktemp -d)"; trap 'rm -rf "$root"' EXIT
PUB="$(python3 - "$root" <<'PY'
import sys,os
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
k=Ed25519PrivateKey.generate()
open(os.path.join(sys.argv[1],"sk.raw"),"wb").write(k.private_bytes_raw())
print(k.public_key().public_bytes_raw().hex())
PY
)"

# build_bundle <dir> : write a VALID bundle (data + metadata + collector_status
# + manifest listing real sha256s + a valid signature over the manifest).
build_bundle() {
  local d="$1"; mkdir -p "$d"
  printf 'query-runs-ndjson\n' > "$d/query_runs.ndjson"
  cat > "$d/metadata.json" <<JSON
{"image_digest":"$DIGEST","engine":"clickhouse","server_version":"24.8.4","fixture_id":"replicated-keeper-ch1-ch2","generated_at":"2026-12-09T10:00:00Z","snapshot_count":1,"replica_count":2}
JSON
  LEG="$LEG" EXP="$here/g3-expected.json" python3 - "$d/collector_status.json" <<'PYC'
import os,json,sys
exp=json.load(open(os.environ["EXP"]))[os.environ["LEG"]]
rows=[{"collector":c,"status":"success"} for c in exp["mandatory_collectors"]]
json.dump(rows,open(sys.argv[1],"w"))
PYC
  python3 - "$d" "$root/sk.raw" "$PUB" <<'PY'
import sys,os,json,hashlib
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
d,sk,pub=sys.argv[1],sys.argv[2],sys.argv[3]
files={}
for n in ("query_runs.ndjson","metadata.json","collector_status.json"):
    files[n]=hashlib.sha256(open(os.path.join(d,n),"rb").read()).hexdigest()
man={"manifest_version":3,"algorithm":"sha256","signature_alg":"ed25519","public_key":pub,"files":files}
mb=json.dumps(man,indent=2,sort_keys=True).encode()
open(os.path.join(d,"manifest.json"),"wb").write(mb)
key=Ed25519PrivateKey.from_private_bytes(open(sk,"rb").read())
open(os.path.join(d,"manifest.json.sig"),"w").write(key.sign(mb).hex())
PY
}
run() { python3 "$here/g3-verify.py" --evidence "$1" --expected "$EXP" --leg "$LEG" --digest "$DIGEST" --pubkey "$PUB" >/dev/null 2>&1; echo $?; }
# re-sign after an edit to metadata/collector (so only the TARGET defect remains)
resign() { python3 - "$1" "$root/sk.raw" "$PUB" <<'PY'
import sys,os,json,hashlib
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
d,sk,pub=sys.argv[1],sys.argv[2],sys.argv[3]
files={n:hashlib.sha256(open(os.path.join(d,n),"rb").read()).hexdigest() for n in ("query_runs.ndjson","metadata.json","collector_status.json")}
man={"manifest_version":3,"algorithm":"sha256","signature_alg":"ed25519","public_key":pub,"files":files}
mb=json.dumps(man,indent=2,sort_keys=True).encode(); open(os.path.join(d,"manifest.json"),"wb").write(mb)
open(os.path.join(d,"manifest.json.sig"),"w").write(Ed25519PrivateKey.from_private_bytes(open(sk,"rb").read()).sign(mb).hex())
PY
}
edit_meta() { python3 - "$1" "$2" "$3" <<'PY'
import sys,json;d,k,v=sys.argv[1],sys.argv[2],sys.argv[3]
m=json.load(open(d+"/metadata.json"))
if v=="__DEL__":
    m.pop(k,None)
else:
    try: v=int(v)
    except: pass
    m[k]=v
json.dump(m,open(d+"/metadata.json","w"))
PY
}
pass=0; fail=0
chk() { local name="$1" rc="$2" want="$3"; if [ "$rc" = "$want" ]; then echo "  ✓ $name (exit $rc)"; pass=$((pass+1)); else echo "  ✗ $name (exit $rc, want $want)"; fail=$((fail+1)); fi; }

G="$root/valid"; build_bundle "$G"
chk "POSITIVE valid replicated bundle ACCEPTED" "$(run "$G")" 0

mk() { local d="$root/$1"; build_bundle "$d"; echo "$d"; }
d=$(mk n1);  edit_meta "$d" server_version "23.3.1"; resign "$d";      chk "1  wrong DB version" "$(run "$d")" 1
d=$(mk n2);  edit_meta "$d" engine "mysql"; resign "$d";              chk "2  wrong engine" "$(run "$d")" 1
d=$(mk n3);  cp "$here/g3-expected.json" /dev/null; python3 - "$d" "$root/sk.raw" "$PUB" <<'PY'
import sys,os,json,hashlib
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
d,sk,pub=sys.argv[1],sys.argv[2],sys.argv[3]
m=json.load(open(d+"/metadata.json")); m["engine"]="postgresql"; m["server_version"]="17.2"; m.pop("extensions",None); json.dump(m,open(d+"/metadata.json","w"))
files={n:hashlib.sha256(open(os.path.join(d,n),"rb").read()).hexdigest() for n in ("query_runs.ndjson","metadata.json","collector_status.json")}
man={"manifest_version":3,"public_key":pub,"files":files}; mb=json.dumps(man,indent=2,sort_keys=True).encode(); open(d+"/manifest.json","wb").write(mb)
open(d+"/manifest.json.sig","w").write(Ed25519PrivateKey.from_private_bytes(open(sk,"rb").read()).sign(mb).hex())
PY
python3 "$here/g3-verify.py" --evidence "$d" --expected "$EXP" --leg "timescaledb:2.x-pg17" --digest "$DIGEST" --pubkey "$PUB" >/dev/null 2>&1; chk "3  plain PG presented as TimescaleDB" "$?" 1
d=$(mk n4);  python3 -c 'import json,sys;f=sys.argv[1]+"/collector_status.json";r=json.load(open(f));r=[x for x in r if x["collector"]!="clickhouse_replicas_v1"];json.dump(r,open(f,"w"))' "$d"; resign "$d"; chk "4  missing mandatory collector" "$(run "$d")" 1
d=$(mk n5);  python3 -c 'import json,sys;f=sys.argv[1]+"/collector_status.json";json.dump([{"collector":"clickhouse_identity_v1","status":"success"}],open(f,"w"))' "$d"; resign "$d"; chk "5  only one successful collector" "$(run "$d")" 1
d=$(mk n6);  python3 -c 'import json,sys;f=sys.argv[1]+"/collector_status.json";r=json.load(open(f));r.append({"collector":"clickhouse_merges_v1","status":"skipped","reason":""});json.dump(r,open(f,"w"))' "$d"; resign "$d"; chk "6  unexpected skipped collector" "$(run "$d")" 1
d=$(mk n7);  python3 -c 'import json,sys;f=sys.argv[1]+"/collector_status.json";r=json.load(open(f));
[x for x in r if x["collector"]=="clickhouse_parts_v1"][0].update(status="skipped",reason="because");json.dump(r,open(f,"w"))' "$d"; resign "$d"; chk "7  invalid skip reason on mandatory" "$(run "$d")" 1
d=$(mk n8);  edit_meta "$d" snapshot_count "__DEL__"; resign "$d";     chk "8  missing snapshot count" "$(run "$d")" 1
d=$(mk n9);  printf 'tampered\n' > "$d/query_runs.ndjson";             chk "9  corrupted manifest (bytes changed, sig stale)" "$(run "$d")" 1
d=$(mk n10); printf 'x' >> "$d/metadata.json";                         chk "10 incorrect file checksum (file != manifest)" "$(run "$d")" 1
d=$(mk n11); python3 - "$d" <<'PY'
import sys,os
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey
d=sys.argv[1]; bad=Ed25519PrivateKey.generate()
open(os.path.join(d,"manifest.json.sig"),"w").write(bad.sign(open(os.path.join(d,"manifest.json"),"rb").read()).hex())
PY
chk "11 invalid/untrusted signature (wrong key)" "$(run "$d")" 1
d=$(mk n12); edit_meta "$d" fixture_id "single-node"; edit_meta "$d" replica_count "1"; resign "$d"; chk "12 single-node CH presented as replicated" "$(run "$d")" 1
d=$(mk n13); WRONG="ghcr.io/elevarq/signals@sha256:$(printf 'b%.0s' $(seq 1 64))"; python3 "$here/g3-verify.py" --evidence "$G" --expected "$EXP" --leg "$LEG" --digest "$WRONG" --pubkey "$PUB" >/dev/null 2>&1; chk "13 wrong candidate digest" "$?" 1
d=$(mk n14); edit_meta "$d" generated_at "__DEL__"; resign "$d";      chk "14 missing/stale execution evidence" "$(run "$d")" 1

echo "NEGATIVE SUITE: $pass passed, $fail failed"
[ "$fail" = 0 ] || exit 1
