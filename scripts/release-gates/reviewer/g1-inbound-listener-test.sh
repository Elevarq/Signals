#!/usr/bin/env bash
# g1-inbound-listener-test.sh — behavioural regression for the #944 G1.2 listener
# false-negative. It SOURCES g1_inbound_connectivity.sh and invokes its ACTUAL
# helpers (shared code path, per #931 req 4 — no reimplemented equivalent, no
# static grep) against synthetic /proc/net/tcp{,6} fixtures covering IPv4/IPv6
# loopback vs non-loopback and the LISTEN-state filter.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
# Sourcing returns early (the live probe guards on `(return 0) && return 0`).
# shellcheck source=scripts/release-gates/reviewer/g1_inbound_connectivity.sh
. "${here}/g1_inbound_connectivity.sh"

pass=0; fail=0
ok()  { echo "  OK  $1"; pass=$((pass + 1)); }
bad() { echo "  FAIL $1"; fail=$((fail + 1)); }

eq() { # desc want got
  if [ "$2" = "$3" ]; then ok "$1 (=$3)"; else bad "$1 (want '$2' got '$3')"; fi
}

# --- classify_listener_hex: the exact bug — 0.0.0.0 must be non-loopback -------
eq "IPv4 0.0.0.0 is non-loopback"      non-loopback "$(classify_listener_hex 00000000:1F91)"
eq "IPv4 127.0.0.1 is loopback"        loopback     "$(classify_listener_hex 0100007F:1F91)"
eq "IPv6 :: is non-loopback"           non-loopback "$(classify_listener_hex 00000000000000000000000000000000:1F91)"
eq "IPv6 ::1 is loopback"              loopback     "$(classify_listener_hex 00000000000000000000000001000000:1F91)"
eq "routable IPv4 is non-loopback"     non-loopback "$(classify_listener_hex 0F02000A:1F91)"
# empty address -> no listener (return 1, empty stdout)
out="$(classify_listener_hex "" || true)"
eq "empty address yields no class"     ""           "${out}"

# --- listener_addr_for_port: pick the LISTEN(0A) socket on the API port -------
PHEX="$(port_hex 8081)"
eq "port_hex(8081)=1F91"               1F91         "${PHEX}"

# A realistic /proc/net/tcp: header + an ESTABLISHED (01) row on 1F91 (must be
# ignored) + the real LISTEN (0A) row on 0.0.0.0:1F91 + an unrelated LISTEN.
got="$(listener_addr_for_port "${PHEX}" <<'TCP'
  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0100007F:1F91 0100007F:C3A0 01 00000000:00000000 00:00000000 00000000  1000        0 12345
   1: 00000000:1F91 00000000:0000 0A 00000000:00000000 00:00000000 00000000 10001        0 23456
   2: 00000000:0050 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 34567
TCP
)"
eq "picks the LISTEN socket on 1F91 (not the ESTABLISHED one)" "00000000:1F91" "${got}"

# IPv6 /proc/net/tcp6 LISTEN on :: port 1F91.
got6="$(listener_addr_for_port "${PHEX}" <<'TCP6'
  sl  local_address                         remote_address                    st ...
   0: 00000000000000000000000000000000:1F91 00000000000000000000000000000000:0000 0A ...
TCP6
)"
eq "picks the IPv6 LISTEN socket on 1F91" "00000000000000000000000000000000:1F91" "${got6}"
# and it classifies non-loopback
eq "IPv6 :: LISTEN classifies non-loopback" non-loopback "$(classify_listener_hex "${got6}")"

# no LISTEN on the port -> empty (external reachability would then be authoritative)
none="$(listener_addr_for_port "${PHEX}" <<'TCP'
  sl  local_address rem_address   st
   0: 00000000:0050 00000000:0000 0A
TCP
)"
eq "no listener on the API port yields empty" "" "${none}"

echo "G1-INBOUND-LISTENER TEST: ${pass} passed, ${fail} failed"
[ "${fail}" = 0 ] || exit 1
