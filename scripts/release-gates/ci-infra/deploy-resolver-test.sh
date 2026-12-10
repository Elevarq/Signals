#!/usr/bin/env bash
# deploy-resolver-test.sh — regression for the #925 G4 Deployment resolver
# (resolve-candidate-deployment.sh). Exercises the REAL helper with a stubbed
# kubectl, covering: the actual chart-generated Deployment name; custom release
# names + fullname overrides; zero matches; multiple matches; wrong candidate
# image; and the successful rollout + readiness path (plus a readiness-failure
# negative and an ownership-mismatch negative). Run as CI job
# `deploy-resolver-selftest`. Spec: specifications/g4-deployment-resolution.md.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
helper="${here}/resolve-candidate-deployment.sh"
pass=0; fail=0
ok()   { echo "  OK  $1"; pass=$((pass + 1)); }
bad()  { echo "  FAIL $1"; fail=$((fail + 1)); }

work="$(mktemp -d)"; trap 'rm -rf "${work}"' EXIT

# A stub `kubectl`: `get deploy ... -o json` prints $FIXTURE; `rollout status`
# exits $ROLLOUT_RC; `wait` exits $WAIT_RC. Everything else exits 0.
stub="${work}/kubectl"
cat > "${stub}" <<'STUB'
#!/usr/bin/env bash
args="$*"
case "$args" in
  *"get deploy"*) cat "${FIXTURE}";;
  *"rollout status"*) exit "${ROLLOUT_RC:-0}";;
  *" wait "*|*"wait --for"*) exit "${WAIT_RC:-0}";;
  *) exit 0;;
esac
STUB
chmod +x "${stub}"
export KUBECTL="${stub}"
# shellcheck source=scripts/release-gates/ci-infra/resolve-candidate-deployment.sh
. "${helper}"

# Fixture builder: one Deployment item.
deploy_item() { # name instance managed_by rel_name rel_ns container image
  cat <<JSON
{"metadata":{"name":"$1","labels":{"app.kubernetes.io/name":"signals","app.kubernetes.io/instance":"$2","app.kubernetes.io/managed-by":"$3"},"annotations":{"meta.helm.sh/release-name":"$4","meta.helm.sh/release-namespace":"$5"}},"spec":{"template":{"spec":{"containers":[{"name":"$6","image":"$7"}]}}}}
JSON
}
list_json() { printf '{"items":[%s]}\n' "$1"; }

# 1) actual chart-generated Deployment name (<release>-signals).
export FIXTURE="${work}/f1.json"
list_json "$(deploy_item signals-signals signals Helm signals signals-g4 signals signals-candidate:g4)" > "${FIXTURE}"
out="$(resolve_candidate_deployment signals-g4 signals signals-candidate:g4)"; rc=$?
if [ "$rc" = 0 ] && [ "$out" = "signals-signals" ]; then ok "resolves actual chart name 'signals-signals'"; else bad "actual chart name (rc=$rc out='$out')"; fi

# 2) custom release name + fullname override — keyed on instance label, not a hardcoded name.
export FIXTURE="${work}/f2.json"
list_json "$(deploy_item acme-fullname-override acme Helm acme acme-ns signals signals-candidate:g4)" > "${FIXTURE}"
out="$(resolve_candidate_deployment acme-ns acme signals-candidate:g4)"; rc=$?
if [ "$rc" = 0 ] && [ "$out" = "acme-fullname-override" ]; then ok "resolves custom release + fullnameOverride"; else bad "custom release (rc=$rc out='$out')"; fi

# 3) zero matching Deployments -> fail, actionable.
export FIXTURE="${work}/f3.json"; list_json "" > "${FIXTURE}"
err="$(resolve_candidate_deployment signals-g4 signals signals-candidate:g4 2>&1 >/dev/null)"; rc=$?
if [ "$rc" != 0 ] && printf '%s' "$err" | grep -q "ZERO Deployments"; then ok "zero matches fails with actionable diagnostics"; else bad "zero matches (rc=$rc)"; fi

# 4) multiple matching Deployments -> fail, lists both.
export FIXTURE="${work}/f4.json"
list_json "$(deploy_item signals-signals signals Helm signals signals-g4 signals signals-candidate:g4),$(deploy_item signals-extra signals Helm signals signals-g4 signals signals-candidate:g4)" > "${FIXTURE}"
err="$(resolve_candidate_deployment signals-g4 signals signals-candidate:g4 2>&1 >/dev/null)"; rc=$?
if [ "$rc" != 0 ] && printf '%s' "$err" | grep -q "signals-extra" && printf '%s' "$err" | grep -qi "expected exactly 1"; then ok "multiple matches fails and lists candidates"; else bad "multiple matches (rc=$rc)"; fi

# 5) wrong candidate image -> fail.
export FIXTURE="${work}/f5.json"
list_json "$(deploy_item signals-signals signals Helm signals signals-g4 signals ghcr.io/elsewhere/signals:latest)" > "${FIXTURE}"
err="$(resolve_candidate_deployment signals-g4 signals signals-candidate:g4 2>&1 >/dev/null)"; rc=$?
if [ "$rc" != 0 ] && printf '%s' "$err" | grep -qi "expected the candidate"; then ok "wrong candidate image is rejected"; else bad "wrong image (rc=$rc)"; fi

