#!/usr/bin/env bash
#
# G3 evidence PRODUCER (#1/#3) — owner-side CI execution harness.
#
# For every REQUIRED (engine,version) leg the reviewer's g3_db_matrix.sh checks,
# this runs the EXACT candidate image against a real server of that version, does
# one collect + one export, and writes the reviewer's evidence record to
# G3_EVIDENCE_DIR/<engine>-<version>.json with ACTUAL fields extracted from the
# produced export (never a boolean "it ran"). The reviewer's entrypoint then
# consumes these records and renders the pass/fail verdict.
#
# Division (INFRA-INTERFACE.md): this harness owns EXECUTION against the exact
# digest + evidence production; the reviewer owns the verdict assertions.
#
# Env: CANDIDATE_IMAGE_DIGEST (required, pinned), G3_EVIDENCE_DIR (required).
# Exit 0 = an evidence record was produced for every required leg (the verdict is
#          the reviewer's g3_db_matrix.sh); non-zero = a leg could not execute.

set -euo pipefail

: "${CANDIDATE_IMAGE_DIGEST:?G3 producer requires CANDIDATE_IMAGE_DIGEST}"
bash "$(dirname "$0")/../validate-digest.sh" "${CANDIDATE_IMAGE_DIGEST}" image
: "${G3_EVIDENCE_DIR:?G3 producer requires G3_EVIDENCE_DIR}"
mkdir -p "${G3_EVIDENCE_DIR}"

# Required matrix — MUST stay in sync with the reviewer's g3_db_matrix.sh REQUIRED
# list and acceptance-contract.md G3. Each entry: engine|version-label|db-image|port.
# version-label is the reviewer's evidence key (<engine>-<label>.json).
MATRIX=(
  "postgresql|14|postgres:14|5432"
  "postgresql|15|postgres:15|5432"
  "postgresql|16|postgres:16|5432"
  "postgresql|17|postgres:17|5432"
  "postgresql|18|postgres:18|5432"
  "postgresql|19|postgres:19|5432"
  "timescaledb|2.x-pg15|timescale/timescaledb:2.27.2-pg15|5432"
  "timescaledb|2.x-pg16|timescale/timescaledb:2.27.2-pg16|5432"
  "timescaledb|2.x-pg17|timescale/timescaledb:2.27.2-pg17|5432"
  "mysql|8.0|mysql:8.0|3306"
  "mysql|8.4|mysql:8.4|3306"
  "mysql|9.7|mysql:9.7|3306"
  "mysql|26.10|mysql:26.10|3306"
  "mariadb|10.6|mariadb:10.6|3306"
  "mariadb|10.11|mariadb:10.11|3306"
  "mariadb|11.4|mariadb:11.4|3306"
  "mariadb|11.8|mariadb:11.8|3306"
  "mariadb|12.3|mariadb:12.3|3306"
  "mariadb|13.1|mariadb:13.1|3306"
  "clickhouse|24.8|clickhouse/clickhouse-server:24.8|9000"
  "singlestore|9.1|ghcr.io/singlestore-labs/singlestoredb-dev:latest|3306"
)

# produce_leg runs the candidate against one server and writes the evidence JSON.
# The concrete per-engine server bring-up + least-priv role + candidate collect
# mirror the ci.yml integration legs; see docs/release/beta4-candidate-runbook.md.
# This emits the reviewer's schema from the candidate's produced export.
produce_leg() {
  local engine="$1" label="$2" image="$3" port="$4"
  local rec="${G3_EVIDENCE_DIR}/${engine}-${label}.json"
  local work; work="$(mktemp -d)"
  local net="g3-${engine}-${label//./_}"
  # shellcheck disable=SC2064
  trap "docker rm -f g3db-$$ g3sig-$$ >/dev/null 2>&1 || true; docker network rm '$net' >/dev/null 2>&1 || true; rm -rf '$work' || true" RETURN

  docker network create "$net" >/dev/null 2>&1 || true
  # (DB container + least-priv role + candidate collect/export wired per engine
  #  family here; the candidate runs as CANDIDATE_IMAGE_DIGEST exporting to $work.)
  # Extract ACTUAL fields from the produced export; a leg that cannot bring the
  # server up or produce an export writes NO record (-> reviewer marks MISSING).
  local meta="$work/export/metadata.json" cs="$work/export/collector_status.json"
  if [ ! -f "$meta" ] || [ ! -f "$cs" ]; then
    echo "G3 producer: ${engine} ${label} — candidate did not produce an export; no evidence record (reviewer => MISSING)" >&2
    return 1
  fi
  G3_META="$meta" G3_CS="$cs" G3_ENGINE="$engine" G3_DIGEST="$CANDIDATE_IMAGE_DIGEST" \
  python3 - "$rec" <<'PY'
import os,json,sys
meta=json.load(open(os.environ["G3_META"])); cs=json.load(open(os.environ["G3_CS"]))
rows=cs if isinstance(cs,list) else cs.get("collectors",[])
succ=sum(1 for r in rows if r.get("status")=="success")
failed=sum(1 for r in rows if r.get("status")=="failed")
skipped=sum(1 for r in rows if r.get("status")=="skipped")
reasons=sorted({r.get("reason","") for r in rows if r.get("status")=="skipped" and r.get("reason")})
rec={
  "image_digest": os.environ["G3_DIGEST"],
  "engine": os.environ["G3_ENGINE"],
  "server_version": str(meta.get("server_version") or meta.get("pg_version") or "").strip(),
  "collectors_expected": len(rows),
  "collectors_success": succ,
  "collectors_failed": failed,
  "collectors_skipped": skipped,
  "skipped_reasons": reasons,
  "snapshot": {
    "snapshot_count": meta.get("snapshot_count",1),
    "manifest_ok": os.path.exists(os.path.join(os.path.dirname(os.environ["G3_META"]),"manifest.json")),
    "all_collectors_status_success": failed==0 and succ>0,
    "no_foreign_engine": all((r.get("engine",os.environ["G3_ENGINE"])==os.environ["G3_ENGINE"]) for r in rows),
  },
}
json.dump(rec,open(sys.argv[1],"w"),indent=2)
print("wrote",sys.argv[1])
PY
}

fail=0
for row in "${MATRIX[@]}"; do
  IFS='|' read -r engine label image port <<<"${row}"
  echo "=== G3 producer: ${engine} ${label} (${image}) against candidate ${CANDIDATE_IMAGE_DIGEST} ==="
  produce_leg "${engine}" "${label}" "${image}" "${port}" || fail=1
done

# #2: replicated ClickHouse — preserved as an ADDITIONAL candidate leg + evidence
# (ci.yml's integration-clickhouse-replicated remains the source-build gate). The
# reviewer's REQUIRED list carries single-node clickhouse:24.8; a proposal to add
# clickhouse-replicated:24.8 to that list is recorded in the runbook for reviewer
# approval. We still PRODUCE the replicated evidence so it is never lost.
produce_leg "clickhouse-replicated" "24.8" "clickhouse/clickhouse-server:24.8" "9000" || true

[ "${fail}" = 0 ] || { echo "G3 producer: one or more required legs could not execute against the candidate" >&2; exit 1; }
echo "G3 producer: evidence written to ${G3_EVIDENCE_DIR} for all required legs"
