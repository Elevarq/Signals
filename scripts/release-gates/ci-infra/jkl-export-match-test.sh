#!/usr/bin/env bash
# jkl-export-match-test.sh — BEHAVIOURAL regression for the G4-JKL export
# acceptance harness (#929/#930). It builds representative export ZIPs and
# exercises the ACTUAL production resolver `jkl_resolve_export.py` — the same
# code path provision-jkl.sh uses — never a reimplemented equivalent. Every
# negative scenario demonstrates an actual non-zero rejection with its reason.
# Run as CI job `jkl-export-match-selftest`. Spec:
# specifications/g4-deployment-resolution.md (G4DR-R007/R008, TC-G4DR-10).
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
RES="${here}/jkl_resolve_export.py"
pass=0; fail=0
ok()  { echo "  OK  $1"; pass=$((pass + 1)); }
bad() { echo "  FAIL $1"; fail=$((fail + 1)); }
work="$(mktemp -d)"; trap 'rm -rf "${work}"' EXIT

# Build an export zip. target='__nometa__' omits metadata.json; '__malformed__'
# writes invalid JSON. Filenames mimic the product: <inst>-t<id>-<ts>.zip.
mkzip() { # <zippath> <target|__nometa__|__malformed__> <engine> <identity|-> <collected_at> [snapshot_id|__nosnap__|__malformedsnap__|__noid__|__multi__]
  python3 - "$1" "$2" "$3" "$4" "$5" "${6:-}" <<'PY'
import json, sys, zipfile
zp, tn, eng, ident, cat, sid = (sys.argv[1:7] + [""])[:6]
with zipfile.ZipFile(zp, "w") as z:
    if tn == "__nometa__":
        z.writestr("snapshots.ndjson", json.dumps({"id": sid or "x", "target_id": 1})); sys.exit(0)
    if tn == "__malformed__":
        z.writestr("metadata.json", "{ not: valid json "); sys.exit(0)
    meta = {"engine": eng, "target_name": tn,
            "schema_version": "signals-snapshot.v1", "collected_at": cat}
    if ident and ident != "-":
        meta["target_identity"] = json.loads(ident)
    z.writestr("metadata.json", json.dumps(meta))
    # snapshots.ndjson carries the snapshot `id` — the ONLY freshness signal.
    if sid == "__nosnap__":
        pass  # no snapshots.ndjson at all
    elif sid == "__malformedsnap__":
        z.writestr("snapshots.ndjson", "{ not json ")
    elif sid == "__noid__":
        z.writestr("snapshots.ndjson", json.dumps({"target_id": 1, "collected_at": cat}))
    elif sid == "__multi__":
        z.writestr("snapshots.ndjson",
                   json.dumps({"id": "01AAA", "target_id": 1}) + "\n" +
                   json.dumps({"id": "01BBB", "target_id": 1}) + "\n")
    else:
        z.writestr("snapshots.ndjson",
                   json.dumps({"id": sid or ("sid-" + tn), "target_id": 1, "collected_at": cat}))
PY
}
rc_of() { python3 "${RES}" "$@" >/dev/null 2>&1; echo $?; }

ID_PG1='{"host":"jx-pg1","port":5432,"dbname":"postgres","user":"signals_ro"}'
ID_PG2='{"host":"jx-pg2","port":5432,"dbname":"postgres","user":"signals_ro"}'
ID_MY='{"host":"jx-mysql","port":3306,"dbname":"orders","user":"signals_ro"}'

# --- Scenario A: 3 targets (2 PG + 1 MySQL), target-ID order != config order ---
# (observed live: pg-primary=t2, pg-reporting=t3, mysql-orders=t1)
d="${work}/A"; mkdir -p "$d"
mkzip "$d/inst-t2-20261210T170000Z.zip" pg-primary   postgresql "$ID_PG1" 2026-12-10T17:00:00Z
mkzip "$d/inst-t3-20261210T170001Z.zip" pg-reporting postgresql "$ID_PG2" 2026-12-10T17:00:01Z
mkzip "$d/inst-t1-20261210T170002Z.zip" mysql-orders mysql      "$ID_MY"  2026-12-10T17:00:02Z

