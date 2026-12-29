package oracle

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// AC-ODP-01/02/03 — exact counts vs verbatim statistics, own-schema
// sizes, keyless flags (fixtures: oracle-fixture.sql +
// oracle-fixture-profile.sql).
func TestLive_OracleDataProfile(t *testing.T) {
	area, err := CollectDataProfile(context.Background(), liveCfg(t, "ELEVARQ_MIGRATION"))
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

	// AC-ODP-01 — patients: exact count + statistics facts.
	p, ok := byName["PATIENTS"]
	if !ok {
		t.Fatal("PATIENTS missing")
	}
	if p.RowCount < 1 {
		t.Fatalf("patients row_count = %d", p.RowCount)
	}
	if p.StatNumRows == nil || p.StatBlocks == nil || p.LastAnalyzed == "" {
		t.Fatalf("patients statistics facts = %+v", p)
	}
	// intake_scratch: never analyzed — exact count with ABSENT stats.
	scratch, ok := byName["INTAKE_SCRATCH"]
	if !ok {
		t.Fatal("INTAKE_SCRATCH missing")
	}
	if scratch.StatNumRows != nil || scratch.LastAnalyzed != "" {
		t.Fatalf("never-analyzed table must carry no statistics: %+v", scratch)
	}

	// AC-ODP-02 — own-schema segment bytes.
	if p.SizeBytes <= 0 {
		t.Fatalf("patients size_bytes = %d", p.SizeBytes)
	}

	// AC-ODP-03 — keyless flags.
	if kl := byName["PROFILE_KEYLESS"]; !kl.Keyless {
		t.Fatalf("PROFILE_KEYLESS must be keyless: %+v (apply scripts/dev/oracle-fixture-profile.sql)", kl)
	}
	if uq := byName["PROFILE_UQIX"]; uq.Keyless {
		t.Fatalf("PROFILE_UQIX (unique index) must not be keyless: %+v", uq)
	}
	if p.Keyless {
		t.Fatal("PATIENTS (PK) must not be keyless")
	}
}

// AC-ODP-04 — scope classification: absent schema named, others stand.
func TestLive_OracleDataProfileScopes(t *testing.T) {
	area, err := CollectDataProfile(context.Background(), liveCfg(t, "ELEVARQ_MIGRATION", "NO_SUCH_SCHEMA"))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	var missing, fixture *migrationsnapshot.DataProfileDatabase
	for i := range area.Databases {
		switch area.Databases[i].Name {
		case "NO_SUCH_SCHEMA":
			missing = &area.Databases[i]
		case "ELEVARQ_MIGRATION":
			fixture = &area.Databases[i]
		}
	}
	if missing == nil || missing.Status != migrationsnapshot.StatusUnavailable || len(missing.Tables) != 0 {
		t.Fatalf("absent schema scope = %+v", missing)
	}
	if fixture == nil || fixture.Status != migrationsnapshot.StatusCollected || len(fixture.Tables) == 0 {
		t.Fatalf("fixture scope must still collect: %+v", fixture)
	}
}

// AC-ODP-06 — cross-schema sizes: only DBA_SEGMENTS can satisfy this.
func TestLive_OracleDataProfileCrossSchema(t *testing.T) {
	area, err := CollectDataProfile(context.Background(), liveCfg(t, "ELEVARQ_AUX"))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if len(area.Databases) != 1 || area.Databases[0].Status != migrationsnapshot.StatusCollected {
		t.Fatalf("aux scope = %+v", area.Databases)
	}
	var aux *migrationsnapshot.TableProfile
	for i := range area.Databases[0].Tables {
		if area.Databases[0].Tables[i].Name == "AUX_SIZED" {
			aux = &area.Databases[0].Tables[i]
		}
	}
	if aux == nil || aux.RowCount != 1 {
		t.Fatalf("AUX_SIZED = %+v (apply the ceremony fixture)", aux)
	}
	if aux.SizeBytes <= 0 {
		t.Fatalf("AUX_SIZED size_bytes = %d — cross-schema sizing requires DBA_SEGMENTS", aux.SizeBytes)
	}
	if strings.Contains(area.Databases[0].StatusDetail, "fallback") {
		t.Fatalf("no fallback note under the grant: %q", area.Databases[0].StatusDetail)
	}
}

// AC-ODP-07 — the sizing fallback is named, never silent.
func TestLive_OracleDataProfileSizeFallback(t *testing.T) {
	orig := readSegmentSizes
	readSegmentSizes = func(ctx context.Context, db *sql.DB, schema string) (map[string]int64, error) {
		return nil, errors.New("dba_segments: ORA-00942 injected")
	}
	defer func() { readSegmentSizes = orig }()

	area, err := CollectDataProfile(context.Background(), liveCfg(t, "ELEVARQ_MIGRATION"))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	d := area.Databases[0]
	if !strings.Contains(d.StatusDetail, "USER_SEGMENTS fallback") {
		t.Fatalf("scope detail must NAME the fallback, got %q", d.StatusDetail)
	}
	for _, tb := range d.Tables {
		if tb.Name == "PATIENTS" && tb.SizeBytes <= 0 {
			t.Fatalf("own-schema sizes must still come from USER_SEGMENTS: %+v", tb)
		}
	}
}
