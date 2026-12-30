package doctor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// C1 config discovery (#1178) — a bare `signalsctl doctor` must locate the
// shipped customer configuration exactly as the daemon does (CCF-R001),
// while explicit paths keep absolute precedence.
//
// Spec:        specifications/doctor.md (FC-DOC-09, FC-DOC-10)
// Acceptance:  specifications/doctor.acceptance.md (TC-DOC-14..17)
//
// The tests exercise the `.` leg of the shared discovery list via t.Chdir;
// the `/etc/signals` leg is the same code path and is proven on the real
// shipped layout by the installer-e2e doctor leg.
// ---------------------------------------------------------------------------

const discoveryFacadeConfig = `export_directory: /srv/signals/exchange
databases:
  - label: t1
    engine: postgresql
    host: 127.0.0.1
    database: postgres
    username: monitor
`

// skipIfHostHasEtcSignals guards the cwd-leg fixtures: the /etc/signals leg
// precedes "." in discovery, so a dev host with an installed Signals config
// would shadow the temp-dir fixtures and misreport these tests.
func skipIfHostHasEtcSignals(t *testing.T) {
	t.Helper()
	for _, p := range []string{"/etc/signals/config.yaml", "/etc/signals/signals.yaml"} {
		if _, err := os.Stat(p); err == nil {
			t.Skipf("host has %s — the /etc leg would shadow the cwd-leg fixtures", p)
		}
	}
}

// TC-DOC-14: with no explicit path, C1 resolves the facade config.yaml the
// way the daemon would and reports the resolved file.
func TestCheckConfigValid_DiscoversCustomerConfig(t *testing.T) {
	skipIfHostHasEtcSignals(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(discoveryFacadeConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	r := CheckConfigValid("")
	if r.Status != StatusOK {
		t.Fatalf("status: got %q, want %q (detail=%q)", r.Status, StatusOK, r.Detail)
	}
	if !strings.Contains(r.Detail, "config.yaml") {
		t.Errorf("detail must name the resolved file; got %q", r.Detail)
	}
}

// TC-DOC-15 / FC-DOC-09: nothing discoverable fails loudly, naming the
// searched locations and the remedy — never a silent defaults-only pass.
func TestCheckConfigValid_NoDiscoverableConfigFailsLoudly(t *testing.T) {
	skipIfHostHasEtcSignals(t)
	t.Chdir(t.TempDir())

	r := CheckConfigValid("")
	if r.Status != StatusFail {
		t.Fatalf("status: got %q, want %q (detail=%q)", r.Status, StatusFail, r.Detail)
	}
	for _, want := range []string{"config.yaml", "signals.yaml", "--config", "SIGNALS_CONFIG"} {
		if !strings.Contains(r.Detail, want) {
			t.Errorf("detail must mention %q (actionable diagnostics); got %q", want, r.Detail)
		}
	}
}

// TC-DOC-16 / FC-DOC-10: ambiguous discovery surfaces the loader's own
// ambiguity message.
func TestCheckConfigValid_AmbiguousDiscoveryFails(t *testing.T) {
	skipIfHostHasEtcSignals(t)
	dir := t.TempDir()
	for _, name := range []string{"config.yaml", "signals.yaml"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(discoveryFacadeConfig), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)

	r := CheckConfigValid("")
	if r.Status != StatusFail {
		t.Fatalf("status: got %q, want %q (detail=%q)", r.Status, StatusFail, r.Detail)
	}
	if !strings.Contains(r.Detail, "keep exactly one") {
		t.Errorf("detail must carry the CCF-R001 ambiguity message; got %q", r.Detail)
	}
}

// TC-DOC-17: an explicit path wins over a discoverable file, unchanged.
func TestCheckConfigValid_ExplicitPathBeatsDiscovery(t *testing.T) {
	skipIfHostHasEtcSignals(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(discoveryFacadeConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	explicitDir := t.TempDir()
	explicit := filepath.Join(explicitDir, "elsewhere.yaml")
	if err := os.WriteFile(explicit, []byte(discoveryFacadeConfig), 0o600); err != nil {
		t.Fatal(err)
	}

	r := CheckConfigValid(explicit)
	if r.Status != StatusOK {
		t.Fatalf("status: got %q, want %q (detail=%q)", r.Status, StatusOK, r.Detail)
	}
	if !strings.Contains(r.Detail, explicit) {
		t.Errorf("detail must name the explicit path, not a discovered one; got %q", r.Detail)
	}
}
