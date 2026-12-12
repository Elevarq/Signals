#!/usr/bin/env bash
# standalone-cleanroom-readiness-test.sh — regression guard that the standalone
# clean-room's database fixtures are gated on #934/#943 authenticated-TCP
# readiness, NOT on container start / socket availability / an open port.
#
# This is the static half of the protection against premature fixture
# initialization; the BEHAVIOURAL half already exists and is mandatory: the
# `jkl-db-readiness-selftest` CI job drives the REAL pg_server_ready /
# mysql_server_ready functions against actual containers and asserts they REFUSE
# readiness on the mysql/postgres first-boot socket-only temp server. Because
# standalone-cleanroom.sh now routes readiness through those exact functions,
# this test asserts it keeps doing so — a regression back to pg_isready, a bare
# socket ping, a blind-retry grant, or a sleep-as-readiness turns it red.
#
# Run as the mandatory CI job `cleanroom-readiness-selftest`. Static only — no
# docker/kind — so it runs anywhere, fast, and fails loud.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
CR="${here}/standalone-cleanroom.sh"
pass=0; fail=0
ok()  { echo "  OK  $1"; pass=$((pass + 1)); }
bad() { echo "  FAIL $1"; fail=$((fail + 1)); }

[ -f "$CR" ] || { echo "standalone-cleanroom.sh not found at $CR"; exit 1; }
# Executable lines only (ignore explanatory comments, which legitimately mention
# the rejected anti-patterns to explain why they are rejected).
code="$(grep -vE '^[[:space:]]*#' "$CR")"

# (1) It reuses the #934 helpers — the SAME functions the behavioural
#     jkl-db-readiness-selftest proves refuse the temp server — not a reimpl.
if printf '%s\n' "$code" | grep -q 'jkl-db-readiness.sh'; then
  ok "clean-room sources the #934 jkl-db-readiness helpers (no reimplementation)"
else
  bad "clean-room does not source jkl-db-readiness.sh"
fi
if printf '%s\n' "$code" | grep -q 'pg_server_ready ' \
   && printf '%s\n' "$code" | grep -q 'mysql_server_ready '; then
  ok "clean-room gates both PostgreSQL and MySQL fixtures on *_server_ready (authenticated)"
else
  bad "clean-room does not gate both fixtures on pg_server_ready + mysql_server_ready"
fi

# (2) #943 class — readiness is NOT pg_isready-only / a bare socket ping.
if printf '%s\n' "$code" | grep -qE 'pg_isready'; then
  bad "clean-room still gates PostgreSQL readiness on pg_isready (#934/#943 race)"
else
  ok "clean-room does not gate readiness on pg_isready"
fi
if printf '%s\n' "$code" | grep -qE '(mysqladmin|mariadb-admin)[[:space:]]+ping' \
   && ! printf '%s\n' "$code" | grep -qE 'mysql_server_ready '; then
  bad "clean-room gates MySQL readiness on a bare socket ping (#934 race)"
else
  ok "clean-room does not gate MySQL readiness on a bare socket ping"
fi

# (3) No blind retry / arbitrary sleep standing in for real readiness: the role
#     grants must run ONCE after authenticated readiness, never in a retry loop.
if printf '%s\n' "$code" | grep -qE 'for .* in \$\(seq 1 [0-9]+\);.*MYSQL_INIT_SQL' ; then
  bad "clean-room wraps the MySQL grant in a blind retry loop (readiness must be real, not retried)"
else
  ok "clean-room runs the MySQL grant once after authenticated readiness (no blind retry)"
fi
# The grant block must not fall back to a sleep between grant attempts.
grant_block="$(printf '%s\n' "$code" | awk '/Create least-privilege monitoring roles/{f=1} f; /MYSQL_INIT_SQL/{if(f) exit}')"
if printf '%s\n' "$grant_block" | grep -qE '^[[:space:]]*sleep '; then
  bad "clean-room sleeps inside the grant block (arbitrary sleep is not readiness)"
else
  ok "clean-room does not use an arbitrary sleep as readiness in the grant path"
fi

echo "STANDALONE-CLEANROOM READINESS TEST: ${pass} passed, ${fail} failed"
[ "$fail" = 0 ] || exit 1
