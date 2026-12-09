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
# Usage: IMAGE=<ref> HOST_PORT=38081 TOKEN=<>=32char ./g1_inbound_connectivity.sh
set -uo pipefail
IMAGE="${IMAGE:?set IMAGE to the artifact under test}"
HOST_PORT="${HOST_PORT:-38081}"      # high host port (never 8080/8443)
TOKEN="${TOKEN:-test-token-32-characters-minimum-xx}"
NAME="sig-g1-$$"
fail=0
cleanup(){ docker rm -f "$NAME" >/dev/null 2>&1 || true; }
trap cleanup EXIT

echo "G1 inbound-connectivity — artifact: $IMAGE"
# Canonical docs config: publish the port, NO SIGNALS_LISTEN_ADDR override.
docker rm -f "$NAME" >/dev/null 2>&1 || true
docker run -d --name "$NAME" -e SIGNALS_API_TOKEN="$TOKEN" \
  -p "${HOST_PORT}:8081" "$IMAGE" >/dev/null || { echo "FAIL: container did not start"; exit 1; }

# wait for readiness from INSIDE (so we test external reachability separately)
for i in $(seq 1 15); do
  docker exec "$NAME" sh -c 'cat /proc/net/tcp 2>/dev/null | grep -q 1F91' && break; sleep 1
done

bind_hex="$(docker exec "$NAME" sh -c 'cat /proc/net/tcp 2>/dev/null | awk "NR>1 && \$2 ~ /:1F91$/ {print \$2; exit}"')"
echo "  listener (hex): ${bind_hex:-none}  (0100007F=127.0.0.1 loopback-only; 00000000=0.0.0.0 reachable)"
case "$bind_hex" in
  0100007F:1F91|0000007F:*) echo "  [G1.2] FAIL: loopback-only bind — unreachable via published port"; fail=1 ;;
  00000000:1F91|*:1F91)     echo "  [G1.2] bind is non-loopback" ;;
  *)                        echo "  [G1.2] FAIL: no listener on 8081"; fail=1 ;;
esac

code_unauth="$(curl -sS -m 5 -o /dev/null -w '%{http_code}' "http://127.0.0.1:${HOST_PORT}/status" 2>/dev/null)"; code_unauth="${code_unauth:-000}"
code_auth="$(curl -sS -m 5 -o /dev/null -w '%{http_code}' -H "Authorization: Bearer ${TOKEN}" "http://127.0.0.1:${HOST_PORT}/status" 2>/dev/null)"; code_auth="${code_auth:-000}"
echo "  [G1.3/1.4] host->published ${HOST_PORT}: unauth=${code_unauth} auth=${code_auth}"
[ "$code_unauth" = "401" ] || { echo "  FAIL: auth not enforced / not reachable (want 401 unauth)"; fail=1; }
[ "$code_auth"   = "200" ] || { echo "  FAIL: authenticated request did not succeed (want 200)"; fail=1; }

# G1.8 restart behavior
docker restart "$NAME" >/dev/null 2>&1; sleep 4
code_restart="$(curl -sS -m 5 -o /dev/null -w '%{http_code}' -H "Authorization: Bearer ${TOKEN}" "http://127.0.0.1:${HOST_PORT}/status" 2>/dev/null)"; code_restart="${code_restart:-000}"
echo "  [G1.8] after restart auth=${code_restart}"
[ "$code_restart" = "200" ] || { echo "  FAIL: not reachable after restart"; fail=1; }

# NOTE (G1.9 secure exposure): plaintext bearer over an untrusted network is NOT an
# acceptable deployment. This local test proves reachability+auth on loopback; the
# untrusted-network TLS requirement is asserted in the G1.9 TLS case (CI, separate host).

if [ "$fail" = 0 ]; then echo "G1: PASS"; else echo "G1: FAIL"; fi
exit "$fail"
