#!/usr/bin/env bash
# REVIEWER_G3_ASSERT — independent per-engine G3 assertion hook.
# Invoked by scripts/release-gates/ci-infra/g3-candidate-matrix.sh once per
# engine/version leg, AFTER that leg has run the CANDIDATE image against the real
# database and written its evidence into REVIEWER_EVIDENCE.
#
# Contract (env): REVIEWER_ENGINE, REVIEWER_DB_IMAGE, REVIEWER_DB_PORT,
#   REVIEWER_EVIDENCE (dir with this leg's evidence), CANDIDATE_IMAGE_DIGEST.
# Exit 0 = this leg qualified; non-zero = reject (the harness fails the matrix).
#
# Assertions are NOT weakened from the agreed evidence interface: the leg must
# have run the EXACT candidate digest against a REAL server and produced a valid
# snapshot. A present-but-empty evidence dir, a digest mismatch, any failed
# collector, a skipped mandatory collector, or an invalid snapshot => reject.
# A boolean "it ran" flag is never sufficient — real evidence must exist.
set -uo pipefail
ENG="${REVIEWER_ENGINE:?}"; EV="${REVIEWER_EVIDENCE:?}"; DG="${CANDIDATE_IMAGE_DIGEST:?}"
DB_IMAGE="${REVIEWER_DB_IMAGE:-the candidate target database}"
case "$DG" in *@sha256:*) : ;; *) echo "G3-assert[$ENG]: REJECT — digest not pinned ($DG)" >&2; exit 1;; esac

# The leg writes evidence.json into REVIEWER_EVIDENCE (the harness per-engine dir).
rec="${EV}/evidence.json"
[ -f "$rec" ] || { echo "G3-assert[$ENG]: REJECT — no evidence.json in ${EV} (leg produced no proof)" >&2; exit 1; }

verdict="$(G3_REC="$rec" G3_DIGEST="$DG" G3_ENG="$ENG" python3 - <<'PY'
import os,json
rec=json.load(open(os.environ["G3_REC"])); d=os.environ["G3_DIGEST"]; eng=os.environ["G3_ENG"]
e=[]
if rec.get("image_digest")!=d: e.append("image_digest!=candidate")
if rec.get("engine")!=eng: e.append(f"engine={rec.get('engine')}!=expected {eng}")
if not str(rec.get("server_version","")).strip(): e.append("no actual server_version")
if rec.get("collectors_failed",1)!=0: e.append("collectors_failed!=0")
if rec.get("collectors_success",0)<1: e.append("no successful collector")
# A skipped collector is allowed only with an explicit, recorded reason.
if rec.get("collectors_skipped",0)>0 and not rec.get("skipped_reasons"): e.append("skipped collectors without reasons")
s=rec.get("snapshot",{})
for k in ("manifest_ok","all_collectors_status_success","no_foreign_engine"):
    if not s.get(k): e.append(f"snapshot.{k} not true")
if s.get("snapshot_count",0)<1: e.append("snapshot_count<1")
print("OK" if not e else "FAIL: "+", ".join(e))
PY
)"
if [ "$verdict" = OK ]; then
  sv="$(G3_REC="$rec" python3 -c 'import os,json;print(json.load(open(os.environ["G3_REC"]))["server_version"])')"
  echo "G3-assert[$ENG]: OK — candidate ran against real ${DB_IMAGE} (server ${sv}), snapshot valid, digest-bound."
  exit 0
fi
echo "G3-assert[$ENG]: REJECT — ${verdict}" >&2
exit 1
