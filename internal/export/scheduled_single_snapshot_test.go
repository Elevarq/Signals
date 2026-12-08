// Copyright (c) 2026 Scantr LLC. All rights reserved.
// Elevarq is a trade name of Scantr LLC.
// This file is part of Elevarq Signals. Use is governed by the
// commercial license at LICENSE in the repository root.

package export

import (
	"context"
	"testing"
	"time"
)

// SE-R017 (#865): the scheduled/on-collect exporter must request the
// single-snapshot (collapse) scope for every per-target delivery, so the
// auto-delivered artifact is single-snapshot and the Analyzer analyzes it
// instead of skipping stages 4..8 as a legacy multi-snapshot history_only
// export. This asserts the wiring at the exporter boundary; the collapse
// behaviour itself is proven against the real Builder in the tests package
// (TestExportCollapse_SingleSnapshotArtifact).
func TestScheduledExport_RequestsCollapseToLatestSnapshot(t *testing.T) {
	dest := t.TempDir()
	now := time.Date(2026, 8, 13, 9, 30, 0, 0, time.UTC)
	fw := &fakeWriter{targetIDs: []int64{1, 2}, payload: []byte("zip")}
	e := NewScheduledExporter(fw, dest, "inst", fixedClock(now), nil)

	if _, err := e.ExportLatest(context.Background()); err != nil {
		t.Fatalf("ExportLatest: %v", err)
	}

	if len(fw.capturedOpts) != 2 {
		t.Fatalf("expected 2 WriteTo calls (one per target), got %d", len(fw.capturedOpts))
	}
	for _, o := range fw.capturedOpts {
		if !o.CollapseToLatestSnapshot {
			t.Errorf("scheduled export Options{TargetID:%d} must set CollapseToLatestSnapshot", o.TargetID)
		}
		if o.All || o.SnapshotID != "" {
			t.Errorf("scheduled export must use the collapse scope, not All/SnapshotID: %+v", o)
		}
	}
}
