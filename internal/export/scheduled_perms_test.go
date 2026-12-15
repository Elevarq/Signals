// Copyright (c) 2026 Scantr LLC. All rights reserved.
// Elevarq is a trade name of Scantr LLC.
// This file is part of Elevarq Signals. Use is governed by the
// commercial license at LICENSE in the repository root.

package export

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// AC-SAR-03 (normal): the scheduled export's final file is the shared-storage
// HANDOFF artifact, created mode 0640 — GROUP-read via the one configurable
// share group, inherited from the setgid exchange directory (revised SAR-R002,
// #1036 / epic #1014; supersedes #871's world-read 0644) — and no temp file
// remains. The explicit pre-rename chmod makes the mode umask-proof.
func TestScheduledExport_FinalFileIs0640(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("running as root defeats file permission checks")
	}
	dest := t.TempDir()
	now := time.Date(2026, 8, 13, 9, 30, 0, 0, time.UTC)
	fw := &fakeWriter{targetIDs: []int64{1}, payload: []byte("zip-bytes")}
	e := NewScheduledExporter(fw, dest, "inst", fixedClock(now), nil)

	paths, err := e.ExportLatest(context.Background())
	if err != nil {
		t.Fatalf("ExportLatest: %v", err)
	}
	if len(paths) != 1 {
		t.Fatalf("want 1 written path, got %d", len(paths))
	}

	info, err := os.Stat(paths[0])
	if err != nil {
		t.Fatalf("stat final: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o640 {
		t.Errorf("final handoff file mode = %o, want 0640 (group-read for share-group pickup, SAR-R002)", got)
	}

	// No temp file (dotfile .*.tmp) left behind.
	entries, err := os.ReadDir(dest)
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	for _, en := range entries {
		if strings.HasSuffix(en.Name(), ".tmp") {
			t.Errorf("temp file left behind: %s", filepath.Join(dest, en.Name()))
		}
	}
}

// AC-SAR-10 / AC-RID-05 (boundary): the handoff contract survives a hostile
// umask (revised SAR-R002 / RID-R004, #1036). A directory the exporter
// SELF-PROVISIONS is setgid group-writable 2770 (group access for the share
// group, NO world bits — the pre-#1036 world-traversable 0755 is gone), and
// the final ZIP is 0640 regardless of umask, because both modes are applied
// via explicit chmod (umask-masked MkdirAll/OpenFile alone would strip the
// group bits under umask 0077 and break share-group pickup).
func TestScheduledExport_DirAndFileSurviveRestrictiveUmask(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("running as root defeats permission checks")
	}
	// A hostile umask that, without an explicit chmod, would mask the dir to
	// 0700 and the file to 0600, both of which block a share-group consumer.
	old := syscall.Umask(0o077)
	defer syscall.Umask(old)

	dest := filepath.Join(t.TempDir(), "nested", "exports") // not pre-created: exporter mkdirs it
	now := time.Date(2026, 8, 13, 9, 30, 0, 0, time.UTC)
	fw := &fakeWriter{targetIDs: []int64{1}, payload: []byte("zip-bytes")}
	e := NewScheduledExporter(fw, dest, "inst", fixedClock(now), nil)

	paths, err := e.ExportLatest(context.Background())
	if err != nil {
		t.Fatalf("ExportLatest: %v", err)
	}
	if len(paths) != 1 {
		t.Fatalf("want 1 written path, got %d", len(paths))
	}

	parent, err := os.Stat(filepath.Dir(dest))
	if err != nil || parent.Mode()&(os.ModePerm|os.ModeSetgid) != os.ModeSetgid|0770 {
		t.Errorf("nested parent lacks exchange access: %v %v", parent, err)
	}
	di, err := os.Stat(dest)
	if err != nil {
		t.Fatalf("stat dest dir: %v", err)
	}
	if got := di.Mode().Perm(); got != 0o770 {
		t.Errorf("self-provisioned export dir mode = %o, want 0770 (group rwx, no world bits — RID-R004)", got)
	}
	if di.Mode()&os.ModeSetgid == 0 {
		t.Errorf("self-provisioned export dir lacks the setgid bit — group inheritance for handoff ZIPs is broken (RID-R004)")
	}

	fi, err := os.Stat(paths[0])
	if err != nil {
		t.Fatalf("stat handoff file: %v", err)
	}
	if got := fi.Mode().Perm(); got != 0o640 {
		t.Errorf("handoff file mode = %o, want 0640 regardless of umask (SAR-R002)", got)
	}
}
