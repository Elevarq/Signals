package postgres

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

func liveCfg(t *testing.T, schemas ...string) Config {
	t.Helper()
	dsn := os.Getenv("SIGNALS_PG_DSN")
	if dsn == "" {
		t.Skip("SIGNALS_PG_DSN not set; live PostgreSQL test skipped")
	}
	cfg, err := ParseDSN(dsn)
	if err != nil {
		t.Fatalf("dsn: %v", err)
	}
	cfg.Schemas = schemas
	return cfg
}

// AC-PGC-04 (unit) — configuration sentinel.
func TestPG_ConfigSentinels(t *testing.T) {
	_, _, _, err := Collect(Config{Host: "h", Port: 5432, DBName: "d", User: "u", Password: "p"})
	if !errors.Is(err, ErrInvalidConfig) || !strings.Contains(err.Error(), "schemas") {
		t.Fatalf("err = %v, want ErrInvalidConfig naming schemas", err)
	}
}

func fixtureTable(t *testing.T, st *migrationsnapshot.StructuralArea, name string) *migrationsnapshot.Table {
	t.Helper()
	for di := range st.Databases {
		for ti := range st.Databases[di].Tables {
			if st.Databases[di].Tables[ti].Name == name {
				return &st.Databases[di].Tables[ti]
			}
		}
	}
	t.Fatalf("table %s missing", name)
	return nil
}

