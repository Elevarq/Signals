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
