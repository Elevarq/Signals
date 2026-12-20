package oracle

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// liveCfg builds the collector config from SIGNALS_ORACLE_DSN
// (host:port/service URL form: oracle://user:pass@host:port/service).
func liveCfg(t *testing.T, schemas ...string) Config {
	t.Helper()
	dsn := os.Getenv("SIGNALS_ORACLE_DSN")
	if dsn == "" {
		t.Skip("SIGNALS_ORACLE_DSN not set; live Oracle test skipped")
	}
	cfg, err := ParseDSN(dsn)
	if err != nil {
		t.Fatalf("dsn: %v", err)
	}
	cfg.Schemas = schemas
	return cfg
}

func findTable(a *migrationsnapshot.StructuralArea, db, name string) *migrationsnapshot.Table {
	for di := range a.Databases {
		if a.Databases[di].Name != db {
			continue
		}
		for ti := range a.Databases[di].Tables {
			if a.Databases[di].Tables[ti].Name == name {
				return &a.Databases[di].Tables[ti]
			}
		}
	}
	return nil
}

func column(t *testing.T, tbl *migrationsnapshot.Table, name string) migrationsnapshot.Column {
	t.Helper()
	for _, c := range tbl.Columns {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("column %s not found in %s: %+v", name, tbl.Name, tbl.Columns)
	return migrationsnapshot.Column{}
}

// AC-OSC-01 — the fixture schema collects faithfully and deterministically.
func TestLive_OracleFixtureStructural(t *testing.T) {
	cfg := liveCfg(t, "ELEVARQ_MIGRATION")
	area, meta, err := Collect(cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if meta.ServerVersion == "" || meta.Charset == "" {
		t.Fatalf("meta = %+v", meta)
	}
	if len(area.Databases) != 1 || area.Databases[0].Status != migrationsnapshot.StatusCollected {
		t.Fatalf("scopes = %+v", area.Databases)
	}
	kinds := map[string]string{}
	for _, tbl := range area.Databases[0].Tables {
		kinds[tbl.Name] = tbl.Kind
	}
	if kinds["PATIENTS"] != "heap" || kinds["ADMISSIONS"] != "heap" || kinds["INTAKE_SCRATCH"] != "temporary" {
		t.Fatalf("kinds = %v", kinds)
	}

	patients := findTable(area, "ELEVARQ_MIGRATION", "PATIENTS")
	if patients == nil {
		t.Fatalf("PATIENTS missing")
	}
	wantTypes := map[string]string{
		"PATIENT_ID":  "NUMBER(10,0)",
		"MRN":         "VARCHAR2(16 BYTE)",
		"FULL_NAME":   "VARCHAR2(120 CHAR)",
		"ADMITTED_AT": "TIMESTAMP(6) WITH TIME ZONE",
		"WEIGHT_KG":   "NUMBER(5,2)",
		"BMI":         "NUMBER",
		"NOTES":       "CLOB",
	}
	for name, want := range wantTypes {
		if got := column(t, patients, name).DeclaredType; got != want {
			t.Fatalf("%s type = %q, want %q (B2)", name, got, want)
		}
	}

	raw1, _ := json.Marshal(area)
	area2, _, err := Collect(cfg)
	if err != nil {
		t.Fatalf("collect 2: %v", err)
	}
	raw2, _ := json.Marshal(area2)
	if string(raw1) != string(raw2) {
		t.Fatalf("payload not deterministic (INV-OSC-02)")
	}
}

// AC-OSC-02 — identity, virtual, invisible, defaults.
func TestLive_OracleColumnSemantics(t *testing.T) {
	cfg := liveCfg(t, "ELEVARQ_MIGRATION")
	area, _, err := Collect(cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	patients := findTable(area, "ELEVARQ_MIGRATION", "PATIENTS")
	admissions := findTable(area, "ELEVARQ_MIGRATION", "ADMISSIONS")
	if patients == nil || admissions == nil {
		t.Fatalf("fixture tables missing")
	}

	pid := column(t, patients, "PATIENT_ID")
	if !pid.Identity || pid.NullableEffective || pid.NullableDeclared != "not-null" {
		t.Fatalf("PATIENT_ID = %+v (B5/B3)", pid)
	}
	bmi := column(t, patients, "BMI")
	if !bmi.Virtual || !bmi.HasDefault || !strings.Contains(bmi.DefaultExpression, "WEIGHT_KG") {
		t.Fatalf("BMI = %+v (B5: generation expression as default)", bmi)
	}
	note := column(t, patients, "AUDIT_NOTE")
	if !note.Invisible {
		t.Fatalf("AUDIT_NOTE = %+v (B5: invisible present, never dropped)", note)
	}
	weight := column(t, patients, "WEIGHT_KG")
	if !weight.HasDefault || strings.TrimSpace(weight.DefaultExpression) != "0" {
		t.Fatalf("WEIGHT_KG = %+v (B4 verbatim default)", weight)
	}
	adm := column(t, admissions, "ADMITTED_AT")
	if !adm.HasDefault || !strings.Contains(adm.DefaultExpression, "SYSTIMESTAMP") {
		t.Fatalf("ADMITTED_AT = %+v (B4)", adm)
	}
}

// AC-OSC-03 — Oracle-maintained schemas are never user content.
func TestLive_OracleSystemSchemaExcluded(t *testing.T) {
	cfg := liveCfg(t, "SYS", "ELEVARQ_MIGRATION")
	area, _, err := Collect(cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	excluded := false
	for _, name := range area.ExcludedSystemDatabases {
		if name == "SYS" {
			excluded = true
		}
	}
	if !excluded {
		t.Fatalf("SYS not excluded: %+v", area.ExcludedSystemDatabases)
	}
	for _, db := range area.Databases {
		if db.Name == "SYS" {
			t.Fatalf("SYS collected as a scope (INV-OSC-01)")
		}
	}
	if len(area.Databases) != 1 || area.Databases[0].Name != "ELEVARQ_MIGRATION" {
		t.Fatalf("fixture schema must still collect: %+v", area.Databases)
	}
}

// AC-OSC-04 (live half) — connection failure sentinel, no partial area.
func TestLive_OracleConnectFailure(t *testing.T) {
	cfg := liveCfg(t, "ELEVARQ_MIGRATION")
	cfg.Password = "definitely-wrong-password"
	area, _, err := Collect(cfg)
	if err == nil || area != nil {
		t.Fatalf("bad credentials must refuse without a partial area: %v %v", err, area)
	}
	if !strings.Contains(err.Error(), "connect") {
		t.Fatalf("sentinel detail: %v", err)
	}
}

// AC-OSC-05 — absent schema classified per scope.
func TestLive_OracleScopeClassification(t *testing.T) {
	cfg := liveCfg(t, "ELEVARQ_MIGRATION", "NO_SUCH_SCHEMA_X1")
	area, _, err := Collect(cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	statuses := map[string]migrationsnapshot.AreaStatus{}
	for _, db := range area.Databases {
		statuses[db.Name] = db.Status
	}
	if statuses["ELEVARQ_MIGRATION"] != migrationsnapshot.StatusCollected {
		t.Fatalf("fixture scope = %v", statuses)
	}
	if statuses["NO_SUCH_SCHEMA_X1"] != migrationsnapshot.StatusUnavailable {
		t.Fatalf("absent scope must be unavailable (B6): %v", statuses)
	}
	total := len(area.Databases) + len(area.ExcludedSystemDatabases)
	if total != 2 {
		t.Fatalf("every requested schema accounted exactly once (INV-OSC-03): %+v", area)
	}
}
