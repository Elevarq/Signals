package oracle

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// AC-OWC-01 — capability state + license-free usage evidence.
func TestLive_OracleWorkload(t *testing.T) {
	area, err := CollectWorkload(context.Background(), liveCfg(t, "ELEVARQ_MIGRATION"))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if area.Status != migrationsnapshot.StatusCollected {
		t.Fatalf("area = %s (%s)", area.Status, area.StatusDetail)
	}
	found := false
	for _, p := range area.MonitoringConfig {
		if p.Name == "control_management_pack_access" && p.TextValue != "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("capability block must carry control_management_pack_access: %+v", area.MonitoringConfig)
	}
	if len(area.Databases) != 1 || area.Databases[0].Name != "ELEVARQ_MIGRATION" {
		t.Fatalf("scopes = %+v", area.Databases)
	}
	rows := area.Databases[0].ObjectUsage
	var keyless *migrationsnapshot.UsageEntry
	for i := range rows {
		if rows[i].Object == "PROFILE_KEYLESS" {
			keyless = &rows[i]
		}
	}
	if keyless == nil || keyless.RowsInserted < 1 || keyless.Since == "" {
		t.Fatalf("PROFILE_KEYLESS usage = %+v (fixture DML tracked)", keyless)
	}
	if !sort.SliceIsSorted(rows, func(i, j int) bool { return rows[i].Object < rows[j].Object }) {
		t.Fatal("usage rows not canonically ordered")
	}
}

// AC-OWC-02 — capability gap named; license-free collection proceeds.
func TestLive_OracleWorkloadCapabilityGap(t *testing.T) {
	orig := readPackAccess
	readPackAccess = func(ctx context.Context, db *sql.DB) (string, error) {
		return "", errors.New("v$parameter: ORA-00942 injected")
	}
	defer func() { readPackAccess = orig }()

	area, err := CollectWorkload(context.Background(), liveCfg(t, "ELEVARQ_MIGRATION"))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if !strings.Contains(area.StatusDetail, "ORA-00942") {
		t.Fatalf("area detail must name the capability gap, got %q", area.StatusDetail)
	}
	for _, p := range area.MonitoringConfig {
		if p.Name == "control_management_pack_access" {
			t.Fatalf("capability entry must be absent on the gap: %+v", p)
		}
	}
	if len(area.Databases) != 1 || len(area.Databases[0].ObjectUsage) == 0 {
		t.Fatalf("license-free usage must still collect: %+v", area.Databases)
	}
}

// AC-OWC-03 — the licensing boundary holds at source level (B3).
func TestOracleWorkloadLicensingBoundary(t *testing.T) {
	src, err := os.ReadFile("workload.go")
	if err != nil {
		t.Fatal(err)
	}
	upper := strings.ToUpper(string(src))
	for _, banned := range []string{"ACTIVE_SESSION_HISTORY", "DBA_HIST", "V$SQL"} {
		if strings.Contains(upper, banned) {
			t.Fatalf("licensed/deferred surface %q must not appear in the collector (B3)", banned)
		}
	}
}
