package oracle

import (
	"context"
	"database/sql"

	"errors"
	go_ora "github.com/sijms/go-ora/v2"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// AC-OWC-01 — capability state + license-free usage evidence. The
// test generates its own tracked DML and flushes the monitoring info
// (fixture work under the ceremony's ANALYZE ANY grant — stats
// gathering clears ALL_TAB_MODIFICATIONS, proven live, so committed
// fixture DML is volatile; the COLLECTOR never writes or flushes).
func TestLive_OracleWorkload(t *testing.T) {
	warmTrackedDML(t)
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
	warmTrackedDML(t)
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

// warmTrackedDML performs fixture DML on profile_keyless and flushes
// the monitoring info so ALL_TAB_MODIFICATIONS carries fresh rows.
func warmTrackedDML(t *testing.T) {
	t.Helper()
	cfg := liveCfg(t, "ELEVARQ_MIGRATION")
	conn := go_ora.BuildUrl(cfg.Host, cfg.Port, cfg.Service, cfg.User, cfg.Password, nil)
	db, err := sql.Open("oracle", conn)
	if err != nil {
		t.Fatalf("warm connect: %v", err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.Exec(`insert into profile_keyless values (99, 'w')`); err != nil {
		t.Fatalf("warm insert: %v", err)
	}
	if _, err := db.Exec(`delete from profile_keyless where a = 99`); err != nil {
		t.Fatalf("warm delete: %v", err)
	}
	if _, err := db.Exec(`begin dbms_stats.flush_database_monitoring_info; end;`); err != nil {
		t.Fatalf("warm flush (needs the ceremony ANALYZE ANY grant): %v", err)
	}
}
