#!/usr/bin/env python3
"""emit-provision-evidence.py — write the provisioning evidence a gate's reviewer
entrypoint verifies instead of a bare `*_WIRED` flag (#944).

Called by provision-k8s.sh / provision-jkl.sh / provision-storage.sh at their
SUCCESS emit point — i.e. only after every fail-loud (`set -euo pipefail`) real
assertion has passed — so the recorded assertions reflect real execution bound to
the candidate image digest. The enumerated assertions / backends / targets are the
specific real operations that were proven; verify-provision-evidence.py re-checks
the digest binding and that each is present and true.
"""
import argparse
import json
import os
import sys


def main(argv=None):
    ap = argparse.ArgumentParser(description="Emit provisioning evidence (#944)")
    ap.add_argument("--out", required=True)
    ap.add_argument("--digest", required=True, help="CANDIDATE_IMAGE_DIGEST (<ref>@sha256:...)")
    ap.add_argument("--gate", required=True, help="gate label, e.g. G4.k8s / G4.jkl / G5.storage")
    ap.add_argument("--assertions", default="", help="comma list of proven assertion keys (recorded true)")
    ap.add_argument("--backends", default="", help="comma list of exercised storage backends")
    ap.add_argument("--targets", default="", help="comma list of exercised targets")
    ap.add_argument("--observed", default="", help="comma list of k=v observed facts (audit only)")
    args = ap.parse_args(argv)

    if "@sha256:" not in args.digest:
        print("emit-provision-evidence: refusing — digest %r is not <ref>@sha256:" % args.digest, file=sys.stderr)
        return 2

    def _split(s):
        return [x.strip() for x in s.split(",") if x.strip()]

    doc = {
        "gate": args.gate,
        "candidate_image_digest": args.digest,
        "assertions": {k: True for k in _split(args.assertions)},
    }
    if args.gate == "G5.storage":
        with open(os.path.join(os.path.dirname(args.out), "receipts.jsonl"), encoding="utf-8") as f:
            doc.update(records=[json.loads(line) for line in f], contract=3,
                       harness=os.environ["HARNESS_SHA"], run=os.environ["RUN_ID"])
        doc["backends"] = [r["case"] for r in doc["records"]]
    elif args.backends:
        doc["backends"] = _split(args.backends)
    if args.targets:
        doc["targets"] = _split(args.targets)
    observed = {}
    for kv in _split(args.observed):
        if "=" in kv:
            k, v = kv.split("=", 1)
            observed[k.strip()] = v.strip()
    if observed:
        doc["observed"] = observed

    os.makedirs(os.path.dirname(os.path.abspath(args.out)), exist_ok=True)
    with open(args.out, "w", encoding="utf-8") as fh:
        fh.write(json.dumps(doc, indent=2) + "\n")
    print("emit-provision-evidence: wrote %s (%s)" % (args.out, args.gate))
    return 0


if __name__ == "__main__":
    sys.exit(main())