# 1) original filename-based matching fails on these valid target-ID filenames
if compgen -G "$d/*pg-primary*.zip" >/dev/null 2>&1; then bad "old filename glob should NOT match target-ID-named exports"; else ok "regression: filename glob '*pg-primary*.zip' matches nothing (the old bug)"; fi
# 2) corrected metadata-based matching succeeds, 3) for all three, 4) ID!=config order
r="$(python3 "${RES}" "$d" pg-primary)"; b="$(basename "$r" 2>/dev/null)"
if [ "$(rc_of "$d" pg-primary)" = 0 ] && [ "$b" = "inst-t2-20261210T170000Z.zip" ]; then ok "metadata match resolves pg-primary to its t2 zip (ID != config order)"; else bad "pg-primary metadata match (got '$b')"; fi
if [ "$(rc_of "$d" pg-reporting --expect-engine postgresql)" = 0 ] && [ "$(rc_of "$d" mysql-orders --expect-engine mysql)" = 0 ]; then ok "all three targets resolve with correct engine (2x pg + 1x mysql)"; else bad "three-target resolve/engine"; fi

# 5) missing target export -> exit 2
if [ "$(rc_of "$d" pg-nonexistent)" = 2 ]; then ok "missing target export rejected (exit 2)"; else bad "missing target should exit 2"; fi

# 6) missing metadata.json -> not identifiable -> exit 2
d="${work}/B"; mkdir -p "$d"; mkzip "$d/inst-t1-20261210T180000Z.zip" __nometa__ - - -
if [ "$(rc_of "$d" pg-primary)" = 2 ]; then ok "zip without metadata.json is not matched (exit 2)"; else bad "missing metadata.json should exit 2"; fi

# 7) malformed metadata.json -> skipped -> exit 2
d="${work}/C"; mkdir -p "$d"; mkzip "$d/inst-t1-20261210T180001Z.zip" __malformed__ - - -
if [ "$(rc_of "$d" pg-primary)" = 2 ]; then ok "malformed metadata.json is not matched (exit 2)"; else bad "malformed metadata.json should exit 2"; fi

# 8a) LEGITIMATE historical duplicate: same target_name + SAME identity, two ts -> newest wins (exit 0)
d="${work}/D"; mkdir -p "$d"
mkzip "$d/inst-t1-20261210T100000Z.zip" pg-primary postgresql "$ID_PG1" 2026-12-10T10:00:00Z
mkzip "$d/inst-t1-20261210T120000Z.zip" pg-primary postgresql "$ID_PG1" 2026-12-10T12:00:00Z
r="$(python3 "${RES}" "$d" pg-primary)"; b="$(basename "$r" 2>/dev/null)"
if [ "$(rc_of "$d" pg-primary)" = 0 ] && [ "$b" = "inst-t1-20261210T120000Z.zip" ]; then ok "legitimate historical duplicate (same identity) resolves to NEWEST (exit 0)"; else bad "historical duplicate newest-wins (got '$b')"; fi
# 8b) AMBIGUOUS: same target_name, DIFFERENT identity -> exit 3
d="${work}/E"; mkdir -p "$d"
mkzip "$d/inst-t1-20261210T100000Z.zip" pg-primary postgresql "$ID_PG1" 2026-12-10T10:00:00Z
mkzip "$d/inst-t2-20261210T110000Z.zip" pg-primary postgresql "$ID_PG2" 2026-12-10T11:00:00Z
if [ "$(rc_of "$d" pg-primary)" = 3 ]; then ok "ambiguous identity (same name, different source) rejected (exit 3)"; else bad "ambiguous identity should exit 3"; fi

