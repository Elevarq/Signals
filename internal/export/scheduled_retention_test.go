// Copyright (c) 2026 Scantr LLC. All rights reserved.
// Elevarq is a trade name of Scantr LLC.
// This file is part of Elevarq Signals. Use is governed by the
// commercial license at LICENSE in the repository root.

package export

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func zipsFor(t *testing.T, dest, inst string, targetID int64) []string {
	t.Helper()
	m, err := filepath.Glob(filepath.Join(dest, inst+"-t"+itoa(targetID)+"-*.zip"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	return m
}

func itoa(n int64) string {
	// small helper so the test does not import strconv just for this.
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

// #385 — ExportMaxFiles keeps only the newest N ZIPs per target; each cycle
// prunes this instance's older exports.
func TestScheduledExporter_Retention_MaxFiles(t *testing.T) {
	dest := t.TempDir()
	fw := &fakeWriter{targetIDs: []int64{1}, payload: []byte("PK\x03\x04zip")}
	base := time.Date(2026, 8, 14, 9, 30, 0, 0, time.UTC)
	clk := base
	se := NewScheduledExporter(fw, dest, "signals-prod-1", func() time.Time { return clk }, nil)
	se.SetRetention(0, 2) // keep newest 2

	for i := 0; i < 5; i++ {
		clk = base.Add(time.Duration(i) * time.Minute) // distinct timestamp per cycle
		if _, err := se.ExportLatest(context.Background()); err != nil {
			t.Fatalf("cycle %d: ExportLatest: %v", i, err)
		}
	}

	got := zipsFor(t, dest, "signals-prod-1", 1)
	if len(got) != 2 {
		t.Fatalf("after 5 cycles with max_files=2, want 2 ZIPs, got %d: %v", len(got), got)
	}
	// The two survivors must be the newest two timestamps (cycles 3 and 4).
	for _, want := range []string{
		"signals-prod-1-t1-20260814T093300.000000000Z.zip",
		"signals-prod-1-t1-20260814T093400.000000000Z.zip",
	} {
		if _, err := os.Stat(filepath.Join(dest, want)); err != nil {
			t.Errorf("newest survivor %q missing: %v", want, err)
		}
	}
}

// #385 — ExportRetentionDays deletes ZIPs older than the cutoff by mtime.
func TestScheduledExporter_Retention_Days(t *testing.T) {
	dest := t.TempDir()
	now := time.Date(2026, 8, 14, 9, 30, 0, 0, time.UTC)
	se := NewScheduledExporter(
		&fakeWriter{targetIDs: []int64{7}},
		dest, "signals-prod-1", func() time.Time { return now }, nil,
	)
	se.SetRetention(2, 0) // 2-day age bound

	mk := func(name string, age time.Duration) {
		p := filepath.Join(dest, name)
		if err := os.WriteFile(p, []byte("z"), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		mt := now.Add(-age)
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatalf("chtimes %s: %v", name, err)
		}
	}
	// The generated timestamps are recent. Only the mtimes are old.
	mk(se.exportFilenameAt(7, now.Add(-3*time.Hour)), 5*24*time.Hour)
	mk(se.exportFilenameAt(7, now.Add(-2*time.Hour)), 3*24*time.Hour)
	mk(se.exportFilenameAt(7, now.Add(-time.Hour)), 24*time.Hour)
	// Another instance's file for the same target must NOT be touched.
	mk("other-inst-t7-old.zip", 9*24*time.Hour)

	se.pruneTarget(7)

	if got := zipsFor(t, dest, "signals-prod-1", 7); len(got) != 1 {
		t.Errorf("retention_days=2: want 1 fresh ZIP left, got %d: %v", len(got), got)
	}
	if _, err := os.Stat(filepath.Join(dest, "other-inst-t7-old.zip")); err != nil {
		t.Errorf("another instance's file was pruned (must not be): %v", err)
	}
}

// #385 — the default (0/0) is unbounded: nothing is pruned (pre-#385 behaviour).
func TestScheduledExporter_Retention_UnboundedByDefault(t *testing.T) {
	dest := t.TempDir()
	base := time.Date(2026, 8, 14, 9, 30, 0, 0, time.UTC)
	clk := base
	se := NewScheduledExporter(
		&fakeWriter{targetIDs: []int64{1}, payload: []byte("z")},
		dest, "signals-prod-1", func() time.Time { return clk }, nil,
	)
	// No SetRetention call → 0/0.
	for i := 0; i < 4; i++ {
		clk = base.Add(time.Duration(i) * time.Minute)
		if _, err := se.ExportLatest(context.Background()); err != nil {
			t.Fatalf("cycle %d: %v", i, err)
		}
	}
	if got := zipsFor(t, dest, "signals-prod-1", 1); len(got) != 4 {
		t.Errorf("unbounded default: want all 4 ZIPs, got %d", len(got))
	}
}

// SE-AC-14. A path with brackets is a literal directory. Both directories
// contain the same generated names, as after moving or backing up an exchange.
func TestScheduledExporter_Retention_LiteralDirectory(t *testing.T) {
	for _, policy := range []struct {
		name        string
		days, files int
	}{{"count", 0, 1}, {"age", 1, 0}} {
		t.Run(policy.name, func(t *testing.T) {
			root := t.TempDir()
			dest, sibling := filepath.Join(root, "exchange[1]"), filepath.Join(root, "exchange1")
			now := time.Now().UTC()
			se := NewScheduledExporter(&fakeWriter{targetIDs: []int64{7}, payload: []byte("new")}, dest, "site A", func() time.Time { return now }, nil)
			se.SetRetention(policy.days, policy.files)
			old := now.Add(-48 * time.Hour)
			for _, dir := range []string{dest, sibling} {
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(dir, se.exportFilenameAt(7, old))
				if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(path, old, old); err != nil {
					t.Fatal(err)
				}
			}
			latest := se.exportFilenameAt(7, now)
			if err := os.WriteFile(filepath.Join(sibling, latest), []byte("backup"), 0600); err != nil {
				t.Fatal(err)
			}
			if files, err := se.ExportLatest(t.Context()); err != nil || len(files) != 1 {
				t.Fatalf("published=%v err=%v", files, err)
			}
			oldName := se.exportFilenameAt(7, old)
			if _, err := os.Lstat(filepath.Join(dest, oldName)); !os.IsNotExist(err) {
				t.Errorf("old file in literal exchange survived: %v", err)
			}
			for path, want := range map[string]string{
				filepath.Join(dest, latest):     "new",
				filepath.Join(sibling, oldName): "original",
				filepath.Join(sibling, latest):  "backup",
			} {
				if got, err := os.ReadFile(path); err != nil || string(got) != want {
					t.Errorf("%s changed: got %q err=%v", path, got, err)
				}
			}
		})
	}
}

func TestScheduledExporter_Retention_OtherEntries(t *testing.T) {
	dest := t.TempDir()
	now := time.Now().UTC()
	se := NewScheduledExporter(&fakeWriter{}, dest, "site", func() time.Time { return now }, nil)
	se.SetRetention(1, 1)
	file := func(name string) string { return filepath.Join(dest, name) }
	latest := se.exportFilenameAt(1, now)
	for _, name := range []string{
		latest, se.exportFilenameAt(10, now), "site-t1-notes.zip",
		"site-t1-20261215T000000,000000000Z.zip",
		"site-t1-20261232T000000.000000000Z.zip",
		"site-t1-backup-t1-20261215T000000.000000000Z.zip",
	} {
		if err := os.WriteFile(file(name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		if name != latest {
			old := now.Add(-48 * time.Hour)
			if err := os.Chtimes(file(name), old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	dir := file(se.exportFilenameAt(1, now.Add(time.Second)))
	link := file(se.exportFilenameAt(1, now.Add(2*time.Second)))
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file(latest), link); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadDir(dest)
	if err != nil {
		t.Fatal(err)
	}
	se.pruneTarget(1)
	for _, entry := range before {
		if fi, err := os.Lstat(file(entry.Name())); err != nil || fi.Mode().Type() != entry.Type() {
			t.Errorf("pruned or replaced %s: %v", entry.Name(), err)
		}
	}
}

func TestScheduledExporter_Retention_ExtremeAge(t *testing.T) {
	dest := t.TempDir()
	now := time.Now().UTC()
	se := NewScheduledExporter(&fakeWriter{targetIDs: []int64{7}, payload: []byte("new")}, dest, "site", func() time.Time { return now }, nil)
	se.SetRetention(106752, 1) // One day beyond the largest whole-day time.Duration.
	old := filepath.Join(dest, se.exportFilenameAt(7, now.Add(-time.Hour)))
	if err := os.WriteFile(old, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if files, err := se.ExportLatest(t.Context()); err != nil || len(files) != 1 {
		t.Fatalf("published=%v err=%v", files, err)
	}
	if data, err := os.ReadFile(filepath.Join(dest, se.exportFilenameAt(7, now))); err != nil || string(data) != "new" {
		t.Errorf("large retention age removed the new archive: %v", err)
	}
	if _, err := os.Lstat(old); !os.IsNotExist(err) {
		t.Errorf("count limit not applied: %v", err)
	}
}

func TestScheduledExporter_Retention_PathConsistency(t *testing.T) {
	root := t.TempDir()
	link := filepath.Join(root, "link")
	sub := filepath.Join(root, "other", "sub")
	if err := os.MkdirAll(sub, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(sub, link); err != nil {
		t.Fatal(err)
	}
	dest := link + "/../exchange"
	now := time.Now().UTC()
	se := NewScheduledExporter(&fakeWriter{}, dest, "site", func() time.Time { return now }, nil)
	se.SetRetention(1, 0)
	name := se.exportFilenameAt(7, now.Add(-time.Hour))
	for _, dir := range []string{filepath.Join(root, "exchange"), filepath.Join(root, "other", "exchange")} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte("original"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	old := now.Add(-48 * time.Hour)
	other := filepath.Join(root, "other", "exchange", name)
	if err := os.Chtimes(other, old, old); err != nil {
		t.Fatal(err)
	}
	se.pruneTarget(7)
	for _, path := range []string{filepath.Join(root, "exchange", name), other} {
		if data, err := os.ReadFile(path); err != nil || string(data) != "original" {
			t.Errorf("selection and removal used different paths: %s: %v", path, err)
		}
	}
}
