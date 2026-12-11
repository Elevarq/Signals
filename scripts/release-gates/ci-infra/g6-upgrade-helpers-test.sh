#!/usr/bin/env bash
# g6-upgrade-helpers-test.sh — behavioural regression for the #945 G6 upgrade
# preservation ORACLE. It SOURCES provision-g6-upgrade.sh and drives its ACTUAL
# helpers (assert_migrated / assert_preserved / assert_idempotent + the g6_* DB
# readers; shared code path, #931 req 4 — no reimplemented equivalent) against
# real SQLite fixtures covering a good upgrade and each failure mode. The live
# container upgrade runs in CI's G6 job; this guards the oracle logic.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
command -v sqlite3 >/dev/null 2>&1 || { echo "sqlite3 required for this test"; exit 1; }
# shellcheck source=scripts/release-gates/ci-infra/provision-g6-upgrade.sh
. "${here}/provision-g6-upgrade.sh"

tmp="$(mktemp -d)"; trap 'rm -rf "${tmp}"' EXIT
pass=0; fail=0
ok()  { echo "  OK  $1"; pass=$((pass + 1)); }
bad() { echo "  FAIL $1"; fail=$((fail + 1)); }
expect_pass() { if "$@" >/dev/null 2>&1; then ok "${DESC}"; else bad "${DESC} (expected PASS)"; fi; }
expect_fail() { if "$@" >/dev/null 2>&1; then bad "${DESC} (expected FAIL)"; else ok "${DESC}"; fi; }

# seed_db FILE INSTANCE "sn1 sn2 ..." "mig1 mig2 ..." [target_fp_override]
seed_db() {
  local f="$1" inst="$2" snaps="$3" migs="$4" tfp="${5:-upgrade-db|g6-pg|5432|postgres|signals_ro|SECRET_STORE|arn:secret:db}"
  rm -f "${f}"
  sqlite3 "${f}" "CREATE TABLE meta(key TEXT PRIMARY KEY, value TEXT NOT NULL);
                  CREATE TABLE targets(name TEXT, host TEXT, port INT, dbname TEXT, username TEXT, secret_type TEXT, secret_ref TEXT);
                  CREATE TABLE snapshots(id TEXT PRIMARY KEY);
                  CREATE TABLE schema_migrations(filename TEXT PRIMARY KEY);"
  [ -n "${inst}" ] && sqlite3 "${f}" "INSERT INTO meta(key,value) VALUES ('instance_id','${inst}');"
  local tn th tp td tu tst tsr
  IFS='|' read -r tn th tp td tu tst tsr <<<"${tfp}"
  sqlite3 "${f}" "INSERT INTO targets(name,host,port,dbname,username,secret_type,secret_ref) VALUES ('${tn}','${th}',${tp:-0},'${td}','${tu}','${tst}','${tsr:-}');"
  local s; for s in ${snaps}; do sqlite3 "${f}" "INSERT INTO snapshots(id) VALUES ('${s}');"; done
  local m; for m in ${migs}; do sqlite3 "${f}" "INSERT INTO schema_migrations(filename) VALUES ('${m}');"; done
}

MAINLINE="001_initial.sql 002_target_metadata.sql 003_query_results.sql 004_query_run_status.sql 005_target_cycle_outcomes.sql 006_circuit_state.sql 007_cycle_outcome_last_error.sql 008_snapshot_source_identity.sql 009_snapshot_collection_policy.sql"
# post-upgrade ledger = ALL embedded beta.4 migrations PLUS the 3 main-line-only
# historical ordinals kept by reconcile (distinct filenames; a real SUPERSET, no
# duplicate PKs — the shared 001..006 live only once, in the embedded set).
HISTORICAL_ONLY="007_cycle_outcome_last_error.sql 008_snapshot_source_identity.sql 009_snapshot_collection_policy.sql"
POST_LEDGER="${G6_EMBEDDED_MIGRATIONS} ${HISTORICAL_ONLY}"

# --- good upgrade (1.9.0 main-line -> candidate) ------------------------------
seed_db "${tmp}/pre.db"  "inst-ABC" "01SNAPA 01SNAPB" "${MAINLINE}"
seed_db "${tmp}/post.db" "inst-ABC" "01SNAPA 01SNAPB 01SNAPC" "${POST_LEDGER}"
DESC="good upgrade: all embedded migrations present";            expect_pass assert_migrated  good "${tmp}/post.db"
DESC="good upgrade: instance+targets+history preserved";          expect_pass assert_preserved good "${tmp}/pre.db" "${tmp}/post.db"
DESC="good upgrade: restart idempotent (same ledger+instance)";   expect_pass assert_idempotent good "${tmp}/post.db" "${tmp}/post.db"

# --- migration incomplete (head migration 011 missing) -----------------------
seed_db "${tmp}/post_incomplete.db" "inst-ABC" "01SNAPA 01SNAPB" "001_initial.sql 002_target_metadata.sql 003_query_results.sql 004_query_run_status.sql 005_target_cycle_outcomes.sql 006_circuit_state.sql 007_snapshot_engine.sql 008_cycle_outcome_last_error.sql 009_snapshot_source_identity.sql 010_snapshot_collection_policy.sql"
DESC="incomplete migration (011 missing) REJECTED";               expect_fail assert_migrated incomplete "${tmp}/post_incomplete.db"

# --- instance identity changed ------------------------------------------------
seed_db "${tmp}/post_newinst.db" "inst-XYZ" "01SNAPA 01SNAPB" "${POST_LEDGER}"
DESC="instance identity change REJECTED";                         expect_fail assert_preserved newinst "${tmp}/pre.db" "${tmp}/post_newinst.db"

# --- registered target / credential reference lost ----------------------------
seed_db "${tmp}/post_lost_target.db" "inst-ABC" "01SNAPA 01SNAPB" "${POST_LEDGER}" "other-db|h|5432|postgres|signals_ro|SECRET_STORE|arn:secret:db"
DESC="lost/changed target (credential ref) REJECTED";             expect_fail assert_preserved losttgt "${tmp}/pre.db" "${tmp}/post_lost_target.db"

# --- collection history (snapshot) silently lost ------------------------------
seed_db "${tmp}/post_lost_snap.db" "inst-ABC" "01SNAPA" "${POST_LEDGER}"
DESC="lost collection-history snapshot REJECTED";                 expect_fail assert_preserved lostsnap "${tmp}/pre.db" "${tmp}/post_lost_snap.db"

# --- empty historical volume (not populated) ----------------------------------
seed_db "${tmp}/pre_empty.db" "" "" "${MAINLINE}" "x|x|0|x|x|NONE|"
DESC="empty-volume pre-state (no instance_id) REJECTED";          expect_fail assert_preserved empty "${tmp}/pre_empty.db" "${tmp}/post.db"

# --- restart re-ran a migration (ledger drift) -> not idempotent --------------
seed_db "${tmp}/post2_drift.db" "inst-ABC" "01SNAPA 01SNAPB 01SNAPC" "${POST_LEDGER} 012_unexpected.sql"
DESC="ledger drift on restart REJECTED (not idempotent)";         expect_fail assert_idempotent drift "${tmp}/post.db" "${tmp}/post2_drift.db"

echo "G6-UPGRADE-HELPERS TEST: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