func col(t *testing.T, tbl *migrationsnapshot.Table, name string) migrationsnapshot.Column {
	t.Helper()
	for _, c := range tbl.Columns {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("column %s missing in %s", name, tbl.Name)
	return migrationsnapshot.Column{}
}

// AC-PGC-01 — structural fidelity and determinism.
func TestLive_PGStructuralFixture(t *testing.T) {
	cfg := liveCfg(t, "elevarq_fixture")
	st, _, meta, err := Collect(cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if meta.ServerVersion == "" || meta.Encoding == "" {
		t.Fatalf("meta = %+v", meta)
	}
	kinds := map[string]string{}
	for _, tbl := range st.Databases[0].Tables {
		kinds[tbl.Name] = tbl.Kind
	}
	if kinds["patients"] != "heap" || kinds["events_part"] != "partitioned" {
		t.Fatalf("kinds = %v", kinds)
	}

	patients := fixtureTable(t, st, "patients")
	if got := col(t, patients, "patient_id"); !got.Identity || got.DeclaredType != "bigint" {
		t.Fatalf("patient_id = %+v", got)
	}
	if got := col(t, patients, "mrn"); got.DeclaredType != "character varying(16)" || got.NullableEffective {
		t.Fatalf("mrn = %+v", got)
	}
	if got := col(t, patients, "weight_kg"); got.DeclaredType != "numeric(5,2)" || !got.HasDefault {
		t.Fatalf("weight_kg = %+v", got)
	}
	if got := col(t, patients, "bmi"); !got.Virtual || !strings.Contains(got.DefaultExpression, "weight_kg") {
		t.Fatalf("bmi = %+v (generated column as virtual)", got)
	}
	if patients.PrimaryKey == nil || patients.PrimaryKey.Columns[0] != "patient_id" {
		t.Fatalf("pk = %+v", patients.PrimaryKey)
	}
	foundCheck := false
	for _, ck := range patients.Checks {
		if strings.Contains(ck.Expression, "weight_kg >= ") {
			foundCheck = true
		}
	}
	if !foundCheck {
		t.Fatalf("check missing: %+v", patients.Checks)
	}

	admissions := fixtureTable(t, st, "admissions")
	if len(admissions.ForeignKeys) != 1 || admissions.ForeignKeys[0].RefTable != "patients" ||
		admissions.ForeignKeys[0].RefColumns[0] != "patient_id" {
		t.Fatalf("fk = %+v", admissions.ForeignKeys)
	}
	foundIx := false
	for _, ix := range admissions.Indexes {
		if ix.Name == "admissions_ward_ix" && len(ix.Columns) == 2 && ix.Columns[0] == "ward" {
			foundIx = true
		}
	}
	if !foundIx {
		t.Fatalf("index missing: %+v", admissions.Indexes)
	}

	foundView := false
	for _, v := range st.Databases[0].Views {
		if v.Name == "recent_admissions" && strings.Contains(v.Definition, "JOIN") && v.SourceDigest != "" {
			foundView = true
		}
	}
	if !foundView {
		t.Fatalf("view missing: %+v", st.Databases[0].Views)
	}

	raw1, _ := json.Marshal(st)
	st2, _, _, err := Collect(cfg)
	if err != nil {
		t.Fatalf("collect 2: %v", err)
	}
	raw2, _ := json.Marshal(st2)
	if string(raw1) != string(raw2) {
		t.Fatalf("payload not deterministic (INV-PGC-01)")
	}
}

// AC-PGC-02 — procedural fidelity.
func TestLive_PGProceduralFixture(t *testing.T) {
	cfg := liveCfg(t, "elevarq_fixture")
	_, pr, _, err := Collect(cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	objs := map[[2]string]*migrationsnapshot.ProceduralObject{}
	edges := map[[2]string]bool{}
	for di := range pr.Databases {
		for oi := range pr.Databases[di].Objects {
			o := &pr.Databases[di].Objects[oi]
			objs[[2]string{o.Name, o.ObjectType}] = o
		}
		for _, e := range pr.Databases[di].Dependencies {
			if e.Reliability == "declared" {
				edges[[2]string{e.From, e.To}] = true
			}
		}
	}
	fn := objs[[2]string{"ward_census", "function"}]
	if fn == nil || !strings.Contains(fn.Source, "CREATE OR REPLACE FUNCTION") || fn.SourceDigest == "" {
		t.Fatalf("ward_census = %+v", fn)
	}
	proc := objs[[2]string{"admit_patient", "procedure"}]
	if proc == nil || !strings.Contains(proc.Source, "INSERT INTO admissions") {
		t.Fatalf("admit_patient = %+v", proc)
	}
	trig := objs[[2]string{"admissions_audit", "trigger"}]
	if trig == nil || trig.TriggerTable != "admissions" ||
		strings.Join(trig.TriggerEvents, ",") != "insert,update" {
		t.Fatalf("trigger = %+v", trig)
	}
	if !edges[[2]string{"ward_census", "admissions"}] {
		t.Fatalf("SQL-body function edge missing: %v", edges)
	}
	if !edges[[2]string{"recent_admissions", "patients"}] {
		t.Fatalf("view edge missing: %v", edges)
	}
}

// AC-PGC-03 — system schemas and scope classification.
func TestLive_PGScopeClassification(t *testing.T) {
	cfg := liveCfg(t, "pg_catalog", "elevarq_fixture", "no_such_schema_x1")
	st, _, _, err := Collect(cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	excluded := false
	for _, n := range st.ExcludedSystemDatabases {
		if n == "pg_catalog" {
			excluded = true
		}
	}
	if !excluded {
		t.Fatalf("pg_catalog not excluded: %+v", st.ExcludedSystemDatabases)
	}
	statuses := map[string]migrationsnapshot.AreaStatus{}
	for _, db := range st.Databases {
		statuses[db.Name] = db.Status
	}
	if statuses["elevarq_fixture"] != migrationsnapshot.StatusCollected ||
		statuses["no_such_schema_x1"] != migrationsnapshot.StatusUnavailable {
		t.Fatalf("scopes = %v", statuses)
	}
	if len(st.Databases)+len(st.ExcludedSystemDatabases) != 3 {
		t.Fatalf("accounting (INV-PGC-02): %+v", st)
	}
}

// AC-PGC-04 (live half) — connect sentinel, no partial areas.
func TestLive_PGConnectFailure(t *testing.T) {
	cfg := liveCfg(t, "elevarq_fixture")
	cfg.Password = "definitely-wrong"
	st, pr, _, err := Collect(cfg)
	if err == nil || st != nil || pr != nil {
		t.Fatalf("bad credentials must refuse without partial areas: %v", err)
	}
	if !errors.Is(err, ErrConnect) {
		t.Fatalf("sentinel must be ErrConnect: %v", err)
	}
}

// AC-PGS-01 — grants, ownership, principals, membership (#1109).
func TestLive_PGSecurityFixture(t *testing.T) {
	cfg := liveCfg(t, "elevarq_fixture")
	area, err := CollectSecurity(cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if len(area.Databases) != 1 || area.Databases[0].Status != migrationsnapshot.StatusCollected {
		t.Fatalf("scopes = %+v", area.Databases)
	}
	scope := area.Databases[0]

	wantGrant := func(grantee, priv, object string) {
		t.Helper()
		for _, g := range scope.Grants {
			if g.Grantee == grantee && g.Privilege == priv && g.Object == object {
				if g.State != "grant" || g.Grantor == "" {
					t.Fatalf("grant shape: %+v", g)
				}
				return
			}
		}
		t.Fatalf("grant %s/%s on %s missing: %+v", grantee, priv, object, scope.Grants)
	}
	wantGrant("elevarq_app", "select", "patients")
	wantGrant("elevarq_app", "insert", "admissions")
	wantGrant("elevarq_app", "execute", "ward_census")

	owns := map[string]string{}
	for _, o := range scope.Ownership {
		owns[o.ObjectType+":"+o.Object] = o.Owner
	}
	if owns["table:patients"] != "postgres" || owns["function:ward_census"] != "postgres" {
		t.Fatalf("ownership = %v", owns)
	}

	kinds := map[string]string{}
	for _, p := range scope.Principals {
		kinds[p.Name] = p.Kind
	}
	if kinds["elevarq_app"] != "role" || kinds["elevarq_reader"] != "login" {
		t.Fatalf("principals = %v", kinds)
	}
	member := false
	for _, m := range scope.Memberships {
		if m.Member == "elevarq_reader" && m.Role == "elevarq_app" {
			member = true
		}
	}
	if !member {
		t.Fatalf("membership edge missing: %+v", scope.Memberships)
	}

	raw1, _ := json.Marshal(area)
	area2, err := CollectSecurity(cfg)
	if err != nil {
		t.Fatalf("collect 2: %v", err)
	}
	raw2, _ := json.Marshal(area2)
	if string(raw1) != string(raw2) {
		t.Fatalf("payload not deterministic (INV-PGS-01)")
	}
}
