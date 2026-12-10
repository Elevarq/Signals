#!/usr/bin/env python3
"""emit-gate-evidence.py — emit one per-gate qualification evidence document
(#935). Each parallel gate job calls this on completion (success OR failure) so
the aggregator has a uniform, schema-stable record for every gate — including
failed ones, which the owner requires be preserved, not dropped.

This is the single emitter the qualify-candidate workflow and the #936 tests
both invoke. The document shape is the stable #935<->#936 interface defined in
specifications/qualification-evidence-schema.md and validated by
scripts/release-gates/qualification/evidence-schema.json.
"""
import argparse
import json
import sys

SCHEMA_VERSION = "1"


def _candidate(args):
    """Candidate identity from --candidate-file (the verified descriptor emitted
    by verify-inventory) if given, else from individual flags."""
    if args.candidate_file:
        with open(args.candidate_file, "r", encoding="utf-8") as fh:
            c = json.load(fh)
        return (
            {
                "image_digest": c["image_digest"],
                "chart_digest": c["chart_digest"],
                "build_source_sha": c["build_source_sha"],
                "build_run_id": c["build_run_id"],
            },
            c["artifact_inventory_sha256"],
        )
    return (
        {
            "image_digest": args.image_digest,
            "chart_digest": args.chart_digest,
            "build_source_sha": args.build_source_sha,
            "build_run_id": args.build_run_id,
        },
        args.inventory_sha,
    )


def build(args):
    candidate, inv_sha = _candidate(args)
    return {
        "schema_version": SCHEMA_VERSION,
        "gate": args.gate,
        "result": args.result,
        "candidate": candidate,
        "qualification": {
            "harness_sha": args.harness_sha,
            "gate_contract_version": args.contract_version,
            "run_id": args.run_id,
            "run_url": args.run_url,
        },
        "artifact_inventory_sha256": inv_sha,
        "diagnostics_artifact": args.diagnostics_artifact,
    }


def main(argv=None):
    ap = argparse.ArgumentParser(description="Emit one per-gate qualification evidence document")
    ap.add_argument("--gate", required=True)
    ap.add_argument("--result", required=True, choices=["success", "failure"])
    ap.add_argument("--candidate-file", default="", help="verified candidate descriptor (JSON)")
    ap.add_argument("--image-digest", default="")
    ap.add_argument("--chart-digest", default="")
    ap.add_argument("--build-source-sha", default="")
    ap.add_argument("--build-run-id", default="")
    ap.add_argument("--harness-sha", required=True)
    ap.add_argument("--contract-version", default="1")
    ap.add_argument("--run-id", required=True)
    ap.add_argument("--run-url", default="")
    ap.add_argument("--inventory-sha", default="")
    ap.add_argument("--diagnostics-artifact", default="")
    ap.add_argument("--out", required=True)
    args = ap.parse_args(argv)

    doc = build(args)
    with open(args.out, "w", encoding="utf-8") as fh:
        json.dump(doc, fh, indent=2)
        fh.write("\n")
    print("emit-gate-evidence: wrote %s (gate=%s result=%s)" % (args.out, args.gate, args.result))
    return 0


if __name__ == "__main__":
    sys.exit(main())