# 9) unexpected target identity: only an unexpected-named export present; an EXPECTED target is absent -> exit 2
d="${work}/F"; mkdir -p "$d"; mkzip "$d/inst-t1-20261210T190000Z.zip" rogue-target postgresql "$ID_PG1" 2026-12-10T19:00:00Z
if [ "$(rc_of "$d" pg-primary)" = 2 ]; then ok "expected target absent among unexpected exports rejected (exit 2)"; else bad "unexpected-only should exit 2 for expected target"; fi

# 10) incorrect engine identity -> exit 4
d="${work}/G"; mkdir -p "$d"; mkzip "$d/inst-t1-20261210T200000Z.zip" pg-primary mysql "$ID_PG1" 2026-12-10T20:00:00Z
if [ "$(rc_of "$d" pg-primary --expect-engine postgresql)" = 4 ]; then ok "incorrect engine identity rejected (exit 4)"; else bad "engine mismatch should exit 4"; fi

# 11) stale + fresh exports present -> newest (fresh) selected, stale never masquerades
d="${work}/H"; mkdir -p "$d"
mkzip "$d/inst-t1-20261209T090000Z.zip" pg-primary postgresql "$ID_PG1" 2026-12-09T09:00:00Z
mkzip "$d/inst-t1-20261210T210000Z.zip" pg-primary postgresql "$ID_PG1" 2026-12-10T21:00:00Z
r="$(python3 "${RES}" "$d" pg-primary)"; b="$(basename "$r" 2>/dev/null)"
if [ "$b" = "inst-t1-20261210T210000Z.zip" ]; then ok "stale export does not masquerade as fresh — newest selected"; else bad "stale/fresh newest-wins (got '$b')"; fi

