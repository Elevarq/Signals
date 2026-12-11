#!/usr/bin/env python3
"""aggregate-decision.py — the FAIL-CLOSED qualification aggregator (#935).

Reads every per-gate evidence file produced by the parallel qualify-candidate
gate jobs and renders a single release decision. The decision is `qualified`
ONLY when valid, matching, successful evidence exists for EVERY mandatory gate;
any missing, failed, skipped, mismatched, obsolete, or unverified evidence
yields `rejected`. This is the single code path the qualify-candidate workflow
AND the #936 orchestration tests both invoke — never a reimplemented equivalent.

The evidence + decision schema is the stable #935<->#936 interface. #936
(requalification + promotion) consumes the decision this emits; it never
redesigns it. See specifications/qualification-evidence-schema.md and
scripts/release-gates/qualification/evidence-schema.json.

Exit 0 = qualified; 2 = rejected (fail closed); 3 = usage/IO error.
"""
import argparse
import glob
import json
import os
import sys

SCHEMA_VERSION = "1"


def _load(path):
    with open(path, "r", encoding="utf-8") as fh:
        return json.load(fh)


def _candidate_matches(ev_cand, want):
    """Artifact + source identity in a gate's evidence must match the verified
    candidate EXACTLY — a gate that qualified a different artifact is not
    evidence for this one."""
    for k in ("image_digest", "chart_digest", "build_source_sha", "build_run_id"):
        if str(ev_cand.get(k, "")) != str(want.get(k, "")):
            return False, k
    return True, None


def aggregate(evidence_dir, candidate, inventory_sha, mandatory, qualification,
              require_contract=None):
    """Pure aggregation: returns (decision_dict, exit_code). No I/O side effects
    beyond reading evidence files, so #936 can unit-test it directly.

    require_contract (optional dict gate->version) enforces requalification's
    "no silent reuse of obsolete evidence": a gate whose gate_contract_version
    differs from the currently-required version is rejected as obsolete, forcing
    that gate to be requalified rather than silently trusting an older run."""
    reasons = []
    gates = {}
    require_contract = require_contract or {}

    # Index evidence by gate, keeping only the entries that structurally look
    # like gate evidence. A duplicate gate entry is itself an anomaly (ambiguous
    # evidence) and fails closed.
    by_gate = {}
    for path in sorted(glob.glob(os.path.join(evidence_dir, "*.json"))):
        try:
            ev = _load(path)
        except (json.JSONDecodeError, OSError) as exc:
            reasons.append("unreadable evidence file %s: %s" % (os.path.basename(path), exc))
            continue
        if not isinstance(ev, dict) or "gate" not in ev or "result" not in ev:
            continue  # not a gate-evidence document
        g = str(ev["gate"])
        by_gate.setdefault(g, []).append((os.path.basename(path), ev))

    for g in mandatory:
        entries = by_gate.get(g, [])
        if not entries:
            reasons.append("%s: no evidence present" % g)
            gates[g] = {"result": "missing", "evidence": None}
            continue
        if len(entries) > 1:
            reasons.append("%s: ambiguous — %d evidence documents (%s)"
                           % (g, len(entries), ", ".join(n for n, _ in entries)))
            gates[g] = {"result": "ambiguous", "evidence": [n for n, _ in entries]}
            continue
        name, ev = entries[0]
        q = ev.get("qualification", {}) if isinstance(ev.get("qualification"), dict) else {}
        # Record the FULL per-gate provenance in the decision itself (not only in
        # the per-gate evidence files): which harness produced each gate's result,
        # at which gate-contract version and run. This makes the decision a
        # self-contained provenance record for promotion + audit.
        gates[g] = {
            "result": ev.get("result"),
            "evidence": name,
            "qualification_harness_sha": q.get("harness_sha"),
            "gate_contract_version": q.get("gate_contract_version"),
            "run_id": q.get("run_id"),
        }

        if str(ev.get("schema_version")) != SCHEMA_VERSION:
            reasons.append("%s: unsupported schema_version %r" % (g, ev.get("schema_version")))
            continue
        if ev.get("result") != "success":
            reasons.append("%s: result=%r (not success)" % (g, ev.get("result")))
            continue
        ok, bad = _candidate_matches(ev.get("candidate", {}), candidate)
        if not ok:
            reasons.append("%s: candidate %s mismatch vs verified inventory" % (g, bad))
            continue
        if str(ev.get("artifact_inventory_sha256", "")) != str(inventory_sha):
            reasons.append("%s: artifact_inventory_sha256 mismatch (obsolete/unverified evidence)" % g)
            continue
        want_ver = require_contract.get(g)
        if want_ver is not None:
            got_ver = str(ev.get("qualification", {}).get("gate_contract_version", ""))
            if got_ver != str(want_ver):
                reasons.append("%s: gate_contract_version %r != required %r (obsolete evidence; requalify)"
                               % (g, got_ver, want_ver))
                continue

    qualified = not reasons
    decision = {
        "schema_version": SCHEMA_VERSION,
        "decision": "qualified" if qualified else "rejected",
        "candidate": candidate,
        "inventory_verified": True,
        "artifact_inventory_sha256": inventory_sha,
        "qualification": qualification,
        "mandatory_gates": list(mandatory),
        "gates": gates,
        "all_mandatory_satisfied": qualified,
        "rejected_reasons": reasons,
    }
    return decision, (0 if qualified else 2)