# 6a) successful rollout + readiness assertions.
export FIXTURE="${work}/f6.json"
list_json "$(deploy_item signals-signals signals Helm signals signals-g4 signals signals-candidate:g4)" > "${FIXTURE}"
if ROLLOUT_RC=0 WAIT_RC=0 assert_deployment_ready signals-g4 signals signals-candidate:g4 >/dev/null 2>&1; then ok "assert_deployment_ready passes on healthy rollout + readiness"; else bad "ready-path should pass"; fi

# 6b) readiness failure -> assert_deployment_ready fails (gate stays red).
if ROLLOUT_RC=0 WAIT_RC=1 assert_deployment_ready signals-g4 signals signals-candidate:g4 >/dev/null 2>&1; then bad "readiness failure should NOT pass"; else ok "readiness failure fails the assertion"; fi

# 7) ownership mismatch (not managed by this Helm release) -> fail.
export FIXTURE="${work}/f7.json"
list_json "$(deploy_item signals-signals signals Kustomize signals signals-g4 signals signals-candidate:g4)" > "${FIXTURE}"
err="$(resolve_candidate_deployment signals-g4 signals signals-candidate:g4 2>&1 >/dev/null)"; rc=$?
if [ "$rc" != 0 ] && printf '%s' "$err" | grep -qi "not owned by Helm release"; then ok "non-Helm-owned Deployment is rejected"; else bad "ownership mismatch (rc=$rc)"; fi

# 8) TC-G4DR-09 (#927): leg-2's unreachable-target config must be daemon-valid AND
# production-safe — verify-full/verify-ca with a CA, and NO insecure-TLS override
# or weak sslmode. A weak sslmode would fail-loud at validation; the override
# would be a security exception the gate must not rely on.
pk8s="${here}/provision-k8s.sh"
if grep -q 'SIGNALS_ALLOW_INSECURE_PG_TLS' "${pk8s}"; then
  bad "leg-2 must NOT use the SIGNALS_ALLOW_INSECURE_PG_TLS override (#927); use verify-full + CA"
elif grep -Eq -- '--set[ =]+target\.sslmode=(disable|allow|prefer|require)' "${pk8s}"; then
  bad "leg-2 sets a weak sslmode (daemon fail-loud at validation, #927); use verify-full + CA"
elif grep -Eq -- '--set[ =]+target\.sslmode=verify-(full|ca)' "${pk8s}" && grep -Eq -- '--set[ =]+target\.sslRootCertFile=' "${pk8s}"; then
  ok "leg-2 uses production-safe verify-full/verify-ca + sslRootCertFile, no override"
else
  bad "leg-2 must configure verify-full/verify-ca + sslRootCertFile (#927)"
fi

# 9) TC-G4DR-10 (#929/#930): G4-JKL must resolve exports via the SHARED production
# resolver (jkl_resolve_export.py) — not a filename-name pattern, and not a
# reimplemented equivalent. Behavioural coverage of the resolver itself is the
# dedicated CI job `jkl-export-match-selftest`; this asserts the gate wires to it.
jkl="${here}/provision-jkl.sh"
if grep -Eq -- '\*\$\{?(1|t)\}?\*\.zip' "${jkl}"; then
  bad "provision-jkl.sh matches exports by target-name-in-filename (#929); use jkl_resolve_export.py"
elif grep -q 'jkl_resolve_export.py' "${jkl}" && [ -f "${here}/jkl_resolve_export.py" ]; then
  ok "provision-jkl.sh resolves exports via the shared jkl_resolve_export.py (no reimplementation)"
else
  bad "provision-jkl.sh must call the shared jkl_resolve_export.py (#930)"
fi

# 10) TC-G4DR-13 (#932/#933): provision-jkl.sh chowns exportdir to the signals uid,
# so the runner cannot delete its contents — clearing between phases MUST go through
# the shared fenced function clear_qualification_exports (NOT a bare rm, NOT an
# inline sudo rm). Behavioural coverage of the function (fence refusals + the
# permission defect/fix on hosted Linux) is the CI job jkl-clear-exports-selftest;
# this asserts the gate wires to the shared function and never bare-rm's the dir.
if grep -Eq -- '^[[:space:]]*(sudo )?rm (-f )?"\$\{exportdir\}"' "${jkl}"; then
  bad "provision-jkl.sh clears exportdir with an inline rm (#933); use clear_qualification_exports"
elif grep -q 'clear_qualification_exports "${exportdir}"' "${jkl}" && [ -f "${here}/jkl-clear-exports.sh" ]; then
  ok "provision-jkl.sh clears exportdir via the shared fenced clear_qualification_exports (#933)"
else
  bad "provision-jkl.sh must clear exportdir via the shared clear_qualification_exports (#933)"
fi

echo "DEPLOY-RESOLVER SELFTEST: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
