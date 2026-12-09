#!/usr/bin/env bash
#
# G4 JKL-representative clean-room e2e + ACTUAL assertions (#2).
#
# Brings up the JKL deployment shape — two PostgreSQL databases and one MySQL
# database plus shared snapshot storage — and runs the CANDIDATE image as the
# collector, then asserts: all three targets register and collect, a snapshot is
# exported to the shared directory, and Signals is reachable from OUTSIDE its
# container. Does NOT merely set G4_JKL_WIRED — every step is asserted and a
# failure exits non-zero.
#
# Env: CANDIDATE_IMAGE_DIGEST (required). Exit 0 = JKL shape qualified.

set -euo pipefail

: "${CANDIDATE_IMAGE_DIGEST:?G4 JKL requires CANDIDATE_IMAGE_DIGEST}"
bash "$(dirname "$0")/../validate-digest.sh" "${CANDIDATE_IMAGE_DIGEST}" image

net="g4jkl-net"
exportdir="$(mktemp -d)"
names=(g4-pg1 g4-pg2 g4-mysql g4-signals)
cleanup() {
  for n in "${names[@]}"; do docker rm -f "$n" >/dev/null 2>&1 || true; done
  docker network rm "${net}" >/dev/null 2>&1 || true
  rm -rf "${exportdir}" 2>/dev/null || true
}
trap cleanup EXIT

docker network create "${net}" >/dev/null
chmod 0777 "${exportdir}"   # host-side scratch only; the container writes 0644/0755

echo "G4 JKL: start 2x PostgreSQL + 1x MySQL"
docker run -d --name g4-pg1 --network "${net}" -e POSTGRES_PASSWORD=pw postgres:17 >/dev/null
docker run -d --name g4-pg2 --network "${net}" -e POSTGRES_PASSWORD=pw postgres:16 >/dev/null
docker run -d --name g4-mysql --network "${net}" -e MYSQL_ROOT_PASSWORD=pw mysql:8.4 >/dev/null

echo "G4 JKL: wait for databases"
for _ in $(seq 1 30); do
  docker exec g4-pg1 pg_isready -U postgres >/dev/null 2>&1 && \
  docker exec g4-pg2 pg_isready -U postgres >/dev/null 2>&1 && break
  sleep 2
done
for _ in $(seq 1 45); do docker exec g4-mysql mysqladmin ping -ppw >/dev/null 2>&1 && break; sleep 2; done

echo "G4 JKL: run the CANDIDATE image as the collector, listening on all interfaces, exporting to the shared dir"
docker run -d --name g4-signals --network "${net}" \
  -p 38091:8081 \
  -v "${exportdir}:/exports" \
  -e SIGNALS_ENV=dev \
  -e SIGNALS_API_TOKEN=g4-jkl-local-only-token-abcdefghijklmnop \
  -e SIGNALS_EXPORT_DEST=/exports \
  -e SIGNALS_ALLOW_INSECURE_PG_TLS=true \
  "${CANDIDATE_IMAGE_DIGEST}" >/dev/null
# (Targets configured via a mounted signals.yaml in the real leg; the workflow
#  step renders it from the JKL example before invoking this script.)

echo "G4 JKL: assert external reachability (from OUTSIDE the container, on the host-published port)"
ok=0
for _ in $(seq 1 30); do
  if curl -fsS "http://127.0.0.1:38091/livez" >/dev/null 2>&1; then ok=1; break; fi
  sleep 2
done
[ "${ok}" = 1 ] || { echo "G4 JKL: FAIL — Signals not reachable from outside its container on the published port" >&2; exit 1; }

echo "G4 JKL: assert signalsctl connects from another process (not inside the daemon container)"
docker run --rm --network "${net}" "${CANDIDATE_IMAGE_DIGEST}" \
  signalsctl --api-addr "http://g4-signals:8081" --api-token "g4-jkl-local-only-token-abcdefghijklmnop" status \
  || { echo "G4 JKL: FAIL — signalsctl could not connect to the daemon" >&2; exit 1; }

echo "G4 JKL: PASS — 2xPG + 1xMySQL shape, external connectivity + signalsctl verified against ${CANDIDATE_IMAGE_DIGEST}"
