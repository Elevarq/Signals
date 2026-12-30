#!/usr/bin/env bash
# G1 — inbound connectivity + secure network exposure (black-box).
# Source of truth: approved G1 contract. Expected behavior is NOT read from code.
#
# PASS requires, with the CANONICAL documented `docker run -p` and NO manual
# SIGNALS_LISTEN_ADDR:
#   (a) the container listener is reachable from outside the container via the
#       published port, AND
#   (b) authentication is enforced (unauth -> 401, correct token -> 200), AND
#   (c) reachability + auth survive a container restart.
#
# FAIL (historical defect, JKL inbound failure): default bind 127.0.0.1:8081
# inside the container -> published port returns no HTTP response.
#
# The AUTHORITATIVE pass evidence is the external published-port black box (a/b/c
# above): a loopback-only bind is unreachable, so the unauth=401 / auth=200 /
# restart=200 assertions already fail closed on the #890 regression. The in-
# container /proc listener inspection is a SUPPORTING assertion: when a listener
# on the API port is parseable it MUST be non-loopback (an extra, explicit catch
# for a bind regression), but a /proc read that yields nothing (busybox/namespace
# quirk) NEVER overrides proven external reachability — that was the #944 false
# negative (image binds 0.0.0.0:8081 via Dockerfile ENV, external auth passed,
# yet the IPv4-only /proc/net/tcp parse reported "no listener" and failed G1.2).
#
# Usage: IMAGE=<ref> HOST_PORT=38081 TOKEN=<>=32char ./g1_inbound_connectivity.sh
set -uo pipefail

# --- pure, unit-testable helpers (sourced by g1-inbound-listener-test.sh) -----

# port_hex PORT -> uppercase 4-hex of the port (8081 -> 1F91).
port_hex() { printf '%04X' "$1"; }

# classify_listener_hex LOCAL_ADDR_HEX
#   LOCAL_ADDR_HEX is the /proc/net/tcp{,6} column-2 local_address
#   (IPv4 "0100007F:1F91" or IPv6 "00000000000000000000000001000000:1F91").
#   Prints one of: loopback | non-loopback.  Returns 0 on a recognised listener,
#   non-zero when no address is present.
#   The address half before ':' is the kernel's hex form: IPv4 127.0.0.1 ->
#   0100007F, 0.0.0.0 -> 00000000; IPv6 ::1 -> 00000000000000000000000001000000,
#   :: -> all-zero. Any other (routable) bind is non-loopback.
classify_listener_hex() {
  local addr="${1%%:*}"
  case "${addr}" in
    "")                                        return 1 ;;                 # no address
    0100007F)                                  echo loopback; return 0 ;;  # IPv4 127.0.0.1
    00000000000000000000000001000000)          echo loopback; return 0 ;;  # IPv6 ::1
    0000007F)                                  echo loopback; return 0 ;;  # IPv4 127.0.0.0/8 (rare)
    *)                                         echo non-loopback; return 0 ;;
  esac
}

# listener_addr_for_port PORT_HEX  (/proc/net/tcp{,6} contents on stdin)
#   Prints the local_address of the first LISTEN (st=0A) socket on PORT_HEX
#   (e.g. "00000000:1F91") or nothing.
listener_addr_for_port() {
  local phex="$1"
  awk -v p=":${phex}" 'NR>1 && $2 ~ (p "$") && $4 == "0A" {print $2; exit}'
}

# Stop here when sourced for unit testing (no container side effects).
(return 0 2>/dev/null) && return 0

# --- live probe --------------------------------------------------------------

IMAGE="${IMAGE:?set IMAGE to the artifact under test}"
HOST_PORT="${HOST_PORT:-38081}"      # high host port (never 8080/8443)
TOKEN="${TOKEN:-test-token-32-characters-minimum-xx}"
NAME="sig-g1-$$"
PHEX="$(port_hex 8081)"              # API container port -> 1F91
fail=0
cleanup(){ docker rm -f "$NAME" >/dev/null 2>&1 || true; }
trap cleanup EXIT

