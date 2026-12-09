#!/usr/bin/env python3
# Independent G3 per-leg verifier (corrected per external review, 2026-12-09).
#
# Verifies RAW execution evidence for one engine/version/config leg against an
# AUTHORITATIVE expectation that is independent of the candidate's self-report.
# Trusts no producer boolean: recomputes SHA-256 of every manifest-listed file,
# verifies the Ed25519 signature with a PINNED trusted key, and compares actual
# engine/version/extension/fixture/collectors/skips/snapshot to the expectation.
#
# Usage: g3-verify.py --evidence <legdir> --expected <json> --leg <engine:label>
#                     --digest <candidate@sha256:..> --pubkey <hex ed25519 pub>
# Exit 0 = leg qualified; 1 = rejected (prints the reasons).
import argparse, json, os, sys, hashlib, re
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey
from cryptography.exceptions import InvalidSignature

def fail(errs):
    for e in errs: print(f"  REJECT: {e}", file=sys.stderr)
    sys.exit(1)

def main():
    ap = argparse.ArgumentParser()
    for a in ("evidence","expected","leg","digest","pubkey"): ap.add_argument("--"+a, required=True)
    args = ap.parse_args()
    errs = []
    exp_all = json.load(open(args.expected))
    exp = exp_all.get(args.leg)
    if exp is None:
        fail([f"no authoritative expectation for leg {args.leg} (every required leg MUST have one)"])

    d = args.evidence
    need = ["manifest.json","manifest.json.sig","metadata.json","collector_status.json"]
    for f in need:
        if not os.path.isfile(os.path.join(d,f)):
            errs.append(f"missing raw evidence file {f}")
    if errs: fail(errs)

    manifest_bytes = open(os.path.join(d,"manifest.json"),"rb").read()
    manifest = json.loads(manifest_bytes)
    sig_hex = open(os.path.join(d,"manifest.json.sig")).read().strip()

    # (11) signature: verify over the EXACT manifest bytes with the PINNED key.
    try:
        Ed25519PublicKey.from_public_bytes(bytes.fromhex(args.pubkey)).verify(bytes.fromhex(sig_hex), manifest_bytes)
    except (InvalidSignature, ValueError) as e:
        errs.append(f"manifest signature invalid/untrusted under pinned key ({type(e).__name__})")
    # pinned key must also be the one the manifest claims (no self-signed swap)
    if manifest.get("public_key","").lower() != args.pubkey.lower():
        errs.append("manifest public_key != pinned trusted key (self-certified/substituted signer)")

    # (10) hashes: recompute every manifest-listed file; no trust of booleans.
    files = manifest.get("files",{})
    if not isinstance(files, dict): errs.append("manifest.files is not the v3 map shape")
    else:
        for name, want in files.items():
            p = os.path.join(d, name)
            if not os.path.isfile(p): errs.append(f"manifest lists {name} but it is absent"); continue
            got = hashlib.sha256(open(p,"rb").read()).hexdigest()
            if got != want: errs.append(f"checksum mismatch for {name}: manifest {want[:12]}.. actual {got[:12]}..")

    meta = json.load(open(os.path.join(d,"metadata.json")))
    cs = json.load(open(os.path.join(d,"collector_status.json")))
    rows = cs if isinstance(cs,list) else cs.get("collectors",[])
    status = {r.get("collector") or r.get("query_id") or r.get("id"): r for r in rows}

    # (13) candidate digest binding
    if meta.get("image_digest") != args.digest:
        errs.append(f"metadata image_digest {meta.get('image_digest')} != candidate {args.digest}")
    # (14) freshness: a run timestamp must exist and the evidence be for this run
    if not str(meta.get("generated_at") or meta.get("collected_at") or meta.get("execution_timestamp") or "").strip():
        errs.append("no execution timestamp in metadata (stale/missing evidence)")
    # (2) actual engine == required (direct comparison)
    if meta.get("engine") != exp["engine"]:
        errs.append(f"engine {meta.get('engine')} != required {exp['engine']}")
    # (1) actual server version matches the required pattern (not just nonempty)
    sv = str(meta.get("server_version") or meta.get("pg_version") or "")
    if not re.fullmatch(exp["server_version_re"], sv):
        errs.append(f"server_version {sv!r} does not match required /{exp['server_version_re']}/")
    # (3) TimescaleDB: the extension must be present at the required version — a
    #     plain PostgreSQL has no timescaledb extension row -> rejected here.
    if "extension" in exp:
        ex = exp["extension"]
        ev = (meta.get("extensions") or {}).get(ex["name"])
        if ev is None:
            errs.append(f"required extension {ex['name']} absent (ordinary PostgreSQL presented as {args.leg}?)")
        elif not re.fullmatch(ex["version_re"], str(ev)):
            errs.append(f"{ex['name']} version {ev!r} != /{ex['version_re']}/")
    # fixture identity (e.g. replicated cluster vs single node)
    if "fixture" in exp and meta.get("fixture_id") != exp["fixture"]:
        errs.append(f"fixture_id {meta.get('fixture_id')!r} != required {exp['fixture']!r}")

    # (4/5/6/7) mandatory collectors all success; skips only approved w/ valid reason
    for mc in exp["mandatory_collectors"]:
        r = status.get(mc)
        if r is None: errs.append(f"mandatory collector {mc} MISSING from evidence")
        elif r.get("status") != "success":
            st = r.get("status"); reason = r.get("reason","")
            allowed = exp.get("allowed_skips",{})
            if st == "skipped" and mc in allowed and re.fullmatch(allowed[mc], reason or ""):
                pass  # an explicitly approved skip with a valid reason
            else:
                errs.append(f"mandatory collector {mc} status={st} reason={reason!r} (not an approved skip)")
    # any collector that is skipped but NOT in the approved set is a rejection
    for name,r in status.items():
        if r.get("status")=="skipped" and name not in exp.get("allowed_skips",{}):
            errs.append(f"unexpected skipped collector {name} (not in approved-skips)")
    # one-success is not enough: require the full mandatory set already checked above.

    # (8) snapshot identity/count — exact
    scount = meta.get("snapshot_count")
    if scount != exp["snapshot_count"]:
        errs.append(f"snapshot_count {scount} != required {exp['snapshot_count']}")

    # (12) replicated ClickHouse: real replication evidence + replication collectors
    if "replication" in exp:
        rep = exp["replication"]
        for rc in rep["collectors"]:
            if status.get(rc,{}).get("status") != "success":
                errs.append(f"replication collector {rc} not success (single-node presented as replicated?)")
        nrep = meta.get("replica_count") or meta.get("clickhouse",{}).get("replicas")
        if not isinstance(nrep,int) or nrep < rep["min_replicas"]:
            errs.append(f"replica_count {nrep} < required {rep['min_replicas']} (not an actual replicated cluster)")

    if errs: fail(errs)
    print(f"  OK: {args.leg} engine={meta.get('engine')} server={sv} digest-bound, signature+hashes verified, "
          f"{len(exp['mandatory_collectors'])} mandatory collectors success, snapshot_count={scount}")

if __name__ == "__main__": main()