def main(argv=None):
    ap = argparse.ArgumentParser(description="Fail-closed qualification aggregator")
    ap.add_argument("--evidence-dir", required=True)
    ap.add_argument("--candidate-file", default="", help="verified candidate descriptor (JSON)")
    ap.add_argument("--image-digest", default="")
    ap.add_argument("--chart-digest", default="")
    ap.add_argument("--build-source-sha", default="")
    ap.add_argument("--build-run-id", default="")
    ap.add_argument("--inventory-sha", default="")
    ap.add_argument("--mandatory", default="G1,G2,G3,G4,G5,G6")
    ap.add_argument("--require-contract", default="",
                    help="comma list GATE=version; evidence at a different gate_contract_version "
                         "is rejected as obsolete (requalification enforcement)")
    ap.add_argument("--require-contract-version", default="",
                    help="single version applied to EVERY mandatory gate (#941/#944): the live "
                         "qualify aggregate enforces the current GATE_CONTRACT_VERSION by default, "
                         "so a harness correction (which bumps the version) invalidates stale "
                         "pre-fix evidence and forces requalification. Merged with --require-contract "
                         "(per-gate entries win on conflict).")
    ap.add_argument("--harness-sha", required=True)
    ap.add_argument("--run-id", required=True)
    ap.add_argument("--run-url", default="")
    ap.add_argument("--out", default="")
    args = ap.parse_args(argv)

    if args.candidate_file:
        with open(args.candidate_file, "r", encoding="utf-8") as fh:
            c = json.load(fh)
        candidate = {
            "image_digest": c["image_digest"],
            "chart_digest": c["chart_digest"],
            "build_source_sha": c["build_source_sha"],
            "build_run_id": c["build_run_id"],
        }
        inventory_sha = c["artifact_inventory_sha256"]
    else:
        candidate = {
            "image_digest": args.image_digest,
            "chart_digest": args.chart_digest,
            "build_source_sha": args.build_source_sha,
            "build_run_id": args.build_run_id,
        }
        inventory_sha = args.inventory_sha
    qualification = {
        "harness_sha": args.harness_sha,
        "run_id": args.run_id,
        "run_url": args.run_url,
    }
    mandatory = [g.strip() for g in args.mandatory.split(",") if g.strip()]
    require_contract = {}
    # --require-contract-version N applies N to every mandatory gate first;
    # explicit per-gate --require-contract entries then override.
    if args.require_contract_version.strip():
        for g in mandatory:
            require_contract[g] = args.require_contract_version.strip()
    for item in args.require_contract.split(","):
        item = item.strip()
        if "=" in item:
            g, v = item.split("=", 1)
            require_contract[g.strip()] = v.strip()

    if not os.path.isdir(args.evidence_dir):
        print("aggregate: evidence dir not found: %s" % args.evidence_dir, file=sys.stderr)
        return 3

    decision, code = aggregate(args.evidence_dir, candidate, inventory_sha,
                               mandatory, qualification, require_contract)
    out = json.dumps(decision, indent=2)
    if args.out:
        with open(args.out, "w", encoding="utf-8") as fh:
            fh.write(out + "\n")
    print(out)
    if code != 0:
        print("aggregate: REJECTED — %d reason(s): %s"
              % (len(decision["rejected_reasons"]), "; ".join(decision["rejected_reasons"])),
              file=sys.stderr)
    return code


if __name__ == "__main__":
    sys.exit(main())
