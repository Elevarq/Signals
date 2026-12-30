package db

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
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

// TC-EDW-02 / AC-RID-06 (boundary): a missing directory is self-provisioned
// (mkdir -p) and then passes — the export destination is an output directory
// Signals owns. Per RID-R004 (#1036) a SELF-PROVISIONED exchange dir is setgid
// group-writable 2770: group access for the share group, no world bits, and
// setgid so handoff ZIPs inherit the share group.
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
	if got := info.Mode().Perm(); got != 0o770 {
		t.Errorf("self-provisioned export dir mode = %o, want 0770 (group rwx, no world bits — RID-R004)", got)
	}
	if info.Mode()&os.ModeSetgid == 0 {
		t.Errorf("self-provisioned export dir lacks the setgid bit (RID-R004 group inheritance)")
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
	if !strings.Contains(msg, "read-write") || strings.Contains(msg, "chown") {
		t.Fatalf("error should explain how to check the mount safely, got: %v", err)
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

func TestPreflightNestedUmask(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	old := syscall.Umask(0077)
	defer syscall.Umask(old)
	dest := filepath.Join(root, "one", "two", "out")
	if err := PreflightExportDirWritable(dest); err != nil {
		t.Fatal(err)
	}
	for dir := dest; dir != root; dir = filepath.Dir(dir) {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode()&(os.ModeSetgid|os.ModePerm) != os.ModeSetgid|0770 {
			t.Errorf("%s: %v, want setgid 0770", dir, info.Mode())
		}
	}
	if info, err := os.Stat(root); err != nil || info.Mode()&(os.ModeSetgid|os.ModePerm) != 0700 {
		t.Fatalf("existing parent changed: %v %v", info, err)
	}
}

func TestExportProtection(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "probe")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := ProtectExportFile(f); err != nil {
		t.Fatal(err)
	}
	info, err := f.Stat()
	if err != nil || info.Mode().Perm() != 0640 {
		t.Fatalf("protection: %v %v", info, err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if ProtectExportFile(f) == nil {
		t.Fatal("ignored descriptor failure")
	}
}
