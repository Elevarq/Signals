package tests

import (
	"os"
	"os/exec"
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

	assembler, err := os.ReadFile("../scripts/release-gates/private-assets.sh")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(assembler), `(source / "MANIFEST").read_text().splitlines()`) ||
		!strings.Contains(string(assembler), `for n, b in members.items()`) {
		t.Fatal("package files and checksums must derive from MANIFEST")
	}

}

func TestDistributedComposeKit(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "signals-2.0.0-rc.3.tar.gz")
	image := "example.invalid/signals@sha256:" + strings.Repeat("a", 64)
	run := func(args ...string) error {
		cmd := exec.Command("bash", append([]string{"scripts/release-gates/private-assets.sh"}, args...)...)
		cmd.Dir = ".."
		cmd.Stderr = os.Stderr
		return cmd.Run()
	}
	if err := run("kit", archive, image); err != nil {
		t.Fatal(err)
	}
	if err := run("unpack", archive, image, filepath.Join(dir, "good")); err != nil {
		t.Fatal(err)
	}
	if err := run("unpack", archive, image+"b", filepath.Join(dir, "bad")); err == nil {
		t.Fatal("wrong image accepted")
	}
	if err := os.WriteFile(archive, []byte("not a tar"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run("unpack", archive, image, filepath.Join(dir, "corrupt")); err == nil {
		t.Fatal("bad archive accepted")
	}
}
