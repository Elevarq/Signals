package postgres

import (
	"context"
	"sort"
	"testing"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// AC-PRC-01..04 — GUCs, honest zeros, the fixture publication, size
// inputs (fixture: scripts/dev/pg-fixture-replication.sql).
func TestLive_PGReplication(t *testing.T) {
	area, err := CollectReplication(context.Background(), liveCfg(t))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if area.Status != migrationsnapshot.StatusCollected {
		t.Fatalf("area = %s (%s)", area.Status, area.StatusDetail)
	}

	// AC-PRC-01 — GUCs verbatim.
	if area.WALLevel != "replica" || area.MaxReplicationSlots != "10" ||
		area.MaxWALSenders != "10" || area.SyncStandbyNames != "" {
		t.Fatalf("GUCs = %q/%q/%q/%q", area.WALLevel, area.MaxReplicationSlots, area.MaxWALSenders, area.SyncStandbyNames)
	}

	// AC-PRC-02 — honest zeros.
	if len(area.Slots) != 0 || area.StandbyCount != 0 {
		t.Fatalf("slots/standbys = %d/%d", len(area.Slots), area.StandbyCount)
	}

	// AC-PRC-03 — the fixture publication; no subscriptions.
	pubFound := false
	for _, p := range area.Publications {
		if p.Name == "blocker_pub" && !p.AllTables {
			pubFound = true
		}
	}
	if !pubFound {
		t.Fatalf("blocker_pub missing (apply scripts/dev/pg-fixture-replication.sql): %+v", area.Publications)
	}
	if len(area.Subscriptions) != 0 {
		t.Fatalf("subscriptions must be empty: %+v", area.Subscriptions)
	}

	// AC-PRC-04 — size inputs, ordered size-desc then name.
	if area.DatabaseSizeBytes <= 0 || len(area.TopRelations) == 0 {
		t.Fatalf("sizes = %d / %d relations", area.DatabaseSizeBytes, len(area.TopRelations))
	}
	if !sort.SliceIsSorted(area.TopRelations, func(i, j int) bool {
		if area.TopRelations[i].Bytes != area.TopRelations[j].Bytes {
			return area.TopRelations[i].Bytes > area.TopRelations[j].Bytes
		}
		return area.TopRelations[i].Name < area.TopRelations[j].Name
	}) {
		t.Fatal("top relations not ordered by size desc, name asc")
	}
	for _, r := range area.TopRelations {
		if r.Bytes <= 0 {
			t.Fatalf("relation with non-positive size: %+v", r)
		}
	}
}
