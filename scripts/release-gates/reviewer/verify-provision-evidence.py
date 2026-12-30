#!/usr/bin/env python3
"""verify-provision-evidence.py — fail-closed verification that a REAL provisioning
stage executed against the exact candidate, replacing the bare `*_WIRED` env flags
(#944).

A `*_WIRED=1` env flag was an unverified claim: the reviewer entrypoint trusted a
boolean that said "the operation happened" without any artifact, digest binding, or
record of WHAT was proven. This verifier instead consumes the evidence file the
provisioning script writes ONLY on its real success path and checks:

  * the file exists and is valid JSON (missing/garbage => reject, fail closed);
  * its recorded candidate_image_digest's `@sha256:` matches the expected candidate
    EXACTLY (evidence for a different artifact is not evidence for this one);
  * every required assertion key is present AND boolean true (a missing or false
    assertion => reject — no defaulting a missing value to pass);
  * every required list member (backends / targets) is present.

Exit 0 only when all hold; 1 on any rejection; 2 on usage error. The provisioning
script reaches its emit point only after its fail-loud (`set -euo pipefail`) real
assertions, so the evidence is bound to real execution — not a claim flag.
"""
import argparse
import json
import re
import os
import sys


def _sha(digest):
    """Return the lowercase sha256 hex of a <ref>@sha256:<hex> (or sha256:<hex>)."""
    d = str(digest).strip().lower()
    if "@sha256:" in d:
        return d.split("@sha256:", 1)[1]
    if d.startswith("sha256:"):
        return d.split("sha256:", 1)[1]
    return ""


CASES = "bind-022 bind-077 volume nfs smb nfs-custom smb-custom nfs-denial smb-denial nfs-interrupt smb-interrupt".split()


def storage(records):
    """Validate measured values for every leg, including each fault and recovery."""
    if not isinstance(records, list) or len(records) != len(CASES):
        raise ValueError("incomplete G5 receipts")
    requests, snapshots, hashes, cases = set(), set(), set(), set()
    for r in records:
        case = r["case"]
        fs = "nfs4" if case.startswith("nfs") else "cifs" if case.startswith("smb") else "local"
        if case not in CASES or case in cases or r["fs"] != fs:
            raise ValueError("wrong or repeated backend")
        cases.add(case)
        required = {"c7","signature","read","retire","excluded","policy"}
        if case.endswith("denial"):
            required.update(["boot","denied_c7","revoked","absent"])
        if case.endswith("interrupt"):
            required.update(["transfer","offline","alive","reconnected","clean"])
        if case == "smb-interrupt":
            required.add("protect_denial")
        if sorted(r["checks"]) != sorted(required):
            raise ValueError(case + ": missing or duplicate assertion")
        prefixes = [""]
        if case.endswith(("denial","interrupt")):
            prefixes.append("fault_")
        if case.endswith("interrupt"):
            prefixes.append("offline_")
        for prefix in prefixes:
            for key, used in (("request",requests),("snapshot",snapshots)):
                val = r[prefix+key]
                if not isinstance(val,str) or not val.strip() or val in used:
                    raise ValueError(case + ": stale or missing " + key)
                used.add(val)
        custom = case.endswith("custom")
        if (any(type(r[k]) is not int or r[k] <= 0 for k in ("writer","reader","owner","presented","group")) or
                r["writer"] == r["reader"] or r["mode"] != "640" or r["group"] != 20001 or
                r["presented"] != (23105 if case == "nfs-custom" else r["writer"]) or
                r["reader_view"] != ((23105 if custom else r["reader"]) if fs == "cifs" else r["owner"]) or
                (case == "smb-custom" and r["owner"] != 23105) or
                (fs != "cifs" and r["owner"] != r["presented"]) or
                (fs == "cifs" and (r["owner"] == r["reader"] or r["owner"] != r["account"])) or
                not re.fullmatch("[0-9a-f]{64}", r["sha256"]) or
                r["sha256"] != r["server_sha256"] or r["sha256"] in hashes):
            raise ValueError(case + ": incorrect identity, mode or server receipt")
        hashes.add(r["sha256"])


