#!/usr/bin/env python3
"""consume-decision.py — the PROMOTION-side fail-closed authorization gate
(#936 + the #954 / elevarq-ops#71 release-control preservation standard).

Promotion of the original immutable artifacts consumes the
`qualification-decision.json` emitted by qualify-candidate.yml's aggregator
(#935) and promotes WITHOUT rebuilding. This script is the single gate the
promotion job calls before any publish step. It refuses unless EVERY canonical
promotion-authorization condition holds (elevarq-ops#71 — nine conditions):

  1. CI evidence present                — release_evidence.ci exists
  2. CI green                           — release_evidence.ci.status == success
  3. source SHA matches                 — --promote-source-sha == candidate.build_source_sha
                                           AND ci.source_sha == candidate.build_source_sha
  4. vuln scan clean + bound to digest  — release_evidence.scan.status == clean
                                           AND scan.image_digest == candidate.image_digest
  5. signatures + attestation verified  — release_evidence.signatures.{image_verified,
                                           chart_verified, sbom_attested} all true
  6. artifact digests match (no rebuild)— image+chart to promote == candidate digests
  7. release identity correct           — release_evidence.identity.version not dev/unknown
                                           AND identity.image_digest == candidate.image_digest
  8. qualification complete             — decision qualified + all_mandatory_satisfied
  9. owner authorization present        — --authorization non-empty

Any missing, failed, stale, mismatched, or unverified input fails closed. The
release_evidence (CI / scan / signature / identity) is the REAL verification
result the promotion workflow produces immediately before this gate (it runs
cosign verify / verify-attestation, reads the Trivy image-scan verdict, the
ci.yml run conclusion at the candidate SHA, and the baked image identity) and
passes here as inputs — a failed verification yields a false flag, and this gate
refuses. The gate never rebuilds and never relaxes the decision.

The real promotion job additionally runs under the `production` protected
environment; this consumer is the decision-binding + release-control assertion
inside it.

Exit 0 = may promote; 2 = refused (fail closed); 3 = usage/IO error.
"""
import argparse
import json
import re
import sys


# The decision cannot select its own minimum. The mandatory CI regression
# checks these expectations against qualify-candidate.yml and the real CLI.
MANDATORY = ("G1", "G2", "G3", "G4", "G5", "G6", "G6_PVC", "G_HELM_HET", "G_CLEANROOM")
CONTRACT = "2"


def _gate_problems(decision):
    declared = decision.get("mandatory_gates")
    if (not isinstance(declared, list) or len(declared) != len(MANDATORY)
            or any(g not in declared for g in MANDATORY)):
        yield "mandatory_gates must declare each required gate exactly once"
    if decision.get("inventory_verified") is not True:
        yield "inventory_verified must be true"
    digest = decision.get("artifact_inventory_sha256")
    if not isinstance(digest, str) or not re.fullmatch("[0-9a-f]{64}", digest):
        yield "invalid artifact_inventory_sha256"
    if decision.get("rejected_reasons") != []:
        yield "missing or nonempty rejected_reasons"
    candidate = decision.get("candidate")
    if not isinstance(candidate, dict):
        yield "invalid candidate"
    else:
        if candidate.get("artifact_inventory_sha256", digest) != digest:
            yield "conflicting candidate artifact_inventory_sha256"
        source = candidate.get("build_source_sha")
        build = candidate.get("build_run_id")
        if not isinstance(source, str) or not re.fullmatch("[0-9a-f]{40}", source):
            yield "invalid candidate build_source_sha"
        if not isinstance(build, str) or not build.strip():
            yield "missing candidate build_run_id"
    qualification = decision.get("qualification")
    if (not isinstance(qualification, dict)
            or not isinstance(qualification.get("harness_sha"), str)
            or not re.fullmatch("[0-9a-f]{40}", qualification["harness_sha"])
            or not isinstance(qualification.get("run_id"), str)
            or not re.fullmatch("[1-9][0-9]*-[1-9][0-9]*", qualification["run_id"])):
        yield "missing or invalid qualification provenance"
    gates = decision.get("gates")
    if not isinstance(gates, dict) or set(gates) != set(MANDATORY):
        yield "gate records do not match the mandatory set"
    # Different successful gates may legitimately come from different runs
    # or harness commits after selective requalification (RQ-R001).
    for gate in MANDATORY:
        record = gates.get(gate) if isinstance(gates, dict) else None
        if not isinstance(record, dict) or record.get("result") != "success":
            yield f"{gate}: missing or unsuccessful gate result"
            continue
        if record.get("evidence") != f"gate-evidence-{gate}.json":
            yield f"{gate}: missing or mismatched evidence reference"
        if record.get("gate_contract_version") != CONTRACT:
            yield f"{gate}: expected gate_contract_version {CONTRACT}"
        harness = record.get("qualification_harness_sha")
        run = record.get("run_id")
        if not isinstance(harness, str) or not re.fullmatch("[0-9a-f]{40}", harness):
            yield f"{gate}: invalid qualification_harness_sha"
        if not isinstance(run, str) or not re.fullmatch("[1-9][0-9]*-[1-9][0-9]*", run):
            yield f"{gate}: invalid run_id"


