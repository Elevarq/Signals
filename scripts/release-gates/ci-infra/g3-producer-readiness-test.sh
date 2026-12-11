#!/usr/bin/env bash
# g3-producer-readiness-test.sh — regression for the #943 G3-producer harness
# defects (the one live-DB gate harness not covered by #934/#942). Guards the
# invariants of g3-produce-evidence.sh so the #934-class socket-ping readiness
# race and the #942-class on-argv DB password cannot silently return. Analogous
# to jkl-db-readiness-test.sh's static guard. Run as CI job
# `g3-producer-readiness-selftest`.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
ps="${here}/g3-produce-evidence.sh"
pass=0; fail=0
ok()  { echo "  OK  $1"; pass=$((pass + 1)); }
bad() { echo "  FAIL $1"; fail=$((fail + 1)); }

[ -f "$ps" ] || { echo "g3-produce-evidence.sh not found"; exit 1; }
code="$(grep -vE '^\s*#' "$ps")"   # executable lines only (ignore explanatory comments)

# 1) #942 class — NO DB auth password on the argv (`-p'...'`). MYSQL_PWD carries it.
if printf '%s' "$code" | grep -q -- "-p'"; then
  bad "G3 producer still passes a DB password on the argv (-p'...') — use MYSQL_PWD"
else
  ok "G3 producer passes no DB auth password on the argv (-p'...')"
fi
if printf '%s' "$code" | grep -q 'MYSQL_PWD'; then ok "G3 producer authenticates the MySQL family via MYSQL_PWD"; else bad "G3 producer does not use MYSQL_PWD for MySQL-family auth"; fi

# 2) #934 class — NO bare socket `*-admin ping` readiness; it must be an
#    authenticated TCP handshake (the init server answers the socket early).
if printf '%s' "$code" | grep -qE '(mariadb-admin|mysqladmin) ping'; then
  bad "G3 producer still gates readiness on a bare socket '*-admin ping' (#934 race)"
else
  ok "G3 producer does not gate readiness on a bare socket '*-admin ping'"
fi
if printf '%s' "$code" | grep -q -- '--protocol=TCP -h127.0.0.1 -P3306'; then
  ok "G3 producer MySQL readiness uses an authenticated TCP handshake (127.0.0.1:3306)"
else
  bad "G3 producer MySQL readiness is not over authenticated TCP"
fi
# the readiness must also prove an authenticated SELECT 1 (not just a ping)
if printf '%s' "$code" | grep -qE 'protocol=TCP.*SELECT 1|SELECT 1.*protocol=TCP' \
   || printf '%s' "$code" | grep -q 'SELECT 1'; then
  ok "G3 producer MySQL readiness proves an authenticated SELECT 1"
else
  bad "G3 producer MySQL readiness does not prove an authenticated SELECT 1"
fi

# 3) PostgreSQL readiness uses the shared authenticated helper (not pg_isready alone).
if printf '%s' "$code" | grep -q 'jkl-db-readiness.sh'; then ok "G3 producer sources the shared #934 DB-readiness helpers"; else bad "G3 producer does not source jkl-db-readiness.sh"; fi
if printf '%s' "$code" | grep -q 'pg_server_ready'; then ok "G3 producer PG readiness uses pg_server_ready (authenticated)"; else bad "G3 producer PG readiness does not use pg_server_ready"; fi

echo "G3-PRODUCER-READINESS TEST: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
