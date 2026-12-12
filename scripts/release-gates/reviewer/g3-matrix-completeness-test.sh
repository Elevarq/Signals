#!/usr/bin/env bash
# g3-matrix-completeness-test.sh — behavioural regression for the G3 completeness
# control (#962/#963 / acceptance-contract). The independent gate g3-matrix.sh MUST
# require EVERY authoritative leg in g3-expected.json and FAIL CLOSED, naming the
# exact config, when a mandatory configuration silently produces no evidence — so a
# producer that skips a leg (the candidate #8 singlestore/clickhouse gaps) can never
# be reported as a pass. This drives the REAL g3-matrix.sh; it does not reimplement
# the control. The unrelated offline go-test preamble is shimmed to exit 0 so the
# test isolates the completeness loop (the part under regression).
#
# Run as CI job `g3-matrix-completeness-selftest`.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
root="$(git -C "${here}" rev-parse --show-toplevel)"
MATRIX="${root}/scripts/release-gates/g3-matrix.sh"
EXP="${root}/scripts/release-gates/reviewer/g3-expected.json"
pass=0; fail=0
ok()  { echo "  OK  $1"; pass=$((pass + 1)); }
bad() { echo "  FAIL $1"; fail=$((fail + 1)); }
[ -f "${MATRIX}" ] && [ -f "${EXP}" ] || { echo "g3-matrix.sh / g3-expected.json missing"; exit 1; }

work="$(mktemp -d)"; trap 'rm -rf "${work}" 2>/dev/null || true' EXIT

# Shim `go` so the offline-policy preamble (go test ./tests ...) is a no-op; every
# other `go` invocation passes through. This keeps the regression to the COMPLETENESS
# loop without running the whole unit suite.
mkdir -p "${work}/bin"
real_go="$(command -v go || echo /usr/bin/go)"
cat > "${work}/bin/go" <<EOF
#!/bin/sh
[ "\$1" = test ] && exit 0
exec "${real_go}" "\$@"
EOF
chmod +x "${work}/bin/go"

# The authoritative leg set (minus _provenance). Portable (no mapfile: macOS bash 3.2).
LEGS=()
while IFS= read -r k; do [ -n "${k}" ] && LEGS+=("${k}"); done < <(python3 -c 'import json,sys;[print(k) for k in json.load(open(sys.argv[1])) if not k.startswith("_")]' "${EXP}")
[ "${#LEGS[@]}" -ge 24 ] || bad "g3-expected.json lists ${#LEGS[@]} legs (<24 authoritative)"

runmatrix() { # <evidence-dir> -> prints output, returns g3-matrix exit code
  PATH="${work}/bin:${PATH}" \
  CANDIDATE_IMAGE_DIGEST="ghcr.io/elevarq/signals@sha256:$(printf 'd%.0s' $(seq 1 64))" \
  G3_EVIDENCE_DIR="$1" \
  SIGNALS_EXPECTED_SIGNING_PUBKEY="$(printf 'a%.0s' $(seq 1 64))" \
  G3_QUAL_PUBKEY="$(printf 'b%.0s' $(seq 1 64))" \
  bash "${MATRIX}" 2>&1
}

# CASE 1: one mandatory config (clickhouse:24.8, a candidate #8 silent gap) produces
# NO evidence; all other leg dirs exist. G3 MUST fail closed naming that exact leg.
ev1="${work}/ev1"; mkdir -p "${ev1}"
MISSING="clickhouse:24.8"
for leg in "${LEGS[@]}"; do
  [ "${leg}" = "${MISSING}" ] && continue
  mkdir -p "${ev1}/${leg/:/-}"      # present but empty -> rejected for its own reason
done
out1="$(runmatrix "${ev1}")"; rc1=$?
if [ "${rc1}" != 0 ] && printf '%s' "${out1}" | grep -qF "MISSING evidence for required leg ${MISSING}"; then
  ok "silently-absent mandatory leg ${MISSING} -> G3 REJECT naming the exact config + non-zero"
else
  bad "G3 did not fail-closed naming the absent leg ${MISSING} (rc=${rc1})"
fi

# CASE 2: singlestore:9.1 (the other candidate #8 gap) absent -> named + fail closed.
ev2="${work}/ev2"; mkdir -p "${ev2}"
MISSING2="singlestore:9.1"
for leg in "${LEGS[@]}"; do
  [ "${leg}" = "${MISSING2}" ] && continue
  mkdir -p "${ev2}/${leg/:/-}"
done
out2="$(runmatrix "${ev2}")"; rc2=$?
if [ "${rc2}" != 0 ] && printf '%s' "${out2}" | grep -qF "MISSING evidence for required leg ${MISSING2}"; then
  ok "silently-absent mandatory leg ${MISSING2} -> G3 REJECT naming the exact config + non-zero"
else
  bad "G3 did not fail-closed naming the absent leg ${MISSING2} (rc=${rc2})"
fi

# CASE 3 (positive control): the control must iterate the AUTHORITATIVE expected set,
# not the produced dirs — so an EMPTY evidence dir rejects EVERY one of the >=24 legs.
ev3="${work}/ev3"; mkdir -p "${ev3}"
out3="$(runmatrix "${ev3}")"; rc3=$?
missing_named="$(printf '%s' "${out3}" | grep -c 'MISSING evidence for required leg')"
if [ "${rc3}" != 0 ] && [ "${missing_named}" -ge 24 ]; then
  ok "empty evidence -> all ${missing_named} authoritative legs rejected (verifier requires the full set, not the producer's output)"
else
  bad "empty evidence did not reject all >=24 authoritative legs (named=${missing_named}, rc=${rc3})"
fi

echo "G3-MATRIX-COMPLETENESS TEST: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
