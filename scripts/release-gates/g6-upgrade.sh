#!/usr/bin/env bash
#
# G6 upgrade & data-preservation gate (docs/release/acceptance-contract.md).
#
# Runs the populated-volume upgrade-acceptance suite (1.9.0 / beta.1 / beta.2 /
# beta.3 -> beta.4 + clean), asserting data preservation, migration idempotency,
# and restart safety with no data loss or duplicate migration. The data-layer
# logic runs offline here; the container-volume (PVC) variant against the
# candidate image is the G6-PVC job in beta4-acceptance.yml.
#
# Exit 0 = pass; non-zero = gate failure.

set -euo pipefail

echo "G6: populated upgrade-acceptance (data-layer)"
go test ./internal/db/ -run 'UpgradeAcceptance|SchemaVersion_|Migration' -count=1

echo "G6: data-layer upgrade acceptance passed"
