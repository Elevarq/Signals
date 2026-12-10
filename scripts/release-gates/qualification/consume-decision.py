#!/usr/bin/env python3
"""consume-decision.py — the PROMOTION-side fail-closed consumer of a
qualification decision (#936).

Promotion of the original immutable artifacts consumes the
`qualification-decision.json` emitted by qualify-candidate.yml's aggregator
(#935) and promotes WITHOUT rebuilding. This script is the gate promotion calls
before any publish step: it refuses unless the decision is `qualified`, every
mandatory gate was satisfied, the decision's candidate identity EXACTLY matches
the digests being promoted, and explicit owner authorization is present. It
distributes nothing itself — it only authorizes (or refuses) the promotion of an
already-built, already-qualified, digest-identical artifact.

The real promotion job additionally runs under the `production` protected
environment and `authorize-publication.sh`; this consumer is the decision-binding
assertion inside it. It never rebuilds and never relaxes the decision.

Exit 0 = may promote; 2 = refused (fail closed); 3 = usage/IO error.
"""
import argparse
import json
import sys


def _norm(ref):
    return ref.split("@", 1)[1] if "@" in ref else ref


def evaluate(decision, promote_image, promote_chart, authorization, require_contract=None):
    """Pure evaluation: returns (ok, reasons). #936 tests call this directly.

    require_contract (optional dict gate->version) is the promotion-side CONTRACT
    VERIFICATION: each named gate's recorded gate_contract_version in the decision
    MUST equal the required version, else promotion is refused. This binds
    promotion to evidence produced under the currently-required gate contracts,
    not merely to a 'qualified' verdict."""
    require_contract = require_contract or {}
    reasons = []
    if str(decision.get("schema_version")) != "1":
        reasons.append("unsupported decision schema_version %r" % decision.get("schema_version"))
    if decision.get("decision") != "qualified":
        reasons.append("decision is %r (not 'qualified')" % decision.get("decision"))
    if decision.get("all_mandatory_satisfied") is not True:
        reasons.append("all_mandatory_satisfied is not true")
    cand = decision.get("candidate", {})
    if _norm(str(cand.get("image_digest", ""))) != _norm(promote_image):
        reasons.append("image digest to promote != decision candidate (refusing to promote a different artifact)")
    if _norm(str(cand.get("chart_digest", ""))) != _norm(promote_chart):
        reasons.append("chart digest to promote != decision candidate")
    # Explicit owner authorization is mandatory — promotion is never automatic.
    if not authorization or not str(authorization).strip():
        reasons.append("explicit owner authorization is absent (promotion is never automatic)")
    # Contract verification: the decision's per-gate provenance must satisfy the
    # currently-required gate-contract versions.
    gates = decision.get("gates", {}) if isinstance(decision.get("gates"), dict) else {}
    for g, want in require_contract.items():
        got = str((gates.get(g) or {}).get("gate_contract_version", ""))
        if got != str(want):
            reasons.append("%s: decision gate_contract_version %r != required %r (contract verification)"
                           % (g, got, want))
    return (not reasons), reasons


def _parse_contract(spec):
    out = {}
    for item in (spec or "").split(","):
        item = item.strip()
        if "=" in item:
            g, v = item.split("=", 1)
            out[g.strip()] = v.strip()
    return out


def main(argv=None):
    ap = argparse.ArgumentParser(description="Fail-closed consumer of a qualification decision for promotion")
    ap.add_argument("--decision", required=True, help="qualification-decision.json")
    ap.add_argument("--promote-image", required=True, help="image digest about to be promoted")
    ap.add_argument("--promote-chart", required=True, help="chart digest about to be promoted")
    ap.add_argument("--authorization", default="", help="explicit owner-authorization assertion (must be non-empty)")
    ap.add_argument("--require-contract", default="",
                    help="comma list GATE=version; each gate's decision gate_contract_version must match")
    args = ap.parse_args(argv)

    try:
        with open(args.decision, "r", encoding="utf-8") as fh:
            decision = json.load(fh)
    except (OSError, json.JSONDecodeError) as exc:
        print("consume-decision: cannot read decision: %s" % exc, file=sys.stderr)
        return 3

    ok, reasons = evaluate(decision, args.promote_image, args.promote_chart,
                           args.authorization, _parse_contract(args.require_contract))
    if ok:
        print("consume-decision: AUTHORIZED — qualified decision binds the exact artifacts to promote "
              "(image=%s chart=%s); no rebuild." % (_norm(args.promote_image), _norm(args.promote_chart)))
        return 0
    print("consume-decision: REFUSED promotion — %d reason(s):" % len(reasons), file=sys.stderr)
    for r in reasons:
        print("  - %s" % r, file=sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main())
