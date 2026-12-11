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
import sys


def _sha(digest):
    """Return the lowercase sha256 hex of a <ref>@sha256:<hex> (or sha256:<hex>)."""
    d = str(digest).strip().lower()
    if "@sha256:" in d:
        return d.split("@sha256:", 1)[1]
    if d.startswith("sha256:"):
        return d.split("sha256:", 1)[1]
    return ""


def verify(path, expect_digest, require_assertions, require_backends, require_targets):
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
    args = ap.parse_args(argv)

    def _split(s):
        return [x.strip() for x in s.split(",") if x.strip()]

    reasons = verify(
        args.evidence, args.expect_digest,
        _split(args.require_assertions), _split(args.require_backends), _split(args.require_targets),
    )
    if reasons:
        for r in reasons:
            print("%s evidence REJECT: %s" % (args.label, r), file=sys.stderr)
        return 1
    print("%s evidence OK: real execution against %s verified" % (args.label, _sha(args.expect_digest)[:16]))
    return 0


if __name__ == "__main__":
    sys.exit(main())
