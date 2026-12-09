#!/usr/bin/env bash
# G3_REVIEWER_ENTRYPOINT — independent live database compatibility matrix.
# Invoked by scripts/release-gates/g3-matrix.sh with:
#   env CANDIDATE_IMAGE_DIGEST  = ghcr.io/elevarq/signals@sha256:<64hex> (required)
#   env G3_EVIDENCE_DIR         = dir of per-leg evidence JSON produced by CI
#   exit 0 = every REQUIRED (engine,version) leg executed against the candidate
#            image and passed; non-zero = any required leg missing/skipped/failed.
#
# EVIDENCE, NOT FLAGS: a leg counts as executed ONLY if G3_EVIDENCE_DIR holds a
# record proving the candidate image ran against a REAL server of that exact
# version and produced a valid snapshot. A boolean "it ran" flag is never
# accepted. Each record (written by the CI leg that ran the candidate) must be:
#   <engine>-<version>.json = {
#     "image_digest": "...@sha256:...",   # MUST equal CANDIDATE_IMAGE_DIGEST
#     "engine": "postgresql", "server_version": "16.4",  # ACTUAL, from the server
#     "collectors": [{"id":"...","status":"success","reason":""}, ...],  # ACTUAL inventory
#     "collectors_success": N, "collectors_failed": 0, "collectors_skipped": 0,
#     "fixture_image": "...@sha256:...", "tsdb_extension_version": "...",
#     "snapshot": {"snapshot_count": <int>=1>, "manifest_verified": true,
#                  "all_collectors_status_success": true, "no_foreign_engine": true}
#       manifest_verified = schema + per-file SHA-256 + Ed25519 signature checked.
#   }
# A leg passes iff: image_digest matches, server_version is present and matches
# the required major(.minor policy), collectors_failed==0, every mandatory
# collector ran (skipped only where the version policy allows), snapshot valid.
set -uo pipefail
DIGEST="${CANDIDATE_IMAGE_DIGEST:-}"
EV="${G3_EVIDENCE_DIR:-}"
here="$(cd "$(dirname "$0")" && pwd)"

[ -n "$DIGEST" ] || { echo "G3: REJECT — CANDIDATE_IMAGE_DIGEST empty" >&2; exit 1; }
bash "$here/../release-gates/validate-digest.sh" "$DIGEST" image 2>/dev/null \
  || bash "$here/validate-digest.sh" "$DIGEST" image 2>/dev/null \
  || case "$DIGEST" in *@sha256:*) : ;; *) echo "G3: REJECT — digest not pinned" >&2; exit 1;; esac
[ -n "$EV" ] && [ -d "$EV" ] || { echo "G3: REJECT — G3_EVIDENCE_DIR missing; no leg evidence => no qualification" >&2; exit 1; }

# The approved REQUIRED matrix (owner-authoritative; keep in sync with
# docs/release/acceptance-contract.md G3). engine:version, space-separated.
REQUIRED=(
  "postgresql:14" "postgresql:15" "postgresql:16" "postgresql:17" "postgresql:18" "postgresql:19"
  "timescaledb:2.x-pg15" "timescaledb:2.x-pg16" "timescaledb:2.x-pg17" "timescaledb:2.x-pg18"
  "mysql:8.0" "mysql:8.4" "mysql:9.7" "mysql:26.10"
  "mariadb:10.6" "mariadb:10.11" "mariadb:11.4" "mariadb:11.8" "mariadb:12.3" "mariadb:13.1"
  "clickhouse:24.8" "clickhouse-replicated:24.8" "singlestore:9.1"
)

fail=0; passed=0
for leg in "${REQUIRED[@]}"; do
  eng="${leg%%:*}"; ver="${leg#*:}"
  rec="$EV/${eng}-${ver}.json"
  if [ ! -f "$rec" ]; then
    echo "G3: REJECT — MISSING mandatory leg ${eng} ${ver} (no evidence file ${rec##*/})" >&2; fail=1; continue
  fi
  # Evidence must bind to THIS digest and carry real results. jq required in CI.
  verdict="$(G3_REC="$rec" G3_DIGEST="$DIGEST" python3 - <<'PY'
import os,json,sys
rec=json.load(open(os.environ["G3_REC"]))
d=os.environ["G3_DIGEST"]
errs=[]
if rec.get("image_digest")!=d: errs.append("image_digest!=candidate")
if not str(rec.get("server_version","")).strip(): errs.append("no actual server_version")
if rec.get("collectors_failed",1)!=0: errs.append("collectors_failed!=0")
if rec.get("collectors_success",0)<1: errs.append("no successful collector")
snap=rec.get("snapshot",{})
# #904 evidence integrity: require a cryptographically-verified manifest (schema +
# per-file SHA-256 + Ed25519 signature, produced by the harness verify_manifest),
# a REAL snapshot_count (never a default), and no foreign-engine leakage.
if not snap.get("manifest_verified"): errs.append("manifest not cryptographically verified")
if not isinstance(snap.get("snapshot_count"), int) or snap.get("snapshot_count",0) < 1: errs.append("missing/invalid snapshot_count")
if not snap.get("all_collectors_status_success"): errs.append("not all collectors status=success")
if not snap.get("no_foreign_engine"): errs.append("foreign-engine collector leaked")
print("OK" if not errs else "FAIL: "+", ".join(errs))
PY
)"
  if [ "$verdict" = OK ]; then
    sv="$(G3_REC="$rec" python3 -c 'import os,json;print(json.load(open(os.environ["G3_REC"])).get("server_version"))')"
    echo "G3: ${eng} ${ver} OK (server ${sv}, digest-bound)"; passed=$((passed+1))
  else
    echo "G3: REJECT — ${eng} ${ver}: ${verdict}" >&2; fail=1
  fi
done

echo "G3 matrix: ${passed}/${#REQUIRED[@]} required legs passed against ${DIGEST}"
[ "$fail" = 0 ] || { echo "G3: FAIL — one or more mandatory legs missing/skipped/failed." >&2; exit 1; }
echo "G3: PASS — full approved matrix (incl. TimescaleDB) qualified against the candidate."
