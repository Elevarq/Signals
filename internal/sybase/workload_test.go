//go:build ase_freetds

package sybase

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"

	freetds "github.com/minus5/gofreetds"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// AC-AWC-01 — usage evidence under full capability.
func TestLive_ASEWorkloadUsage(t *testing.T) {
	cfg := liveConfig(t)
	cfg.Databases = []string{"pubs2"}
	// Warm pubs2 so titles carries activity (the collector itself is
	// read-only; warming is test fixture work).
	warm, err := Collect(context.Background(), cfg)
	if err != nil || warm.Status != migrationsnapshot.StatusCollected {
		t.Fatalf("warm-up collect: %v (%+v)", err, warm.Status)
	}

	area, err := CollectWorkload(context.Background(), cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if area.Status != migrationsnapshot.StatusCollected {
		t.Fatalf("area status = %s (%s)", area.Status, area.StatusDetail)
	}
	seen := map[string]int{}
	for _, p := range area.MonitoringConfig {
		seen[p.Name] = p.Value
	}
	for _, opt := range []string{"enable monitoring", "per object statistics active", "object lockwait timing"} {
		if v, ok := seen[opt]; !ok || v != 1 {
			t.Fatalf("capability block must record %q = 1, got %v (present %v)", opt, v, ok)
		}
	}
	if len(area.Databases) != 1 || area.Databases[0].Name != "pubs2" {
		t.Fatalf("scopes = %+v", area.Databases)
	}
	var titles *migrationsnapshot.UsageEntry
	rows := area.Databases[0].ObjectUsage
	for i := range rows {
		if rows[i].Object == "titles" {
			titles = &rows[i]
		}
		if rows[i].LogicalReads < 0 || rows[i].Operations < 0 || rows[i].UsedCount < 0 {
			t.Fatalf("negative counter: %+v", rows[i])
		}
	}
	if titles == nil {
		t.Fatalf("titles usage row missing (have %d rows)", len(rows))
	}
	if !sort.SliceIsSorted(rows, func(i, j int) bool {
		if rows[i].Object != rows[j].Object {
			return rows[i].Object < rows[j].Object
		}
		return rows[i].IndexID < rows[j].IndexID
	}) {
		t.Fatal("usage rows not canonically ordered")
	}
}

// AC-AWC-02 — capability gap named, mon tables untouched. The test
// toggles one required option off and restores it (fixture work on the
// dedicated dev server; the COLLECTOR never writes, INV-AWC-03).
func TestLive_ASEWorkloadCapabilityGap(t *testing.T) {
	cfg := liveConfig(t)
	cfg.Databases = []string{"pubs2"}
	toggle(t, cfg, "per object statistics active", 0)
	defer toggle(t, cfg, "per object statistics active", 1)

	area, err := CollectWorkload(context.Background(), cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if area.Status != migrationsnapshot.StatusUnavailable {
		t.Fatalf("area status = %s, want unavailable", area.Status)
	}
	if !strings.Contains(area.StatusDetail, "per object statistics active") {
		t.Fatalf("detail must name the missing option verbatim, got %q", area.StatusDetail)
	}
	if strings.Contains(area.StatusDetail, "monOpenObjectActivity") || strings.Contains(area.StatusDetail, "12052") {
		t.Fatalf("mon tables must not be queried blind (INV-AWC-02): %q", area.StatusDetail)
	}
	found := false
	for _, p := range area.MonitoringConfig {
		if p.Name == "per object statistics active" && p.Value == 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("capability block must record the 0: %+v", area.MonitoringConfig)
	}
	if len(area.Databases) != 0 {
		t.Fatalf("no scopes under a failed gate, got %d", len(area.Databases))
	}
}

// toggle flips a dynamic monitoring option on the dedicated dev server
// (test fixture work; restored by the caller's defer).
func toggle(t *testing.T, cfg Config, option string, value int) {
	t.Helper()
	conn, err := connectForTest(cfg)
	if err != nil {
		t.Fatalf("toggle connect: %v", err)
	}
	defer conn.Close()
	if _, err := conn.Exec("sp_configure '" + option + "', " + map[int]string{0: "0", 1: "1"}[value]); err != nil {
		t.Fatalf("toggle %s=%d: %v", option, value, err)
	}
}

// connectForTest opens a raw test connection with the collector's DSN
// convention.
func connectForTest(cfg Config) (*freetds.Conn, error) {
	return freetds.NewConn(fmt.Sprintf(
		"host=%s:%d;user=%s;pwd=%s;compatibility_mode=sybase", cfg.Host, cfg.Port, cfg.User, cfg.Password))
}
