package tests

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestStandaloneKitManifest is the CIM-R010 guard (#1182, TC-CIM-12): the
// customer compose-kit inventory is canonical in deploy/standalone/MANIFEST,
// two-way against the kit directory, and bundle assemblers read it instead
// of restating the list. v2.0.0-beta.7 shipped without DATABASES.md and
// CONFIGURATION.md because every assembler enumerated files ad hoc — this
// guard makes that omission shape impossible.
func TestStandaloneKitManifest(t *testing.T) {
	kitDir := filepath.Dir(standaloneComposePath())
	raw, err := os.ReadFile(filepath.Join(kitDir, "MANIFEST"))
	if err != nil {
		t.Fatalf("canonical kit manifest missing: %v", err)
	}
	if !strings.HasSuffix(string(raw), "\n") {
		t.Error("MANIFEST must end with a newline — a shell `read` loop silently drops a final unterminated line (the beta.7 omission shape)")
	}

	var entries []string
	seen := map[string]bool{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if seen[line] {
			t.Errorf("MANIFEST lists %q twice", line)
		}
		seen[line] = true
		entries = append(entries, line)
	}
	if len(entries) < 8 {
		t.Fatalf("MANIFEST lists only %d files — the kit has more; guard would be vacuous", len(entries))
	}
	for _, required := range []string{"INSTALL.md", "DATABASES.md", "CONFIGURATION.md", "STORAGE.md", "config.yaml"} {
		if !seen[required] {
			t.Errorf("MANIFEST is missing the required customer document %q", required)
		}
	}

	// Direction 1: every MANIFEST entry exists in the kit directory.
	for _, entry := range entries {
		if strings.Contains(entry, "/") {
			t.Errorf("MANIFEST entry %q must be a bare kit filename", entry)
			continue
		}
		if _, err := os.Stat(filepath.Join(kitDir, entry)); err != nil {
			t.Errorf("MANIFEST entry %q does not exist in the kit directory: %v", entry, err)
		}
	}

	// Direction 2: every customer-facing kit file is a MANIFEST entry.
	// signals-install.sh is the native-install artifact (release-binaries
	// path), the single allowlisted non-member; MANIFEST lists itself not.
	allowlisted := map[string]bool{"MANIFEST": true, "signals-install.sh": true}
	dirEntries, err := os.ReadDir(kitDir)
	if err != nil {
		t.Fatal(err)
	}
	var missing []string
	for _, de := range dirEntries {
		name := de.Name()
		if de.IsDir() {
			t.Errorf("unexpected directory %q in the kit — MANIFEST entries are flat filenames, so a subdirectory would be invisible to every bundle (restructure or extend CIM-R010 first)", name)
			continue
		}
		if allowlisted[name] {
			continue
		}
		if !seen[name] {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	for _, name := range missing {
		t.Errorf("kit file %q is not in MANIFEST — it would be silently omitted from every bundle (the beta.7 defect shape)", name)
	}

	// Assemblers read the MANIFEST; they never restate the list — neither
	// for the copy step nor for CHECKSUMS.txt (a hardcoded sha256sum argv
	// list reproduces the beta.7 omission inside the integrity file itself,
	// where `sha256sum -c` cannot see it). The reference must be a real
	// read construct, not a mention in a comment.
	e2e, err := os.ReadFile("../scripts/release-gates/ci-infra/installer-e2e.sh")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(e2e), `< "${REPO_ROOT}/deploy/standalone/MANIFEST"`) {
		t.Error("installer-e2e.sh does not READ deploy/standalone/MANIFEST (redirect construct) for its bundle (CIM-R010)")
	}
	if strings.Contains(string(e2e), "{INSTALL.md,STORAGE.md,DATABASES.md,") {
		t.Error("installer-e2e.sh still restates the kit copy list as a brace enumeration — assemblers must read the MANIFEST (CIM-R010)")
	}
	if strings.Contains(string(e2e), "sha256sum INSTALL.md ") {
		t.Error("installer-e2e.sh still restates the kit list in the sha256sum argv — CHECKSUMS.txt coverage must come from the MANIFEST (CIM-R010)")
	}
}
