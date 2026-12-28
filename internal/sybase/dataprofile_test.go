//go:build ase_freetds

package sybase

import (
	"context"
	"sort"
	"testing"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// AC-ADP-01/02 — exact counts, sizes, keyless flags (fixture:
// scripts/dev/ase-fixture-keyless.sql).
func TestLive_ASEDataProfile(t *testing.T) {
	cfg := liveConfig(t)
	cfg.Databases = []string{"pubs2"}
	area, err := CollectDataProfile(context.Background(), cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if area.Status != migrationsnapshot.StatusCollected || len(area.Databases) != 1 {
		t.Fatalf("area = %s (%s), scopes %d", area.Status, area.StatusDetail, len(area.Databases))
	}
	byName := map[string]migrationsnapshot.TableProfile{}
	for _, tb := range area.Databases[0].Tables {
		byName[tb.Name] = tb
	}

	titles, ok := byName["titles"]
	if !ok {
		t.Fatal("titles entry missing")
	}
	if titles.RowCount != 18 {
		t.Fatalf("titles row_count = %d, want 18 (exact)", titles.RowCount)
	}
	if titles.ReservedPages <= 0 || titles.UsedPages <= 0 || titles.DataPages <= 0 || titles.AvgRowLength <= 0 {
		t.Fatalf("titles sizes = %+v", titles)
	}
	if titles.Keyless {
		t.Fatal("titles has a unique index; keyless must be absent")
	}

	kl, ok := byName["meta_keyless"]
	if !ok {
		t.Fatal("fixture table meta_keyless missing (apply scripts/dev/ase-fixture-keyless.sql)")
	}
	if !kl.Keyless {
		t.Fatalf("meta_keyless must be flagged keyless: %+v", kl)
	}
	if kd, ok := byName["meta_keyed"]; !ok || kd.Keyless {
		t.Fatalf("meta_keyed (unique index only) must not be keyless: %+v (present %v)", kd, ok)
	}

	if !sort.SliceIsSorted(area.Databases[0].Tables, func(i, j int) bool {
		return area.Databases[0].Tables[i].Name < area.Databases[0].Tables[j].Name
	}) {
		t.Fatal("table entries not canonically ordered")
	}
}

// AC-ADP-03 — privilege denial is a classified scope.
func TestLive_ASEDataProfilePrivileges(t *testing.T) {
	cfg := liveConfig(t)
	cfg.User, cfg.Password = "lowpriv", "lowpriv123"
	cfg.Databases = []string{"privtest"}
	area, err := CollectDataProfile(context.Background(), cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if len(area.Databases) != 1 {
		t.Fatalf("scopes = %+v", area.Databases)
	}
	s := area.Databases[0]
	if s.Status != migrationsnapshot.StatusInsufficientPrivileges || s.StatusDetail == "" || len(s.Tables) != 0 {
		t.Fatalf("privtest scope = %+v", s)
	}
}

// AC-ADP-06 — #1098 parity: next identity for identity tables only.
func TestLive_ASEDataProfileNextIdentity(t *testing.T) {
	cfg := liveConfig(t)
	cfg.Databases = []string{"pubs2"}
	area, err := CollectDataProfile(context.Background(), cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	byName := map[string]migrationsnapshot.TableProfile{}
	for _, tb := range area.Databases[0].Tables {
		byName[tb.Name] = tb
	}
	ol, ok := byName["order_lines"]
	if !ok {
		t.Fatal("order_lines missing (apply scripts/dev/ase-fixture-computed.sql)")
	}
	if ol.NextIdentity < 1 {
		t.Fatalf("order_lines next_identity = %d, want >= 1", ol.NextIdentity)
	}
	if titles := byName["titles"]; titles.NextIdentity != 0 {
		t.Fatalf("titles has no identity column; next_identity must be absent, got %d", titles.NextIdentity)
	}
}
