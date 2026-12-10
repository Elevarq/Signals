#!/usr/bin/env bash
#
# authorize-publication.sh — the SINGLE fail-closed authorization gate every
# customer-facing publication (image, Helm chart, binaries, GitHub release,
# Docker Hub mirror) MUST pass immediately before it distributes an artifact
# (#899, owner decision APPROVED). It encodes the consolidated release contract:
# artifacts are built once, qualified at their exact immutable digests, and only
# then promoted — never rebuilt, never substituted, never published on a
# source-SHA signal alone. See docs/release/acceptance-contract.md
# "Single authoritative release process (RSR)".
#
# It is a PURE VERIFIER: it distributes nothing. It reads the qualification
# evidence + the artifact inventory + the publication request and exits 0 ONLY
# when every binding holds; otherwise it exits non-zero and the caller must NOT
# publish. Designed to be unit-tested (tests/release_authorization_test.go) and
# invoked from the staged promote job.
#
# Inputs (env):
#   RELEASE_VERSION        real SemVer, e.g. 2.0.0-beta.4 (no leading v)
#   SOURCE_SHA             the approved main commit the release is built from
#   CANDIDATE_IMAGE_DIGEST ghcr.io/elevarq/signals@sha256:<64hex> (pinned)
#   PUBLISH_DIGEST         the digest the caller is about to publish (MUST equal CANDIDATE)
#   QUALIFICATION_EVIDENCE path to the qualification result JSON (see schema below)
#   ARTIFACT_INVENTORY     path to the built-once artifact inventory JSON
#   OWNER_APPROVED         "true" only when the owner-gated environment released it
#   CHANNEL                one of: beta | rc | ga   (derived from RELEASE_VERSION if unset)
#   MOVE_LATEST            "true" iff the caller intends to move latest/stable
#
# QUALIFICATION_EVIDENCE JSON (fail closed on any missing/mismatched field):
#   { "source_sha": "...", "release_version": "...",
#     "image_digest": "...@sha256:...",
#     "gates": {"G1":"success",...,"G6":"success"},
#     "artifacts": [ {"name":"image","digest":"...@sha256:..."},
#                    {"name":"chart","digest":"sha256:..."},
#                    {"name":"binary:linux-amd64","sha256":"..."}, ... ] }
# ARTIFACT_INVENTORY JSON: { "artifacts": [ {"name":"...","digest|sha256":"..."}, ... ] }
#
# Exit 0 = authorized to publish EXACTLY these artifacts on this channel.
# Non-zero = REJECT; the caller must publish nothing.

set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"

reject() { echo "AUTHORIZE: REJECT — $*" >&2; exit 1; }

# 1) Required inputs must all be present (fail closed on an incomplete request).
for v in RELEASE_VERSION SOURCE_SHA CANDIDATE_IMAGE_DIGEST PUBLISH_DIGEST \
         QUALIFICATION_EVIDENCE ARTIFACT_INVENTORY OWNER_APPROVED; do
  eval "val=\${$v:-}"
  [ -n "${val}" ] || reject "required input ${v} is empty/unset"
done

# 2) The candidate + publish digests must be pinned, and MUST be identical:
#    the digest qualified == the digest promoted (no rebuild, no substitution).
bash "${here}/validate-digest.sh" "${CANDIDATE_IMAGE_DIGEST}" image \
  || reject "CANDIDATE_IMAGE_DIGEST not a pinned @sha256 digest"
[ "${PUBLISH_DIGEST}" = "${CANDIDATE_IMAGE_DIGEST}" ] \
  || reject "PUBLISH_DIGEST (${PUBLISH_DIGEST}) != qualified CANDIDATE_IMAGE_DIGEST (${CANDIDATE_IMAGE_DIGEST}) — rebuild/substitution refused"

# 3) Owner approval is mandatory (set only by the owner-gated environment).
[ "${OWNER_APPROVED}" = "true" ] \
  || reject "OWNER_APPROVED != true — customer-facing publication requires explicit owner approval"

# 4) Evidence + inventory files must exist and parse.
[ -f "${QUALIFICATION_EVIDENCE}" ] || reject "qualification evidence file not found: ${QUALIFICATION_EVIDENCE}"
[ -f "${ARTIFACT_INVENTORY}" ]     || reject "artifact inventory file not found: ${ARTIFACT_INVENTORY}"

# 5) Channel: derive from the version if not supplied; prereleases may NEVER move latest/stable.
chan="${CHANNEL:-}"
if [ -z "${chan}" ]; then
  case "${RELEASE_VERSION}" in
    *-beta*) chan=beta ;;
    *-rc*)   chan=rc ;;
    *-*)     chan=beta ;;   # any other prerelease suffix is non-GA
    *)       chan=ga ;;
  esac
fi
if [ "${chan}" != "ga" ] && [ "${MOVE_LATEST:-false}" = "true" ]; then
  reject "channel=${chan} (prerelease) must not move latest/stable (MOVE_LATEST=true refused)"
fi

# 6) The binding checks: evidence must bind to THIS source SHA, version, exact
#    image digest, all G1-G6 gates success, and cover every inventory artifact.
#    A source-only-green CI run (no qualification evidence binding the digest)
#    cannot satisfy this. jq is present on CI runners.
AUTHZ_EVIDENCE="${QUALIFICATION_EVIDENCE}" AUTHZ_INVENTORY="${ARTIFACT_INVENTORY}" \
AUTHZ_SHA="${SOURCE_SHA}" AUTHZ_VERSION="${RELEASE_VERSION}" AUTHZ_DIGEST="${CANDIDATE_IMAGE_DIGEST}" \
python3 - <<'PY' || reject "qualification evidence does not bind to {source_sha, release_version, image_digest, full artifact inventory, all gates success}"
import os, json, sys
ev = json.load(open(os.environ["AUTHZ_EVIDENCE"]))
inv = json.load(open(os.environ["AUTHZ_INVENTORY"]))
errs = []
if ev.get("source_sha") != os.environ["AUTHZ_SHA"]: errs.append("source_sha mismatch")
if ev.get("release_version") != os.environ["AUTHZ_VERSION"]: errs.append("release_version mismatch")
if ev.get("image_digest") != os.environ["AUTHZ_DIGEST"]: errs.append("image_digest mismatch")
gates = ev.get("gates", {})
need = ["G1", "G2", "G3", "G4", "G5", "G6"]
if not all(gates.get(g) == "success" for g in need):
    errs.append("not all G1-G6 gates success: " + json.dumps(gates))
# Every built artifact must have a matching qualified evidence entry (by name +
# digest/sha256). A missing or mismatched artifact fails closed.
def key(a): return (a.get("name"), a.get("digest") or a.get("sha256"))
ev_arts = {key(a) for a in ev.get("artifacts", [])}
inv_arts = [a for a in inv.get("artifacts", [])]
if not inv_arts:
    errs.append("artifact inventory is empty")
for a in inv_arts:
    if key(a) not in ev_arts:
        errs.append("inventory artifact not qualified: " + json.dumps(a))
if errs:
    print("BINDING ERRORS: " + "; ".join(errs), file=sys.stderr)
    sys.exit(1)
print("binding OK")
PY

echo "AUTHORIZE: OK — version=${RELEASE_VERSION} channel=${chan} digest=${CANDIDATE_IMAGE_DIGEST}"
echo "AUTHORIZE: qualified==promoted, owner-approved, every inventory artifact qualified; publication authorized."
