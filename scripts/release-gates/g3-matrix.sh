#!/usr/bin/env bash
#
# G3 database compatibility-matrix gate (docs/release/acceptance-contract.md).
#
# #898 fix: this gate MUST NOT pass without actually executing live database
# qualification. The offline engine/version POLICY assertions always run (real
# assertions, not echoes). The LIVE matrix — every engine/version including
# TimescaleDB, exercised against the EXACT candidate IMAGE, not a source-built
# binary — must run via the reviewer-owned runner. Absent the runner or the
# candidate digest, this gate FAILS CLOSED. No echo-only / skipped / missing-env
# path may produce success.
#
# Inputs (env): CANDIDATE_IMAGE_DIGEST (required), G3_REVIEWER_ENTRYPOINT (path).
# Exit 0 = offline policy + live matrix both passed; non-zero = failure.

set -euo pipefail

root="$(git rev-parse --show-toplevel)"
cd "${root}"

echo "G3: offline engine/version qualification policy (real assertions)"
go test ./tests/ -run 'VersionMatrix|Qualification|SupportPolicy' -count=1
go test ./internal/... -run 'VersionMatrix|Qualified|CatalogVersion' -count=1

# Fail closed on a missing digest — the live matrix runs against the exact
# candidate image, never a source build (set -u + :? makes empty/unset fatal).
: "${CANDIDATE_IMAGE_DIGEST:?G3 requires CANDIDATE_IMAGE_DIGEST — the live matrix runs against the exact candidate image, not a source-built binary}"

REVIEWER_ENTRY="${G3_REVIEWER_ENTRYPOINT:-}"
if [ -n "${REVIEWER_ENTRY}" ] && [ -x "${REVIEWER_ENTRY}" ]; then
  echo "G3: running reviewer-owned live matrix: ${REVIEWER_ENTRY} (image ${CANDIDATE_IMAGE_DIGEST})"
  exec "${REVIEWER_ENTRY}"
fi

echo "G3: NOT WIRED — the live engine/version matrix runner is absent." >&2
echo "G3 is a MANDATORY gate and must EXECUTE the full matrix LIVE against" >&2
echo "CANDIDATE_IMAGE_DIGEST (${CANDIDATE_IMAGE_DIGEST}):" >&2
echo "  PostgreSQL 14-19, TimescaleDB, MySQL 8.0/8.4/9.7/26.10," >&2
echo "  MariaDB 10.6/10.11/11.x/13.x, ClickHouse, SingleStore —" >&2
echo "each recording version/digest/collectors/snapshot-validation evidence." >&2
echo "Set G3_REVIEWER_ENTRYPOINT to the reviewer's live-matrix runner. Failing closed." >&2
exit 1
