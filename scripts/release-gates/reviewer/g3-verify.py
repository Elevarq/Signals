#!/usr/bin/env python3
# Independent G3 per-leg verifier — evidence-contract v2 (2026-12-09).
#
# The Ed25519-signed snapshot (manifest.json + manifest.json.sig + the signed
# files) is PRESERVED VERBATIM. Execution-binding fields that cannot live in the
# signed metadata.json (candidate image digest, fixture identity, replica count,
# qualification run identity) are carried in a SEPARATE binding.json sidecar which
# is ITSELF signed by a trusted QUALIFICATION key and cryptographically bound to
# the exact snapshot. Arbitrary unsigned sidecar assertions are never trusted.
#
# Snapshot facts (engine, server_version, extensions, snapshot_count, collectors)
# are read from the SIGNED snapshot. Only execution facts are read from the SIGNED
# binding. A candidate qualifies only if BOTH signatures verify, the sidecar binds
# to this snapshot + this candidate, and every expectation holds.
#
# Usage: g3-verify.py --evidence <legdir> --expected <json> --leg <engine:label>
#   --digest <candidate@sha256:..> --pubkey <signals ed25519 pub hex>
#   --qual-pubkey <qualification ed25519 pub hex>
import argparse, json, os, sys, hashlib, re
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey
from cryptography.exceptions import InvalidSignature

def fail(errs):
    for e in errs: print(f"  REJECT: {e}", file=sys.stderr)
    sys.exit(1)

def verify_sig(pubhex, msg, sighex, label, errs):
    try:
        Ed25519PublicKey.from_public_bytes(bytes.fromhex(pubhex)).verify(bytes.fromhex(sighex), msg)
    except (InvalidSignature, ValueError) as e:
        errs.append(f"{label} signature invalid/untrusted ({type(e).__name__})")

