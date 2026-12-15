package tests

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TC-CHLQ-06. Mimic an in-flight collection at the observation boundary.
// A process interrupted before publishing the new count exits unsuccessfully.
func TestLiveCadenceWaitsForCommit(t *testing.T) {
	work := t.TempDir()
	daemon := filepath.Join(work, "daemon")
	if err := os.WriteFile(daemon, []byte(`#!/usr/bin/env bash
trap 'exit 1' TERM
while [[ ! -e "$SIGNALS_DB_PATH.observed" ]]; do sleep 0.05; done
sleep 0.1
trap 'exit 0' TERM
touch "$SIGNALS_DB_PATH.committed"
while true; do sleep 0.05; done
`), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", "-c", `
set -euo pipefail
source "$1"
WORK=$2 BIN=$2/daemon TOKEN=test ADDR=test CONFIG=test
DAEMON_PID=""
trap 'if [[ -n "$DAEMON_PID" ]]; then kill "$DAEMON_PID"; fi' EXIT
say() { echo "$*"; }
die() { echo "$*" >&2; exit 1; }
sqlite3() {
    touch "$WORK/store.observed"
    if [[ -e "$WORK/store.committed" ]]; then echo 4; else echo 3; fi
}
run_daemon "$WORK/store" 2s 2s 0
[[ -e "$WORK/store.committed" ]]
`, "test", filepath.Join(repoRoot(t), "scripts", "live-qual-cadence.sh"), work)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cadence stopped before the next commit: %v %s", err, out)
	}
}
