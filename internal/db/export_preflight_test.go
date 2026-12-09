package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Elevarq/Signals#882 — when scheduled export targets a LOCAL directory, that
// directory must be self-provisioned and probed for writability at the
// config-validate phase, so a root-owned export dest fails loud at BOOT with
// the remedy (chown to the Signals runtime uid) instead of LATE at the first
// delivery as "create temp: ... permission denied".

// TC-EDW-01 (normal): an existing writable directory passes.
func TestPreflightExportDirWritable_WritableDir(t *testing.T) {
	dir := t.TempDir()
	if err := PreflightExportDirWritable(dir); err != nil {
		t.Fatalf("writable export dir should pass preflight, got: %v", err)
	}
}

// TC-EDW-02 (boundary): a missing directory is self-provisioned (mkdir -p) and
// then passes — the export destination is an output directory Signals owns.
func TestPreflightExportDirWritable_SelfProvisionsMissingDir(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "nested", "out")
	if err := PreflightExportDirWritable(dest); err != nil {
		t.Fatalf("missing export dir should be created and pass, got: %v", err)
	}
	info, err := os.Stat(dest)
	if err != nil {
		t.Fatalf("export dir should exist after preflight: %v", err)
	}
	if !info.IsDir() {
		t.Fatalf("preflight should have created a directory at %s", dest)
	}
}

// TC-EDW-03 (invalid): a non-writable directory fails with the remedy naming
// the uid; no leftover probe file remains.
func TestPreflightExportDirWritable_NotWritable(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("running as root defeats directory permission checks")
	}
	dir := t.TempDir()
	ro := filepath.Join(dir, "ro")
	if err := os.Mkdir(ro, 0o500); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	// Restore write bit so t.TempDir cleanup can remove it.
	t.Cleanup(func() { _ = os.Chmod(ro, 0o700) })

	err := PreflightExportDirWritable(ro)
	if err == nil {
		t.Fatal("non-writable export dir should fail preflight")
	}
	msg := err.Error()
	if !strings.Contains(msg, "not writable") {
		t.Fatalf("error should say the directory is not writable, got: %v", err)
	}
	if !strings.Contains(msg, "uid") {
		t.Fatalf("error should name the uid, got: %v", err)
	}
	if !strings.Contains(msg, "fsGroup") {
		t.Fatalf("error should name the K8s fsGroup remedy, got: %v", err)
	}

	// No leftover probe file must remain in the directory. The dir is mode
	// 0o500 (readable), so a listing still succeeds.
	entries, rerr := os.ReadDir(ro)
	if rerr != nil {
		t.Fatalf("read export dir: %v", rerr)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".signals-export-writecheck-") {
			t.Fatalf("probe file left behind: %s", e.Name())
		}
	}
}
