package postgres

import (
	"context"
	"sort"
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// AC-PBC-01/02/03 — blocker facts (fixtures:
// scripts/dev/pg-fixture-blockers.sql).
func TestLive_PGBlockers(t *testing.T) {
	area, err := CollectUpgradeBlockers(context.Background(), liveCfg(t))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if area.Status != migrationsnapshot.StatusCollected {
		t.Fatalf("area = %s (%s)", area.Status, area.StatusDetail)
	}

	// AC-PBC-01 — honest zero + the fixture large object.
	if area.PreparedCount != 0 || len(area.Prepared) != 0 {
		t.Fatalf("prepared = %d / %+v (dev target has none)", area.PreparedCount, area.Prepared)
	}
	if area.LargeObjectCount < 1 {
		t.Fatalf("large_object_count = %d (fixture creates one)", area.LargeObjectCount)
	}

	// AC-PBC-02 — tablespaces.
	names := []string{}
	for _, ts := range area.Tablespaces {
		names = append(names, ts.Name)
		if (ts.Name == "pg_default" || ts.Name == "pg_global") && ts.Location != "" {
			t.Fatalf("built-in tablespace with a location: %+v", ts)
		}
	}
	if !sort.StringsAreSorted(names) || len(names) < 2 {
		t.Fatalf("tablespaces = %v", names)
	}

	// AC-PBC-03 — reg column, ACL shape, event trigger, matview.
	regFound := false
	for _, rc := range area.RegColumns {
		if rc.Table == "blocker_reg" && rc.Column == "target" && rc.Type == "regclass" {
			regFound = true
		}
	}
	if !regFound {
		t.Fatalf("blocker_reg.target regclass column missing: %+v", area.RegColumns)
	}
	if !strings.Contains(area.PublicSchemaACL, "pg_database_owner") {
		t.Fatalf("public ACL = %q (PG15+ shape expected)", area.PublicSchemaACL)
	}
	evtFound := false
	for _, ev := range area.EventTriggers {
		if ev.Name == "blocker_evt" && ev.Event == "ddl_command_end" && strings.Contains(ev.Function, "blocker_evt_fn") {
			evtFound = true
		}
	}
	if !evtFound {
		t.Fatalf("blocker_evt missing: %+v", area.EventTriggers)
	}
	mvFound := false
	for _, mv := range area.MatViews {
		if mv.Name == "blocker_mv" && mv.Populated {
			mvFound = true
		}
	}
	if !mvFound {
		t.Fatalf("blocker_mv (populated) missing: %+v", area.MatViews)
	}
}
