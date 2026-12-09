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

// AC-SAR-03 (normal): the scheduled export's final file is the cross-uid
// HANDOFF artifact, created mode 0644 (world-read so a different-uid Analyzer
// picks it up from a shared inbox with zero cross-uid config; safe because it
// holds no secrets and authenticity is the signed manifest), and no temp file
// remains (#871, SAR-R002).
func TestScheduledExport_FinalFileIs0644(t *testing.T) {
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
	if got := info.Mode().Perm(); got != 0o644 {
		t.Errorf("final handoff file mode = %o, want 0644 (world-read for cross-uid pickup)", got)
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

// #871/#882 (SAR-R002): the export destination directory must be
// world-traversable and the handoff ZIP world-readable INDEPENDENT of the
// process umask, so a different-UID consumer can traverse the directory and
// read the ZIP with zero cross-UID ownership config. The prior directory mode
// (0700 preflight) and umask-masked MkdirAll/OpenFile broke cross-UID pickup
// under a restrictive umask. This reproduces the JKL "cannot write snapshots to
// the shared disk" failure shape and guards the fix.
func TestScheduledExport_DirAndFileSurviveRestrictiveUmask(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("running as root defeats permission checks")
	}
	// A hostile umask that, without an explicit chmod, would mask 0755->0700
	// (dir) and 0644->0600 (file), both of which block a different-UID consumer.
	old := syscall.Umask(0o077)
	defer syscall.Umask(old)

	dest := filepath.Join(t.TempDir(), "exports") // not pre-created: exporter mkdirs it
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

	di, err := os.Stat(dest)
	if err != nil {
		t.Fatalf("stat dest dir: %v", err)
	}
	// Others must have r-x on the directory (traversal + listing).
	if got := di.Mode().Perm(); got&0o005 != 0o005 {
		t.Errorf("export dir mode = %o, want world-traversable (o+rx); a different-UID consumer cannot reach the handoff ZIP", got)
	}

	fi, err := os.Stat(paths[0])
	if err != nil {
		t.Fatalf("stat handoff file: %v", err)
	}
	if got := fi.Mode().Perm(); got != 0o644 {
		t.Errorf("handoff file mode = %o, want 0644 regardless of umask", got)
	}
}
