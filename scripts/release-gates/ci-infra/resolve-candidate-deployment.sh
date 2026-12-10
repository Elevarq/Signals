#!/usr/bin/env bash
# resolve-candidate-deployment.sh — resolve THE Deployment created by a Helm
# release of the Signals chart, with explicit single-match + ownership + image
# assertions, so a G4 provisioning assertion can never query a wrong/hardcoded
# resource name again (#925). The chart names the Deployment `<release>-signals`
# (templates/deployment.yaml: `{{ .Release.Name }}-signals`, labels
# `app.kubernetes.io/name: signals` + `app.kubernetes.io/instance: <release>`),
# so a hardcoded `deploy/signals` is wrong for the default release `signals`
# (actual: `signals-signals`).
#
# Functions (source this file):
#   resolve_candidate_deployment <ns> <release> <expected_image>
#     Prints the resolved Deployment name on stdout; non-zero + actionable stderr
#     if zero or >1 match, if the match is not owned by <release> in <ns>, or if
#     its `signals` container does not run <expected_image>.
#   assert_deployment_ready <ns> <release> <expected_image>
#     Resolves, then asserts `rollout status` + `wait --for=condition=available`
#     on the RESOLVED name. Non-zero on any failure.
#
# `kubectl` is invoked through ${KUBECTL:-kubectl} so the regression selftest can
# stub it. No jq dependency (python3 parses the JSON).
set -uo pipefail

KUBECTL="${KUBECTL:-kubectl}"

# resolve_candidate_deployment <ns> <release> <expected_image> -> name on stdout
resolve_candidate_deployment() {
  local ns="$1" release="$2" expected_image="$3" json
  json="$("${KUBECTL}" -n "${ns}" get deploy \
    -l "app.kubernetes.io/name=signals,app.kubernetes.io/instance=${release}" \
    -o json 2>/dev/null)" || { echo "resolve: 'kubectl get deploy' failed (ns=${ns}, release=${release})" >&2; return 1; }
  RESOLVE_NS="${ns}" RESOLVE_RELEASE="${release}" RESOLVE_IMAGE="${expected_image}" RESOLVE_JSON="${json}" \
    python3 <<'PY'
import json, os, sys
ns = os.environ["RESOLVE_NS"]; rel = os.environ["RESOLVE_RELEASE"]; want = os.environ["RESOLVE_IMAGE"]
sel = "app.kubernetes.io/name=signals,app.kubernetes.io/instance=%s" % rel
try:
    doc = json.loads(os.environ.get("RESOLVE_JSON", ""))
except Exception as e:
    print("resolve: could not parse 'kubectl get deploy -o json' (%s)" % e, file=sys.stderr); sys.exit(1)
items = doc.get("items", []) if isinstance(doc, dict) else []
if len(items) == 0:
    print("resolve: ZERO Deployments match selector {%s} in ns=%s.\n"
          "  The Helm release '%s' did not create the expected Signals Deployment, or the\n"
          "  chart labels changed. Inspect: kubectl -n %s get deploy --show-labels"
          % (sel, ns, rel, ns), file=sys.stderr)
    sys.exit(2)
if len(items) > 1:
    names = ", ".join(sorted(i.get("metadata", {}).get("name", "<noname>") for i in items))
    print("resolve: %d Deployments match selector {%s} in ns=%s (expected exactly 1): %s.\n"
          "  Refusing an ambiguous match. Inspect: kubectl -n %s get deploy -l '%s'"
          % (len(items), sel, ns, names, ns, sel), file=sys.stderr)
    sys.exit(3)
d = items[0]
md = d.get("metadata", {}); name = md.get("name", "")
ann = md.get("annotations", {}) or {}; lab = md.get("labels", {}) or {}
# Ownership: the Deployment must be managed by THIS Helm release in THIS namespace.
if lab.get("app.kubernetes.io/managed-by") != "Helm" \
   or ann.get("meta.helm.sh/release-name") != rel \
   or ann.get("meta.helm.sh/release-namespace") != ns:
    print("resolve: Deployment '%s' is not owned by Helm release '%s' in ns=%s "
          "(managed-by=%r release-name=%r release-namespace=%r). Refusing."
          % (name, rel, ns, lab.get("app.kubernetes.io/managed-by"),
             ann.get("meta.helm.sh/release-name"), ann.get("meta.helm.sh/release-namespace")),
          file=sys.stderr)
    sys.exit(4)
# Candidate image: the `signals` container must run the intended candidate image.
conts = (d.get("spec", {}).get("template", {}).get("spec", {}) or {}).get("containers", []) or []
sig = next((c for c in conts if c.get("name") == "signals"), None)
if sig is None:
    print("resolve: Deployment '%s' has no container named 'signals' (got: %s)"
          % (name, ", ".join(c.get("name", "?") for c in conts)), file=sys.stderr)
    sys.exit(5)
if sig.get("image") != want:
    print("resolve: Deployment '%s' container 'signals' runs image %r, expected the candidate %r.\n"
          "  The gate must qualify the EXACT candidate image." % (name, sig.get("image"), want),
          file=sys.stderr)
    sys.exit(6)
print(name)
PY
}

# assert_deployment_ready <ns> <release> <expected_image>
assert_deployment_ready() {
  local ns="$1" release="$2" expected_image="$3" name
  name="$(resolve_candidate_deployment "${ns}" "${release}" "${expected_image}")" || return $?
  echo "G4 K8s: resolved candidate Deployment '${name}' (release=${release}, ns=${ns}, image=${expected_image})"
  "${KUBECTL}" -n "${ns}" rollout status "deploy/${name}" --timeout 120s || return $?
  "${KUBECTL}" -n "${ns}" wait --for=condition=available "deploy/${name}" --timeout 120s || return $?
}
