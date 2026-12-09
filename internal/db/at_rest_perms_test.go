package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// At-rest permission guards for the SQLite store (#864, SAR-R001):
// the db file and any WAL/SHM sidecar Open creates must be mode 0600,
// so the moderately-sensitive snapshot metadata is never group/world
// readable on a shared volume.

func mustMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Errorf("%s mode = %o, want %o", path, got, want)
	}
}

// AC-SAR-01 (normal): db + sidecars are 0600 after Open (WAL on).
func TestOpen_DBAndSidecarsAre0600(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("running as root defeats file permission checks")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "signals.db")

	store, err := Open(path, true)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	// Force a write so the WAL/SHM sidecars exist, then the modes set at
	// Open time are what we assert.
	if _, err := store.SQL().Exec("CREATE TABLE t (x INTEGER)"); err != nil {
		t.Fatalf("exec: %v", err)
	}

	mustMode(t, path, 0o600)
	// Sidecars exist only in WAL mode after a write; assert 0600 when present.
	for _, sidecar := range []string{path + "-wal", path + "-shm"} {
		if _, serr := os.Stat(sidecar); serr == nil {
			mustMode(t, sidecar, 0o600)
		}
	}
}

// AC-SAR-01 (boundary): non-WAL Open still creates the db file at 0600.
func TestOpen_NonWALDBIs0600(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("running as root defeats file permission checks")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "signals.db")

	store, err := Open(path, false)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	mustMode(t, path, 0o600)
}

// SAR-R001 / FC (complementary to AC-SAR-02): an unwritable data directory
// also fails loud at Open (the file cannot be created). This is the create-path
// sibling of the chmod-path AC-SAR-02 test below — both prove Open never
// silently succeeds when it cannot establish the required 0600 state.
func TestOpen_UnwritableDirFailsLoud(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("running as root defeats directory permission checks")
	}
	dir := t.TempDir()
	ro := filepath.Join(dir, "ro")
	if err := os.Mkdir(ro, 0o500); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	_, err := Open(filepath.Join(ro, "signals.db"), true)
	if err == nil {
		t.Fatal("Open into an unwritable directory should fail loud")
	}
}

// AC-SAR-02 (boundary, SAR-R001/FC): a main db file that cannot be chmod'd makes
// Open fail loud, naming the path — never a silent success. We create the db
// file, then strip all permissions from its parent so the file can no longer be
// traversed-to or chmod'd to 0600; Open must return an error naming the path.
func TestOpen_ChmodFailureFailsLoud(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("running as root bypasses filesystem permission checks")
	}
	dir := t.TempDir()
	sub := filepath.Join(dir, "d")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	dbPath := filepath.Join(sub, "signals.db")
	if err := os.WriteFile(dbPath, nil, 0o600); err != nil {
		t.Fatalf("seed db file: %v", err)
	}
	if err := os.Chmod(sub, 0o000); err != nil {
		t.Fatalf("chmod parent: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(sub, 0o700) })

	_, err := Open(dbPath, false)
	if err == nil {
		t.Fatal("Open on a db file that cannot be chmod'd must fail loud, not succeed silently")
	}
	if !strings.Contains(err.Error(), "signals.db") {
		t.Errorf("fail-loud error must name the path, got: %v", err)
	}
}