echo "G1 inbound-connectivity — artifact: $IMAGE"
# Canonical docs config: publish the port, NO SIGNALS_LISTEN_ADDR override.
docker rm -f "$NAME" >/dev/null 2>&1 || true
docker run -d --name "$NAME" -e SIGNALS_API_TOKEN="$TOKEN" \
  -p "127.0.0.1:${HOST_PORT}:8081" "$IMAGE" >/dev/null || { echo "FAIL: container did not start"; exit 1; }

# (a) AUTHORITATIVE external reachability + (b) auth, bounded-retry for a slow
# start (a transient non-200 during boot must not fail the gate; a never-ready
# listener still fails closed). A loopback-only bind can never satisfy these.
code_unauth=000; code_auth=000
for _ in $(seq 1 30); do
  code_unauth="$(curl -sS -m 5 -o /dev/null -w '%{http_code}' "http://127.0.0.1:${HOST_PORT}/status" 2>/dev/null)"; code_unauth="${code_unauth:-000}"
  code_auth="$(curl -sS -m 5 -o /dev/null -w '%{http_code}' -H "Authorization: Bearer ${TOKEN}" "http://127.0.0.1:${HOST_PORT}/status" 2>/dev/null)"; code_auth="${code_auth:-000}"
  [ "$code_unauth" = "401" ] && [ "$code_auth" = "200" ] && break
  sleep 2
done
echo "  [G1.3/1.4] host->published ${HOST_PORT}: unauth=${code_unauth} auth=${code_auth}"
[ "$code_unauth" = "401" ] || { echo "  FAIL: auth not enforced / not reachable (want 401 unauth)"; fail=1; }
[ "$code_auth"   = "200" ] || { echo "  FAIL: authenticated request did not succeed (want 200)"; fail=1; }

# (supporting) in-container listener inspection across IPv4 AND IPv6. A parseable
# listener MUST be non-loopback; an unparseable one does NOT override the proven
# external reachability above (the #944 false negative).
bind_hex=""
for _ in $(seq 1 15); do
  bind_hex="$(docker exec "$NAME" sh -c 'cat /proc/net/tcp /proc/net/tcp6 2>/dev/null' 2>/dev/null | listener_addr_for_port "${PHEX}")"
  [ -n "${bind_hex}" ] && break
  sleep 1
done
if [ -n "${bind_hex}" ]; then
  klass="$(classify_listener_hex "${bind_hex}")"
  echo "  [G1.2] listener local_address=${bind_hex} -> ${klass}"
  if [ "${klass}" = "loopback" ]; then
    echo "  [G1.2] FAIL: loopback-only bind — unreachable via published port (#890 regression)"; fail=1
  fi
else
  echo "  [G1.2] listener not parseable from in-container /proc/net/tcp{,6}; external reachability (401/200) is authoritative (#944)"
fi

# (c) G1.8 restart behavior — bounded-retry the same authenticated assertion.
docker restart "$NAME" >/dev/null 2>&1 || { echo "FAIL: restart failed"; exit 1; }
code_restart=000
for _ in $(seq 1 30); do
  code_restart="$(curl -sS -m 5 -o /dev/null -w '%{http_code}' -H "Authorization: Bearer ${TOKEN}" "http://127.0.0.1:${HOST_PORT}/status" 2>/dev/null)"; code_restart="${code_restart:-000}"
  [ "$code_restart" = "200" ] && break
  sleep 2
done
echo "  [G1.8] after restart auth=${code_restart}"
[ "$code_restart" = "200" ] || { echo "  FAIL: not reachable after restart"; fail=1; }

# NOTE (G1.9 secure exposure): plaintext bearer over an untrusted network is NOT an
# acceptable deployment. This local test proves reachability+auth on loopback; the
# untrusted-network TLS requirement is asserted in the G1.9 TLS case (CI, separate host).

if [ "$fail" = 0 ]; then echo "G1: PASS"; else echo "G1: FAIL"; fi
exit "$fail"
