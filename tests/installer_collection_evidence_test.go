package tests

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TC-MKR-06 (#1042). Exercise the installer's own log parser with a stale
// clean record followed by each candidate. No Docker daemon is needed.
func TestInstallerRejectsSkippedCollection(t *testing.T) {
	src, err := os.ReadFile("../scripts/release-gates/ci-infra/installer-e2e.sh")
	if err != nil {
		t.Fatal(err)
	}
	_, body, ok := strings.Cut(string(src), "assert_collections_clean() {")
	if !ok {
		t.Fatal("installer audit check missing")
	}
	_, body, ok = strings.Cut(body, "python3 -c '")
	if !ok {
		t.Fatal("installer log parser missing")
	}
	parser, _, ok := strings.Cut(body, "\n')")
	if !ok {
		t.Fatal("cannot isolate installer log parser")
	}
	const good = `"collectors_total":4,"collectors_success":1,"collectors_failed":0,"collectors_skipped":3`
	const prefix = `{"audit_event":"collection_completed","status":"success","target":"`
	var history string
	for _, target := range []string{"pg-primary", "pg-analytics", "mysql-reporting", "pg-legacy"} {
		history += prefix + target + `",` + good + "}\n"
	}
	for _, tc := range []struct {
		name, counts string
		pass         bool
	}{
		{"one success plus optional skips", good, true},
		{"all skipped", `"collectors_total":4,"collectors_success":0,"collectors_failed":0,"collectors_skipped":4`, false},
		{"missing successes", `"collectors_total":4,"collectors_failed":0,"collectors_skipped":3`, false},
		{"inconsistent counts", `"collectors_total":4,"collectors_success":1,"collectors_failed":0,"collectors_skipped":4`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command("python3", "-c", parser)
			cmd.Stdin = strings.NewReader(history + prefix + `mysql-reporting",` + tc.counts + "}\n")
			out, err := cmd.CombinedOutput()
			if (err == nil) != tc.pass || (!tc.pass && !strings.Contains(string(out), "mysql-reporting")) {
				t.Errorf("installer log verdict = %s, %v", out, err)
			}
		})
	}
}