def _norm(ref):
    return ref.split("@", 1)[1] if "@" in ref else ref


def _truthy(v):
    return str(v).strip().lower() in ("1", "true", "yes", "y", "verified", "success", "clean")


def evaluate(decision, promote_image, promote_chart, authorization,
             require_contract=None, promote_source_sha="", release_evidence=None):
    """Pure evaluation: returns (ok, reasons). Tests drive this directly with
    crafted inputs (see promote-authz-negatives.sh). Fail-closed: a condition is
    only satisfied by explicit, matching, verified evidence."""
    require_contract = require_contract or {}
    release_evidence = release_evidence or {}
    if not isinstance(decision, dict):
        return False, ["invalid decision object"]
    reasons = list(_gate_problems(decision))
    cand = decision.get("candidate", {}) if isinstance(decision.get("candidate"), dict) else {}
    want_sha = str(cand.get("build_source_sha", ""))
    want_image = _norm(str(cand.get("image_digest", "")))

    # (8) qualification complete
    if decision.get("schema_version") != "1":
        reasons.append("unsupported decision schema_version %r" % decision.get("schema_version"))
    if decision.get("decision") != "qualified":
        reasons.append("decision is %r (not 'qualified')" % decision.get("decision"))
    if decision.get("all_mandatory_satisfied") is not True:
        reasons.append("all_mandatory_satisfied is not true (incomplete qualification)")

    # (6) artifact digests match — no rebuild, promote exactly what qualified
    if want_image != _norm(promote_image):
        reasons.append("image digest to promote != decision candidate (refusing to promote a different artifact)")
    if _norm(str(cand.get("chart_digest", ""))) != _norm(promote_chart):
        reasons.append("chart digest to promote != decision candidate")

    # (3) source SHA binding
    if not str(promote_source_sha).strip():
        reasons.append("no --promote-source-sha provided (cannot bind promotion to the candidate source)")
    elif str(promote_source_sha) != want_sha or not want_sha:
        reasons.append("source SHA to promote %r != decision candidate %r" % (promote_source_sha, want_sha))

    # (9) owner authorization — promotion is never automatic
    if not authorization or not str(authorization).strip():
        reasons.append("explicit owner authorization is absent (promotion is never automatic)")

    # (1,2) CI evidence present + green + bound to the candidate source SHA
    ci = release_evidence.get("ci", {}) if isinstance(release_evidence.get("ci"), dict) else {}
    if not ci:
        reasons.append("CI evidence missing (no ci.yml run bound to the candidate)")
    else:
        if not _truthy(ci.get("status")):
            reasons.append("CI evidence status %r is not success (red/failed CI)" % ci.get("status"))
        if str(ci.get("source_sha", "")) != want_sha or not want_sha:
            reasons.append("CI evidence source_sha %r != candidate build_source_sha %r (CI not bound to the candidate source)"
                           % (ci.get("source_sha"), want_sha))

    # (4) vuln scan clean + bound to the candidate image digest
    scan = release_evidence.get("scan", {}) if isinstance(release_evidence.get("scan"), dict) else {}
    if not scan:
        reasons.append("vulnerability scan evidence missing")
    else:
        if str(scan.get("status", "")).strip().lower() != "clean":
            reasons.append("vuln scan status %r is not clean (missing/failed scan)" % scan.get("status"))
        if _norm(str(scan.get("image_digest", ""))) != want_image:
            reasons.append("vuln scan image_digest != candidate image digest (scan not bound to the promoted artifact)")

    # (5) signatures + SBOM attestation verified
    sig = release_evidence.get("signatures", {}) if isinstance(release_evidence.get("signatures"), dict) else {}
    for key, label in (("image_verified", "image signature"),
                       ("chart_verified", "chart signature"),
                       ("sbom_attested", "SBOM attestation")):
        if not _truthy(sig.get(key)):
            reasons.append("%s not verified (%s=%r)" % (label, key, sig.get(key)))

    # (7) release identity is a real injected version, bound to the candidate digest
    ident = release_evidence.get("identity", {}) if isinstance(release_evidence.get("identity"), dict) else {}
    iv = str(ident.get("version", "")).strip()
    if iv == "" or iv in ("dev", "unknown"):
        reasons.append("release identity version %r is the un-injected fallback (dev/unknown)" % iv)
    if _norm(str(ident.get("image_digest", ""))) != want_image:
        reasons.append("release identity not bound to the candidate image digest")

    # contract verification: the decision's per-gate provenance must satisfy the
    # currently-required gate-contract versions (stale/obsolete evidence).
    gates = decision.get("gates", {}) if isinstance(decision.get("gates"), dict) else {}
    for g, want in require_contract.items():
        record = gates.get(g)
        got = record.get("gate_contract_version") if isinstance(record, dict) else None
        if got != str(want):
            reasons.append("%s: decision gate_contract_version %r != required %r (contract verification)"
                           % (g, got, want))
    return (not reasons), reasons


