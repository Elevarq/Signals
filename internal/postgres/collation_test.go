package postgres

import (
	"context"
	"sort"
	"testing"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// AC-PCC-01/02/03 — posture, versioned collations, dependent indexes
// (fixture: scripts/dev/pg-fixture-collation.sql).
func TestLive_PGCollation(t *testing.T) {
	area, err := CollectCollation(context.Background(), liveCfg(t))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if area.Status != migrationsnapshot.StatusCollected {
		t.Fatalf("area = %s (%s)", area.Status, area.StatusDetail)
	}

	// AC-PCC-01 — posture.
	p := area.Posture
	if p.Collate != "en_US.utf8" || p.Ctype != "en_US.utf8" || p.Provider != "libc" {
		t.Fatalf("posture = %+v", p)
	}
	if p.CollVersion == "" {
		t.Fatal("datcollversion must be recorded on the dev target")
	}
	if p.ICULocale != "" {
		t.Fatalf("libc provider must carry no ICU locale: %q", p.ICULocale)
	}

	// AC-PCC-02 — versioned collations + honest unversioned count.
	if len(area.Collations) == 0 || area.UnversionedCount < 1 {
		t.Fatalf("collations = %d versioned / %d unversioned", len(area.Collations), area.UnversionedCount)
	}
	for _, c := range area.Collations {
		if c.Version == "" {
			t.Fatalf("versioned list carries an unversioned row: %+v", c)
		}
	}
	if !sort.SliceIsSorted(area.Collations, func(i, j int) bool { return area.Collations[i].Name < area.Collations[j].Name }) {
		t.Fatal("collations not canonically ordered")
	}

	// AC-PCC-03 — the fixture's dependent index.
	found := false
	for _, d := range area.DependentIndexes {
		if d.Index == "coll_fixture_name_ix" {
			found = true
			if d.Collation != "en_US.utf8" || d.Version == "" {
				t.Fatalf("dependent index = %+v", d)
			}
		}
	}
	if !found {
		t.Fatalf("coll_fixture_name_ix missing (apply scripts/dev/pg-fixture-collation.sql); have %d deps", len(area.DependentIndexes))
	}
}
