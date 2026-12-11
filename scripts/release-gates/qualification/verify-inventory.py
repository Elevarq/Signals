#!/usr/bin/env python3
"""verify-inventory.py — VERIFY a supplied candidate inventory against the
original build evidence (#935, requirement 1).

qualify-candidate.yml does NOT trust the digests/SHAs passed on dispatch. It
downloads the ORIGINAL build-stage artifact bundle (by build_run_id) — the
`inventory.json` emitted by release-staged.yml's build-stage — and this script
asserts the dispatched image digest, chart digest, and build source SHA all
match what that build run actually recorded. Any mismatch fails closed, so an
independently-supplied digest/SHA combination can never be qualified unless it
is the one the build produced.

It prints the canonical `artifact_inventory_sha256` (sha256 over the exact
verified inventory.json bytes) that every downstream gate binds its evidence to,
and (with --emit-candidate) writes the verified candidate descriptor consumed by
the gate jobs and the aggregator.

Exit 0 = verified; 2 = mismatch (fail closed); 3 = usage/IO error.
"""
import argparse
import hashlib
import json
import sys


def _norm_digest(ref):
    """Return the bare sha256:... digest from either a bare digest or a
    name@sha256:... reference."""
    if "@" in ref:
        return ref.split("@", 1)[1]
    return ref


def main(argv=None):
    ap = argparse.ArgumentParser(description="Verify a candidate inventory against build evidence")
    ap.add_argument("--built-inventory", required=True,
                    help="inventory.json downloaded from the original build run")
    ap.add_argument("--image-digest", required=True, help="dispatched image digest (bare or name@sha256:...)")
    ap.add_argument("--chart-digest", required=True, help="dispatched chart digest")
    ap.add_argument("--build-source-sha", required=True, help="dispatched full build source SHA")
    ap.add_argument("--emit-candidate", default="", help="write the verified candidate descriptor here")
    ap.add_argument("--build-run-id", default="", help="recorded in the candidate descriptor")
    args = ap.parse_args(argv)

    try:
        with open(args.built_inventory, "rb") as fh:
            raw = fh.read()
        inv = json.loads(raw)
    except (OSError, json.JSONDecodeError) as exc:
        print("verify-inventory: cannot read built inventory: %s" % exc, file=sys.stderr)
        return 3

    reasons = []

    inv_src = str(inv.get("source_sha", ""))
    if inv_src != args.build_source_sha:
        reasons.append("source_sha: built=%r dispatched=%r" % (inv_src, args.build_source_sha))

    arts = {a.get("name"): a for a in inv.get("artifacts", []) if isinstance(a, dict)}
    inv_image = _norm_digest(str(arts.get("image", {}).get("digest", "")))
    if inv_image != _norm_digest(args.image_digest):
        reasons.append("image digest: built=%r dispatched=%r" % (inv_image, _norm_digest(args.image_digest)))

    inv_chart = _norm_digest(str(arts.get("chart", {}).get("digest", "")))
    if inv_chart != _norm_digest(args.chart_digest):
        reasons.append("chart digest: built=%r dispatched=%r" % (inv_chart, _norm_digest(args.chart_digest)))

    if reasons:
        print("verify-inventory: REJECTED — dispatched identity does not match build evidence:",
              file=sys.stderr)
        for r in reasons:
            print("  - %s" % r, file=sys.stderr)
        return 2

    inv_sha = hashlib.sha256(raw).hexdigest()
    if args.emit_candidate:
        candidate = {
            "image_digest": _norm_digest(args.image_digest),
            "chart_digest": _norm_digest(args.chart_digest),
            "build_source_sha": args.build_source_sha,
            "build_run_id": args.build_run_id,
            "artifact_inventory_sha256": inv_sha,
        }
        with open(args.emit_candidate, "w", encoding="utf-8") as fh:
            json.dump(candidate, fh, indent=2)
            fh.write("\n")

    # stdout is the canonical inventory sha (consumed by the workflow)
    print(inv_sha)
    return 0


if __name__ == "__main__":
    sys.exit(main())
