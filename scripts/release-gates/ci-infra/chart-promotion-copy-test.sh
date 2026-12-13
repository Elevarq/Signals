#!/usr/bin/env bash
# chart-promotion-copy-test.sh — BEHAVIORAL regression (#1002) that the promotion
# workflow publishes the qualified OCI helm chart BY DIGEST (ORAS copy), preserving the
# exact manifest digest, rather than `helm push` (which re-ingests a .tgz and only
# preserves the digest if the bytes are byte-identical to the qualified staged chart).
#
# This is NOT a structural/authorization check. It stands up a REAL local OCI registry
# and exercises the REAL tools (helm, oras, cosign) end to end:
#   (3) reproduce the defect: the promoter's `helm push` of a release-artifact .tgz that
#       is NOT byte-identical to the qualified staged chart lands a DIFFERENT OCI manifest
#       digest at the customer repo than the qualified one. (helm push itself is
#       deterministic for identical bytes — verified — so the defect is that the pushed
#       .tgz is not the qualified artifact; copy-by-digest is the only faithful publish.)
#   (4) `oras cp <src>@<digest> <dst>:<ver>` preserves the EXACT qualified manifest digest;
#   (8) recovery/idempotency: oras cp OVERWRITES a wrong destination tag (the current
#       partial-publication state) with the correct qualified digest, repeatably;
#   (5) Helm can consume the copied chart, and a destination cosign signature over the
#       preserved digest verifies — signatures/artifacts remain verifiable at the dest.
#
# Requires: docker, helm, oras, cosign. Starts + tears down its own registry.
# Run as the mandatory CI job `chart-promotion-copy-selftest`. Fail-loud.
set -uo pipefail
for t in docker helm oras cosign; do command -v "$t" >/dev/null || { echo "MISSING tool: $t"; exit 1; }; done

PORT=15000; REG="localhost:${PORT}"; CNAME="chart-promo-copy-reg-$$"
WORK="$(mktemp -d)"
cleanup() { docker rm -f "${CNAME}" >/dev/null 2>&1 || true; rm -rf "${WORK}"; }
trap cleanup EXIT
pass=0; fail=0
ok()  { echo "  OK  $1"; pass=$((pass + 1)); }
bad() { echo "  FAIL $1"; fail=$((fail + 1)); }
digest_of() { oras manifest fetch --plain-http --descriptor "$1" 2>/dev/null | python3 -c 'import json,sys;print(json.load(sys.stdin)["digest"])'; }

docker rm -f "${CNAME}" >/dev/null 2>&1 || true
docker run -d --name "${CNAME}" -p "${PORT}:5000" registry:2 >/dev/null 2>&1 || { echo "registry start failed"; exit 1; }
for _ in $(seq 1 30); do curl -fsS "http://${REG}/v2/" >/dev/null 2>&1 && break; sleep 1; done

cd "${WORK}" || { echo "cannot enter work dir"; exit 1; }
helm create demo >/dev/null 2>&1

echo "== #1002 behavioural chart copy-by-digest regression (real registry + helm + oras + cosign) =="

# The QUALIFIED chart: package it and push to 'staging' (mirrors charts-staging). Record its digest.
helm package demo >/dev/null 2>&1   # demo-0.1.0.tgz (the qualified bytes)
QUAL="$(helm push demo-0.1.0.tgz "oci://${REG}/staging" --plain-http 2>&1 | grep -oE 'sha256:[0-9a-f]{64}' | head -1)"
[ -n "${QUAL}" ] || { echo "could not push qualified chart"; exit 1; }
echo "  (qualified staging digest: ${QUAL})"

# (3) DEFECT: the promoter's old path `helm push`-ed a release-artifact .tgz that is NOT
# byte-identical to the qualified staged chart (different build packaging) -> a DIFFERENT
# customer digest. Model that by repackaging a chart with altered bytes, then pushing it.
printf '\n# promotion-defect: release-artifact repackaged, not the qualified bytes\n' >> demo/values.yaml
helm package demo >/dev/null 2>&1   # demo-0.1.0.tgz re-made, now different bytes than QUAL
WRONG="$(helm push demo-0.1.0.tgz "oci://${REG}/customer" --plain-http 2>&1 | grep -oE 'sha256:[0-9a-f]{64}' | head -1)"
if [ -n "${WRONG}" ] && [ "${WRONG}" != "${QUAL}" ]; then
  ok "reproduced: helm push of a non-identical release-artifact -> customer digest ${WRONG:0:19} != qualified ${QUAL:0:19}"
else
  bad "could not reproduce the helm-push digest mismatch (WRONG=${WRONG})"
fi

# customer/demo:0.1.0 now resolves to the WRONG digest — the partial-publication state.
pre="$(digest_of "${REG}/customer/demo:0.1.0")"
if [ "${pre}" = "${WRONG}" ]; then
  ok "customer tag initially holds the WRONG (repackaged) digest (partial-publication state)"
else
  bad "unexpected initial customer digest ${pre}"
fi

# (4)+(8) ORAS copy-by-digest OVERWRITES the wrong tag with the EXACT qualified digest,
# repeatably (run it twice — idempotent recovery from the partial-publication state).
oras cp "${REG}/staging/demo@${QUAL}" "${REG}/customer/demo:0.1.0" --from-plain-http --to-plain-http >/dev/null 2>&1
oras cp "${REG}/staging/demo@${QUAL}" "${REG}/customer/demo:0.1.0" --from-plain-http --to-plain-http >/dev/null 2>&1
got="$(digest_of "${REG}/customer/demo:0.1.0")"
if [ "${got}" = "${QUAL}" ]; then
  ok "oras cp preserved the EXACT qualified digest + overwrote the wrong tag (idempotent recovery)"
else
  bad "oras cp destination digest ${got} != qualified ${QUAL}"
fi

# (5a) Helm can consume the copied chart (destination tag is the version).
pulled="$(helm pull "oci://${REG}/customer/demo" --version 0.1.0 --plain-http 2>&1 | grep -oE 'sha256:[0-9a-f]{64}' | head -1)"
if [ "${pulled}" = "${QUAL}" ]; then ok "helm consumes the copied chart; pulled digest == qualified"; else bad "helm pull digest ${pulled} != qualified ${QUAL}"; fi

# (5b) A destination cosign signature over the preserved digest verifies (signatures
# remain verifiable at the destination, mirroring the promoter's destination signing).
# cosign v3 keyed sign/verify needs NO tlog flags — keyed signing does not touch Rekor.
export COSIGN_PASSWORD=""
cosign generate-key-pair >/dev/null 2>&1
if cosign sign --key cosign.key --allow-insecure-registry --yes "${REG}/customer/demo@${QUAL}" >/dev/null 2>&1 \
   && cosign verify --key cosign.pub --allow-insecure-registry "${REG}/customer/demo@${QUAL}" >/dev/null 2>&1; then
  ok "destination cosign signature over the preserved digest verifies (signatures verifiable at destination)"
else
  bad "destination cosign sign/verify over the preserved digest failed"
fi

echo "CHART PROMOTION COPY REGRESSION: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
