#!/usr/bin/env bash
#
# G6 upgrade & data-preservation gate (docs/release/acceptance-contract.md).
#
# This script runs the OFFLINE data-layer upgrade-acceptance suite (the Go
# migration/preservation logic for 1.9.0 / beta.1 / beta.2 / beta.3 -> beta.4 +
# clean). It is NOT sufficient on its own: the REAL populated DOCKER named-volume
# upgrade against the candidate IMAGE is #945
# `scripts/release-gates/ci-infra/provision-g6-upgrade.sh`, wired alongside this
# script in the qualify-candidate.yml G6 job and release-staged.yml (G6 passes only
# when BOTH succeed). The Kubernetes PVC upgrade is a DISTINCT acceptance
# (specifications/singleton-store-upgrade.md) and is not claimed by either.
#
# Exit 0 = pass; non-zero = gate failure.

set -euo pipefail

echo "G6: populated upgrade-acceptance (data-layer)"
go test ./internal/db/ -run 'UpgradeAcceptance|SchemaVersion_|Migration' -count=1

echo "G6: data-layer upgrade acceptance passed"
