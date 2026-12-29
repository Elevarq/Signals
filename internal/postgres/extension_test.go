package postgres

import (
	"context"
	"sort"
	"testing"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// AC-PEC-01/02/03 — installed extensions, available pair, empty
// requires (fixture: scripts/dev/pg-fixture-extensions.sql).
func TestLive_PGExtensions(t *testing.T) {
	area, err := CollectExtensions(context.Background(), liveCfg(t))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if area.Status != migrationsnapshot.StatusCollected {
		t.Fatalf("area = %s (%s)", area.Status, area.StatusDetail)
	}
	byName := map[string]migrationsnapshot.ExtensionFact{}
	for _, e := range area.Extensions {
		byName[e.Name] = e
	}
	pl, ok := byName["plpgsql"]
	if !ok || pl.Version == "" || pl.Schema != "pg_catalog" || pl.Relocatable {
		t.Fatalf("plpgsql = %+v (present %v)", pl, ok)
	}
	ss, ok := byName["pg_stat_statements"]
	if !ok || ss.Version == "" || !ss.Relocatable {
		t.Fatalf("pg_stat_statements = %+v (apply scripts/dev/pg-fixture-extensions.sql)", ss)
	}
	if ss.Available == "" || ss.Available != ss.Version {
		t.Fatalf("available-vs-installed pair = %q vs %q", ss.Available, ss.Version)
	}
	if !sort.SliceIsSorted(area.Extensions, func(i, j int) bool { return area.Extensions[i].Name < area.Extensions[j].Name }) {
		t.Fatal("extensions not canonically ordered")
	}
	if len(area.Requires) != 0 {
		t.Fatalf("dev target's extensions are independent; requires must be empty, got %+v", area.Requires)
	}
}