def verify(path, expect_digest, require_assertions, require_backends, require_targets, require_storage=False):
    reasons = []
    try:
        with open(path, "r", encoding="utf-8") as fh:
            ev = json.load(fh)
    except FileNotFoundError:
        return ["evidence file absent: %s (provisioning did not reach its success emit)" % path]
    except (json.JSONDecodeError, OSError) as exc:
        return ["evidence file unreadable %s: %s" % (path, exc)]

    if not isinstance(ev, dict):
        return ["evidence is not a JSON object"]

    if require_storage or ev.get("gate") == "G5.storage" or require_backends:
        backends = ev.get("backends")
        if (not isinstance(backends,list) or not all(isinstance(x,str) for x in backends)
                or sorted(backends) != sorted(CASES)):
            return ["wrong G5 backend set"]
        if (ev.get("gate") != "G5.storage" or ev.get("candidate_image_digest") != expect_digest or
                not re.fullmatch(r"[^@ ]+@sha256:[0-9a-f]{64}", expect_digest) or
                ev.get("contract") != 3 or
                not os.getenv("HARNESS_SHA") or not os.getenv("RUN_ID") or
                ev.get("harness") != os.environ["HARNESS_SHA"] or ev.get("run") != os.environ["RUN_ID"]):
            return ["wrong G5 gate, inventory, harness, or execution"]
        try:
            storage(ev.get("records"))
        except (KeyError, TypeError, ValueError, AttributeError) as exc:
            return ["invalid G5 receipt: " + str(exc)]
        require_assertions = ["real_export_written","mode_0640","consumer_read_ok","no_root_no_0777","doctor_c7_ok"]
    want = _sha(expect_digest)
    got = _sha(ev.get("candidate_image_digest", ""))
    if not want:
        reasons.append("expected digest %r has no @sha256:" % expect_digest)
    if not got:
        reasons.append("evidence candidate_image_digest %r has no @sha256:" % ev.get("candidate_image_digest"))
    if want and got and want != got:
        reasons.append("candidate digest mismatch: evidence %s != expected %s" % (got, want))

    assertions = ev.get("assertions")
    if not isinstance(assertions, dict):
        reasons.append("evidence has no assertions object")
        assertions = {}
    for key in require_assertions:
        val = assertions.get(key, None)
        if val is not True:
            reasons.append("assertion %r is not true (got %r) — fail closed" % (key, val))

    if require_backends:
        backends = ev.get("backends")
        have = set(backends) if isinstance(backends, list) else set()
        for b in require_backends:
            if b not in have:
                reasons.append("required backend %r not exercised (have %s)" % (b, sorted(have)))

    if require_targets:
        targets = ev.get("targets")
        have = set(targets) if isinstance(targets, list) else set()
        for t in require_targets:
            if t not in have:
                reasons.append("required target %r absent (have %s)" % (t, sorted(have)))

    return reasons


def main(argv=None):
    ap = argparse.ArgumentParser(description="Fail-closed provisioning-evidence verifier (#944)")
    ap.add_argument("--evidence", required=True, help="path to the provisioning evidence JSON")
    ap.add_argument("--expect-digest", required=True, help="CANDIDATE_IMAGE_DIGEST (<ref>@sha256:...)")
    ap.add_argument("--require-assertions", default="", help="comma list of assertion keys that must be true")
    ap.add_argument("--require-backends", default="", help="comma list of backends that must be present")
    ap.add_argument("--require-targets", default="", help="comma list of targets that must be present")
    ap.add_argument("--label", default="provisioning", help="human label for messages")
    ap.add_argument("--storage", action="store_true")
    args = ap.parse_args(argv)

    def _split(s):
        return [x.strip() for x in s.split(",") if x.strip()]

    reasons = verify(
        args.evidence, args.expect_digest,
        _split(args.require_assertions), _split(args.require_backends), _split(args.require_targets), args.storage,
    )
    if reasons:
        for r in reasons:
            print("%s evidence REJECT: %s" % (args.label, r), file=sys.stderr)
        return 1
    print("%s evidence OK: real execution against %s verified" % (args.label, _sha(args.expect_digest)[:16]))
    return 0


if __name__ == "__main__":
    sys.exit(main())
