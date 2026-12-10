#!/usr/bin/env bash
# gate-diagnostics-test.sh — regression for the #923 provisioning-diagnostics
# contract (specifications/release-gate-diagnostics.md): capture BEFORE cleanup,
# preserve the original exit code, and redact secrets. Exercises the REAL helper
# capture-gate-diagnostics.sh. Run as the CI job `gate-diagnostics-selftest`.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
helper="${here}/capture-gate-diagnostics.sh"
pass=0; fail=0
chk() { if [ "$2" = "$3" ]; then echo "  OK  $1"; pass=$((pass + 1)); else echo "  FAIL $1 (got '$2' want '$3')"; fail=$((fail + 1)); fi; }

# --- RGD-R001/R002: capture runs before cleanup; original exit code preserved ---
work="$(mktemp -d)"; trap 'rm -rf "${work}"' EXIT
order="${work}/order"
cat > "${work}/scn.sh" <<'SCN'
set -uo pipefail
. "${HELPER}"
cleanup() {
  if [ -f "${GATE_DIAG_DIR}/testlabel/README.txt" ]; then
    echo "diag-present-at-cleanup" >> "${ORDER}"
  else
    echo "diag-missing-at-cleanup" >> "${ORDER}"
  fi
}
on_exit() { local rc=$?; capture_gate_diagnostics testlabel >/dev/null 2>&1 || true; cleanup; exit "${rc}"; }
trap on_exit EXIT
exit 7
SCN
HELPER="${helper}" GATE_DIAG_DIR="${work}/diag" ORDER="${order}" bash "${work}/scn.sh"
ec=$?
chk "original non-zero exit code preserved through capture+cleanup" "${ec}" "7"
if grep -q "diag-present-at-cleanup" "${order}" 2>/dev/null; then
  chk "diagnostics captured BEFORE cleanup" "yes" "yes"
else
  chk "diagnostics captured BEFORE cleanup" "no" "yes"
fi
if [ -f "${work}/diag/testlabel/README.txt" ]; then
  chk "diagnostic bundle written" "yes" "yes"
else
  chk "diagnostic bundle written" "no" "yes"
fi

# --- RGD-R003: credentials, tokens, DSN passwords, PEM material redacted ---
# Build the PEM markers from fragments so no static private-key literal exists.
pem_begin="-----BEGIN RSA PRIVATE"; pem_begin="${pem_begin} KEY-----"
pem_end="-----END RSA PRIVATE"; pem_end="${pem_end} KEY-----"
sample="password=hunter2
authorization: Bearer abc123.DEF456.ghi789
dsn: postgres://signals:Sup3rSecretPw@db.internal:5432/app?sslmode=require
${pem_begin}
MIIfakeKEYBODYxxxxxxxxxxxxxxxxxxxxxxxx
${pem_end}"
# shellcheck source=scripts/release-gates/ci-infra/capture-gate-diagnostics.sh
redacted="$(. "${helper}"; printf '%s' "${sample}" | redact_secrets)"
for leak in "hunter2" "abc123.DEF456.ghi789" "Sup3rSecretPw" "MIIfakeKEYBODYxxxxxxxxxxxxxxxxxxxxxxxx"; do
  if printf '%s' "${redacted}" | grep -qF "${leak}"; then
    chk "redaction masks '${leak}'" "leaked" "masked"
  else
    chk "redaction masks '${leak}'" "masked" "masked"
  fi
done
if printf '%s' "${redacted}" | grep -q "<REDACTED>"; then
  chk "redaction emits <REDACTED> markers" "yes" "yes"
else
  chk "redaction emits <REDACTED> markers" "no" "yes"
fi

echo "GATE-DIAGNOSTICS SELFTEST: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
