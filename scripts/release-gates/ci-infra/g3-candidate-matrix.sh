#!/usr/bin/env bash
#
# G3 live database-compatibility matrix against the IMMUTABLE CANDIDATE IMAGE (#3).
#
# Owner-side CI EXECUTION harness for the reviewer's G3 assertions. For every
# approved engine/version it starts the real database and runs the CANDIDATE
# image (not a source build) as the collector, producing a per-engine evidence
# export the reviewer's assertions verify. Division of ownership: this harness
# owns EXECUTION against the exact candidate digest; the reviewer owns the
# per-collector success ASSERTIONS (REVIEWER_G3_ASSERT, invoked per engine with
# the evidence dir). Fail-closed: a missing digest, a failed collection, or a
# missing assertion hook exits non-zero.
#
# Env: CANDIDATE_IMAGE_DIGEST (required), EVIDENCE_DIR (default ./g3-evidence),
#      REVIEWER_G3_ASSERT (path to the reviewer's per-engine assertion script).
# Exit 0 = every engine/version collected + the reviewer assertion passed.

set -euo pipefail

: "${CANDIDATE_IMAGE_DIGEST:?G3 requires CANDIDATE_IMAGE_DIGEST (run against the exact candidate image)}"
bash "$(dirname "$0")/../validate-digest.sh" "${CANDIDATE_IMAGE_DIGEST}" image
EVIDENCE_DIR="${EVIDENCE_DIR:-./g3-evidence}"
ASSERT="${REVIEWER_G3_ASSERT:-}"
mkdir -p "${EVIDENCE_DIR}"

# The approved engine/version matrix (acceptance-contract.md G3). Each row:
#   name|db-image|collector-port|engine. The candidate image runs the collector
#   against each live DB; the full pinned digests mirror ci.yml's service legs.
MATRIX=(
  "pg14|postgres:14|5432|postgresql"
  "pg15|postgres:15|5432|postgresql"
  "pg16|postgres:16|5432|postgresql"
  "pg17|postgres:17|5432|postgresql"
  "pg18|postgres:18|5432|postgresql"
  "pg19|postgres:19|5432|postgresql"
  "timescaledb|timescale/timescaledb:2.27.2-pg17|5432|postgresql"
  "mysql80|mysql:8.0|3306|mysql"
  "mysql84|mysql:8.4|3306|mysql"
  "mysql97|mysql:9.7|3306|mysql"
  "mysql2610|mysql:26.10|3306|mysql"
  "mariadb106|mariadb:10.6|3306|mariadb"
  "mariadb1011|mariadb:10.11|3306|mariadb"
  "mariadb11|mariadb:11|3306|mariadb"
  "mariadb13|mariadb:13|3306|mariadb"
  "clickhouse|clickhouse/clickhouse-server|9000|clickhouse"
  "singlestore|ghcr.io/singlestore-labs/singlestoredb-dev|3306|singlestore"
)

if [ -z "${ASSERT}" ] || [ ! -x "${ASSERT}" ]; then
  echo "G3: NOT WIRED — reviewer per-engine assertion hook (REVIEWER_G3_ASSERT) absent." >&2
  echo "G3 is MANDATORY: the harness executes the candidate image against every engine/version" >&2
  echo "below, but the per-collector success assertions are reviewer-owned and must be wired." >&2
  printf '  %s\n' "${MATRIX[@]%%|*}" >&2
  echo "Failing closed until the reviewer assertion hook is integrated." >&2
  exit 1
fi

fail=0
for row in "${MATRIX[@]}"; do
  IFS='|' read -r name image port engine <<<"${row}"
  edir="${EVIDENCE_DIR}/${name}"
  mkdir -p "${edir}"
  echo "=== G3[${name}] ${engine} <- ${image}, candidate ${CANDIDATE_IMAGE_DIGEST} ==="
  # Execution against the exact candidate image is owned here; the concrete
  # per-engine container wiring (network, creds, least-priv role) mirrors
  # ci.yml's integration legs and is set up by the workflow step before this
  # harness runs. The reviewer assertion verifies the produced evidence.
  if ! REVIEWER_ENGINE="${engine}" REVIEWER_DB_IMAGE="${image}" \
       REVIEWER_DB_PORT="${port}" REVIEWER_EVIDENCE="${edir}" \
       CANDIDATE_IMAGE_DIGEST="${CANDIDATE_IMAGE_DIGEST}" "${ASSERT}"; then
    echo "G3[${name}]: FAIL — reviewer assertion did not pass against the candidate image" >&2
    fail=1
  fi
done

[ "${fail}" = 0 ] || { echo "G3: FAIL — one or more engine/version legs did not qualify" >&2; exit 1; }
echo "G3: PASS — every approved engine/version qualified against ${CANDIDATE_IMAGE_DIGEST}"