def _parse_contract(spec):
    out = {}
    if not spec:
        return out
    for item in spec.split(","):
        gate, _, version = item.partition("=")
        gate, version = gate.strip(), version.strip()
        if gate not in MANDATORY or gate in out or not version.isdecimal():
            raise ValueError("invalid contract requirement")
        out[gate] = version
    return out


def _release_evidence(args):
    """Assemble the release_evidence bundle from the verified promotion inputs.
    If --release-evidence-file is given it is authoritative; otherwise build it
    from the individual flags (what the promotion workflow passes)."""
    if args.release_evidence_file:
        with open(args.release_evidence_file, "r", encoding="utf-8") as fh:
            return json.load(fh)
    return {
        "ci": {"status": args.ci_status, "source_sha": args.ci_source_sha},
        "scan": {"status": args.scan_status, "image_digest": args.scan_image_digest},
        "signatures": {
            "image_verified": _truthy(args.image_sig_verified),
            "chart_verified": _truthy(args.chart_sig_verified),
            "sbom_attested": _truthy(args.sbom_attested),
        },
        "identity": {"version": args.identity_version, "image_digest": args.identity_image_digest},
    }


def main(argv=None):
    ap = argparse.ArgumentParser(description="Fail-closed promotion-authorization gate (decision + release-control)")
    ap.add_argument("--decision", required=True, help="qualification-decision.json")
    ap.add_argument("--promote-image", required=True, help="image digest about to be promoted")
    ap.add_argument("--promote-chart", required=True, help="chart digest about to be promoted")
    ap.add_argument("--promote-source-sha", default="", help="source SHA about to be promoted (must == candidate)")
    ap.add_argument("--authorization", default="", help="explicit owner-authorization assertion (must be non-empty)")
    ap.add_argument("--require-contract", default="",
                    help="comma list GATE=version; each gate's decision gate_contract_version must match")
    # Release-control evidence (the REAL verification result the promotion workflow
    # produces immediately before this gate). Either individual flags or a file.
    ap.add_argument("--release-evidence-file", default="", help="JSON bundle (ci/scan/signatures/identity)")
    ap.add_argument("--ci-status", default="", help="ci.yml run conclusion at the candidate SHA (success/...)")
    ap.add_argument("--ci-source-sha", default="", help="source SHA the green CI run was bound to")
    ap.add_argument("--scan-status", default="", help="image vuln-scan verdict (clean/...)")
    ap.add_argument("--scan-image-digest", default="", help="image digest the scan was run against")
    ap.add_argument("--image-sig-verified", default="", help="cosign verify of the image digest result")
    ap.add_argument("--chart-sig-verified", default="", help="cosign verify of the chart digest result")
    ap.add_argument("--sbom-attested", default="", help="cosign verify-attestation --type spdxjson result")
    ap.add_argument("--identity-version", default="", help="baked release version reported by the image")
    ap.add_argument("--identity-image-digest", default="", help="image digest the identity was read from")
    args = ap.parse_args(argv)

    try:
        with open(args.decision, "r", encoding="utf-8") as fh:
            decision = json.load(fh)
        release_evidence = _release_evidence(args)
    except (OSError, json.JSONDecodeError) as exc:
        print("consume-decision: cannot read inputs: %s" % exc, file=sys.stderr)
        return 3

    try:
        requirements = _parse_contract(args.require_contract)
    except ValueError as exc:
        print("consume-decision: REFUSED", exc, file=sys.stderr)
        return 2

    ok, reasons = evaluate(decision, args.promote_image, args.promote_chart,
                           args.authorization, requirements,
                           args.promote_source_sha, release_evidence)
    if ok:
        print("consume-decision: AUTHORIZED — qualified decision binds the exact artifacts to promote "
              "(image=%s chart=%s source=%s); CI/scan/signatures/identity verified; no rebuild."
              % (_norm(args.promote_image), _norm(args.promote_chart), args.promote_source_sha))
        return 0
    print("consume-decision: REFUSED promotion — %d reason(s):" % len(reasons), file=sys.stderr)
    for r in reasons:
        print("  - %s" % r, file=sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main())