# 12) valid fresh exports following restart + partial failure
#  restart: only fresh exports present for all three -> all resolve
d="${work}/I"; mkdir -p "$d"
mkzip "$d/inst-t2-20261210T220000Z.zip" pg-primary   postgresql "$ID_PG1" 2026-12-10T22:00:00Z
mkzip "$d/inst-t3-20261210T220001Z.zip" pg-reporting postgresql "$ID_PG2" 2026-12-10T22:00:01Z
mkzip "$d/inst-t1-20261210T220002Z.zip" mysql-orders mysql      "$ID_MY"  2026-12-10T22:00:02Z
if [ "$(rc_of "$d" pg-primary)" = 0 ] && [ "$(rc_of "$d" pg-reporting)" = 0 ] && [ "$(rc_of "$d" mysql-orders)" = 0 ]; then ok "post-restart: all three fresh exports resolve"; else bad "post-restart all-resolve"; fi
#  partial failure (faithful to product latest-per-target export): pg-reporting's
#  target is down, so the scheduled exporter re-publishes its last-known STALE
#  snapshot (older ts) while the healthy targets write FRESH exports. The isolation
#  guarantee the gate asserts is that the HEALTHY targets still produce fresh
#  exports; the down target's export is present-but-stale, NOT absent.
rm -f "$d"/*.zip
mkzip "$d/inst-t3-20261210T220001Z.zip" pg-reporting postgresql "$ID_PG2" 2026-12-10T22:00:01Z   # stale (down target, last-known)
mkzip "$d/inst-t2-20261210T230000Z.zip" pg-primary   postgresql "$ID_PG1" 2026-12-10T23:00:00Z   # fresh
mkzip "$d/inst-t1-20261210T230001Z.zip" mysql-orders mysql      "$ID_MY"  2026-12-10T23:00:01Z   # fresh
zpp="$(basename "$(python3 "${RES}" "$d" pg-primary 2>/dev/null)")"
zmo="$(basename "$(python3 "${RES}" "$d" mysql-orders 2>/dev/null)")"
if [ "$zpp" = "inst-t2-20261210T230000Z.zip" ] && [ "$zmo" = "inst-t1-20261210T230001Z.zip" ] && [ "$(rc_of "$d" pg-reporting)" = 0 ]; then ok "partial failure: healthy targets resolve to FRESH exports (isolation); down target re-exports last-known stale"; else bad "partial-failure isolation (pp=$zpp mo=$zmo)"; fi

# ============================================================================
# FRESHNESS — proven ONLY by snapshot_id change (#930 REJECT), exercising the
# shared resolver's --print-snapshot-id / --assert-new-since. No ordering is
# assumed over snapshot_ids; timestamps are never freshness proof.
# ============================================================================

# F1) new snapshot_id following successful collection -> fresh (exit 0).
#     Use a LEXICALLY SMALLER new id than the baseline to prove inequality, not ordering.
d="${work}/F1"; mkdir -p "$d"
mkzip "$d/inst-t1-20261210T100000Z.zip" pg-primary postgresql "$ID_PG1" 2026-12-10T10:00:00Z 01ZZZZZZZZZZZZZZZZZZZZZZZZZ
sid0="$(python3 "${RES}" "$d" pg-primary --print-snapshot-id)"
rm -f "$d"/*.zip
mkzip "$d/inst-t1-20261210T110000Z.zip" pg-primary postgresql "$ID_PG1" 2026-12-10T11:00:00Z 01AAAAAAAAAAAAAAAAAAAAAAAAA
if [ "$sid0" = "01ZZZZZZZZZZZZZZZZZZZZZZZZZ" ] && [ "$(rc_of "$d" pg-primary --assert-new-since "$sid0")" = 0 ]; then ok "new snapshot_id = fresh collection (exit 0; lexically-smaller id proves inequality, not ordering)"; else bad "F1 new snapshot_id fresh"; fi

# F2) same snapshot_id with a NEWER export timestamp -> reject as fresh (exit 6).
d="${work}/F2"; mkdir -p "$d"
mkzip "$d/inst-t1-20261210T235959Z.zip" pg-primary postgresql "$ID_PG1" 2026-12-10T23:59:59Z 01SAMEID00000000000000000000
if [ "$(rc_of "$d" pg-primary --assert-new-since 01SAMEID00000000000000000000)" = 6 ]; then ok "same snapshot_id + newer export timestamp = NOT fresh (exit 6; timestamp is not freshness proof)"; else bad "F2 same-id-newer-ts rejected"; fi

# F3) same snapshot_id re-exported after restart -> persistence, NOT freshness (exit 6).
d="${work}/F3"; mkdir -p "$d"
mkzip "$d/inst-t1-20261211T000000Z.zip" pg-primary postgresql "$ID_PG1" 2026-12-11T00:00:00Z 01PERSIST0000000000000000000
if [ "$(rc_of "$d" pg-primary --assert-new-since 01PERSIST0000000000000000000)" = 6 ]; then ok "same snapshot_id re-exported after restart = persistence, not freshness (exit 6)"; else bad "F3 restart persistence-not-freshness"; fi

# F4) partial failure: healthy advance (new id -> 0), down target stays stale (same id -> 6).
d="${work}/F4"; mkdir -p "$d"
mkzip "$d/inst-t2-20261211T010000Z.zip" pg-primary   postgresql "$ID_PG1" 2026-12-11T01:00:00Z 01PPNEW00000000000000000000
mkzip "$d/inst-t3-20261211T010001Z.zip" pg-reporting postgresql "$ID_PG2" 2026-12-11T01:00:01Z 01PRSTALE000000000000000000
mkzip "$d/inst-t1-20261211T010002Z.zip" mysql-orders mysql      "$ID_MY"  2026-12-11T01:00:02Z 01MONEW00000000000000000000
if [ "$(rc_of "$d" pg-primary --assert-new-since 01PPOLD00000000000000000000)" = 0 ] && [ "$(rc_of "$d" mysql-orders --assert-new-since 01MOOLD00000000000000000000)" = 0 ] && [ "$(rc_of "$d" pg-reporting --assert-new-since 01PRSTALE000000000000000000)" = 6 ]; then ok "partial failure: healthy advance (new snapshot_id), down target stays stale (exit 6)"; else bad "F4 partial-failure freshness"; fi

# F5) recovery: previously-unavailable target advances to a new snapshot_id (exit 0).
d="${work}/F5"; mkdir -p "$d"
mkzip "$d/inst-t3-20261211T020000Z.zip" pg-reporting postgresql "$ID_PG2" 2026-12-11T02:00:00Z 01PRRECOVERED00000000000000
if [ "$(rc_of "$d" pg-reporting --assert-new-since 01PRSTALE000000000000000000)" = 0 ]; then ok "recovery: restored target advances to a new snapshot_id (exit 0)"; else bad "F5 recovery advance"; fi

# F6) missing / malformed / absent snapshot identity -> fail closed (exit 7).
d="${work}/F6"; mkdir -p "$d"
mkzip "$d/inst-t1-a.zip" pg-primary postgresql "$ID_PG1" 2026-12-11T03:00:00Z __nosnap__
m1="$(rc_of "$d" pg-primary --assert-new-since any)"
rm -f "$d"/*.zip; mkzip "$d/inst-t1-b.zip" pg-primary postgresql "$ID_PG1" 2026-12-11T03:00:00Z __malformedsnap__
m2="$(rc_of "$d" pg-primary --assert-new-since any)"
rm -f "$d"/*.zip; mkzip "$d/inst-t1-c.zip" pg-primary postgresql "$ID_PG1" 2026-12-11T03:00:00Z __noid__
m3="$(rc_of "$d" pg-primary --print-snapshot-id)"
rm -f "$d"/*.zip; mkzip "$d/inst-t1-d.zip" pg-primary postgresql "$ID_PG1" 2026-12-11T03:00:00Z __multi__
m4="$(rc_of "$d" pg-primary --assert-new-since any)"
if [ "$m1" = 7 ] && [ "$m2" = 7 ] && [ "$m3" = 7 ] && [ "$m4" = 7 ]; then ok "missing/malformed/absent/ambiguous snapshot identity fails closed (exit 7)"; else bad "F6 snapshot-identity fail-closed (nosnap=$m1 malformed=$m2 noid=$m3 multi=$m4)"; fi

# TC-G4DR-15. A successful exit from the bare "collect" help is not a cycle.
. "$here/jkl-collection.sh" || exit 1
sc() { [ "$*" = "collect now --force" ] || return 2; printf '%s\n' "$reply"; }
reply='{"status":"collection triggered","request_id":"req-1"}'
if [ "$(jkl_trigger)" = req-1 ]; then ok "authenticated trigger receipt"; else bad "missing trigger"; fi
for reply in 'Collection management' '{}' '{"status":"collection triggered","request_id":""}'; do
  if jkl_trigger >/dev/null 2>&1; then bad "accepted CLI help or incomplete receipt"; else ok "refused invalid receipt"; fi
done
event='{"audit_event":"collection_completed","request_id":"req-1","target":"pg-primary","snapshot_id":"new","status":"success","collectors_success":1,"collectors_failed":0}'
if jkl_completed req-1 pg-primary new <<<"$event"; then ok "matching request and snapshot"; else bad "matching completion"; fi
if jkl_completed req-2 pg-primary new <<<"$event" ||
   jkl_completed req-1 pg-primary old <<<"$event" ||
   jkl_completed req-1 pg-primary new <<<"${event/:1,/:0,}" ||
   jkl_completed req-1 pg-primary "" <<<"$event"; then
  bad "accepted mismatched, skipped-only, or unexpected offline success"
else
  ok "reject unrelated, stale, zero-success and unexpected offline success"
fi
offline='{"audit_event":"collection_completed","request_id":"req-1","target":"pg-reporting","status":"failed","collectors_success":0}'
if jkl_completed req-1 pg-reporting "" <<<"$offline"; then ok "confirmed failed target"; else bad "missing failed target"; fi

echo "JKL-EXPORT-MATCH SELFTEST: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
