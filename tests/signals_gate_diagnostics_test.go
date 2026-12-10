package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TC-RGD-03 (#923): every provisioning stage sources the capture helper and its
// on_exit trap invokes capture_gate_diagnostics BEFORE cleanup, re-exiting with
// the saved rc. Static (no exec) regression; the runtime ordering + exit-code
// preservation + secret redaction are exercised by
// scripts/release-gates/ci-infra/gate-diagnostics-test.sh (CI job
// gate-diagnostics-selftest). Spec: specifications/release-gate-diagnostics.md.
func TestProvisioningScripts_WireDiagnosticsBeforeCleanup(t *testing.T) {
	dir := filepath.Join(repoRoot(t), "scripts", "release-gates", "ci-infra")
	for _, name := range []string{"provision-k8s.sh", "provision-jkl.sh", "provision-storage.sh"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		s := string(b)
		if !strings.Contains(s, "capture-gate-diagnostics.sh") {
			t.Errorf("%s does not source the capture helper", name)
		}
		if !strings.Contains(s, "trap on_exit EXIT") {
			t.Errorf("%s does not install on_exit as the EXIT trap", name)
		}
		// Isolate the on_exit line and assert capture precedes cleanup, with exit rc.
		i := strings.Index(s, "on_exit()")
		if i < 0 {
			t.Errorf("%s has no on_exit trap function", name)
			continue
		}
		line := s[i:]
		if nl := strings.IndexByte(line, '\n'); nl >= 0 {
			line = line[:nl]
		}
		capIdx := strings.Index(line, "capture_gate_diagnostics")
		clnIdx := strings.Index(line, "cleanup")
		if capIdx < 0 || clnIdx < 0 || capIdx > clnIdx {
			t.Errorf("%s on_exit must call capture_gate_diagnostics BEFORE cleanup; got: %s", name, line)
		}
		if !strings.Contains(line, `exit "${rc}"`) {
			t.Errorf("%s on_exit must re-exit with the saved rc; got: %s", name, line)
		}
	}
}