def main():
    ap = argparse.ArgumentParser()
    for a in ("evidence","expected","leg","digest","pubkey","qual-pubkey"):
        ap.add_argument("--"+a, required=True)
    args = ap.parse_args()
    a = vars(args)
    errs = []
    exp = json.load(open(a["expected"])).get(a["leg"])
    if exp is None:
        fail([f"no authoritative expectation for leg {a['leg']} (every required leg MUST have one)"])
    d = a["evidence"]
    need = ["manifest.json","manifest.json.sig","metadata.json","collector_status.json","binding.json","binding.json.sig"]
    for f in need:
        if not os.path.isfile(os.path.join(d,f)): errs.append(f"missing evidence file {f}")
    if errs: fail(errs)

    # --- 1. Signed snapshot: integrity + authenticity, bytes untouched ---
    manifest_bytes = open(os.path.join(d,"manifest.json"),"rb").read()
    manifest = json.loads(manifest_bytes)
    verify_sig(a["pubkey"], manifest_bytes, open(os.path.join(d,"manifest.json.sig")).read().strip(), "snapshot manifest", errs)
    if manifest.get("public_key","").lower() != a["pubkey"].lower():
        errs.append("snapshot manifest public_key != pinned Signals key (substituted signer)")
    files = manifest.get("files",{})
    if not isinstance(files,dict): errs.append("manifest.files not the v3 map")
    else:
        for name,want in files.items():
            p=os.path.join(d,name)
            if not os.path.isfile(p): errs.append(f"manifest lists {name} but absent"); continue
            if hashlib.sha256(open(p,"rb").read()).hexdigest()!=want: errs.append(f"checksum mismatch {name}")

    # --- 2. Signed binding sidecar: authenticity + binding to THIS snapshot ---
    binding_bytes = open(os.path.join(d,"binding.json"),"rb").read()
    binding = json.loads(binding_bytes)
    verify_sig(a["qual_pubkey"], binding_bytes, open(os.path.join(d,"binding.json.sig")).read().strip(), "binding sidecar", errs)
    if binding.get("contract_version") != 2:
        errs.append(f"binding contract_version {binding.get('contract_version')} != 2")
    # swapped-snapshot guard: the sidecar names the exact signed snapshot.
    snap_sha = hashlib.sha256(manifest_bytes).hexdigest()
    if binding.get("snapshot_manifest_sha256") != snap_sha:
        errs.append("binding.snapshot_manifest_sha256 != sha256(manifest.json) — sidecar not bound to THIS snapshot (swapped snapshot)")
    # substituted-candidate guard
    if binding.get("image_digest") != a["digest"]:
        errs.append(f"binding.image_digest {binding.get('image_digest')} != candidate {a['digest']}")
    # replay / freshness guard
    if not str(binding.get("execution_timestamp","")).strip():
        errs.append("binding has no execution_timestamp (stale/replayed)")
    if not str(binding.get("qualification_run_id","")).strip():
        errs.append("binding has no qualification_run_id (cannot bind to a trusted qualification execution)")
    if errs: fail(errs)  # stop before trusting any content if either signature/binding failed

    # --- 3. Snapshot facts from the SIGNED snapshot (never the sidecar) ---
    meta = json.load(open(os.path.join(d,"metadata.json")))
    cs = json.load(open(os.path.join(d,"collector_status.json")))
    rows = cs if isinstance(cs,list) else cs.get("collectors",[])
    status = {(r.get("collector") or r.get("id") or r.get("query_id")): r for r in rows}
    if meta.get("engine") != exp["engine"]:
        errs.append(f"signed engine {meta.get('engine')} != required {exp['engine']}")
    sv = str(meta.get("server_version") or meta.get("pg_version") or "")
    if not re.fullmatch(exp["server_version_re"], sv):
        errs.append(f"signed server_version {sv!r} !~ /{exp['server_version_re']}/")
    if "extension" in exp:
        ex=exp["extension"]; ev=(meta.get("extensions") or {}).get(ex["name"])
        if ev is None: errs.append(f"required extension {ex['name']} absent in signed metadata (plain PG as {a['leg']}?)")
        elif not re.fullmatch(ex["version_re"], str(ev)): errs.append(f"{ex['name']} {ev!r} !~ /{ex['version_re']}/")
    if meta.get("snapshot_count") != exp["snapshot_count"]:
        errs.append(f"signed snapshot_count {meta.get('snapshot_count')} != {exp['snapshot_count']}")
    for mc in exp["mandatory_collectors"]:
        r=status.get(mc)
        if r is None: errs.append(f"mandatory collector {mc} MISSING")
        elif r.get("status")!="success":
            al=exp.get("allowed_skips",{})
            if not (r.get("status")=="skipped" and mc in al and re.fullmatch(al[mc], r.get("reason","") or "")):
                errs.append(f"mandatory collector {mc} status={r.get('status')} reason={r.get('reason')!r} (not an approved skip)")
    # Expected-outcome collectors (#996): under the leg's DECLARED fixture (a
    # deliberately least-privilege role and/or a disabled optional feature), the
    # authoritative STDD spec defines a documented skip as the EXPECTED, correct
    # outcome — test verdict = actual == expected, NOT "every collector collected".
    # Assert EXACTLY: present, status==skipped, reason==the exact documented reason.
    # status==success here means the fixture was NOT in its declared least-privilege
    # /feature-off state (permission/feature drift) → mismatch; a different reason →
    # mismatch. This validates Signals' fault tolerance; it does not penalise it.
    for mc, want in exp.get("expected_skips", {}).items():
        r=status.get(mc)
        if r is None:
            errs.append(f"expected-skip collector {mc} MISSING (must be present + skipped/{want})")
        elif r.get("status")!="skipped":
            errs.append(f"expected-skip collector {mc} status={r.get('status')!r} != skipped (expected skipped/{want} under the declared fixture — permission/feature drift)")
        elif (r.get("reason") or "")!=want:
            errs.append(f"expected-skip collector {mc} reason={r.get('reason')!r} != expected {want!r}")
    known_skip = dict(exp.get("allowed_skips",{})); known_skip.update(exp.get("expected_skips",{}))
    for n,r in status.items():
        if r.get("status")=="skipped" and n not in known_skip:
            errs.append(f"unexpected skipped collector {n}")

    # --- 4. Execution facts from the SIGNED binding ---
    if "fixture" in exp and binding.get("fixture_id") != exp["fixture"]:
        errs.append(f"binding fixture_id {binding.get('fixture_id')!r} != {exp['fixture']!r}")
    if "replication" in exp:
        rep=exp["replication"]
        for rc in rep["collectors"]:
            if status.get(rc,{}).get("status")!="success": errs.append(f"replication collector {rc} not success")
        n=binding.get("replica_count")
        if not isinstance(n,int) or n<rep["min_replicas"]: errs.append(f"replica_count {n} < {rep['min_replicas']} (not actually replicated)")

    if errs: fail(errs)
    print(f"  OK: {a['leg']} engine={meta.get('engine')} server={sv} — snapshot sig+hashes verified, binding sig+snapshot-bound+candidate-bound, "
          f"{len(exp['mandatory_collectors'])} mandatory collectors success, "
          f"{len(exp.get('expected_skips',{}))} expected documented skips matched")

if __name__ == "__main__": main()
