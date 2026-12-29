package oracle

import (
	"database/sql"
	"encoding/json"
	"errors"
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

// AC-OSC-07 — increment 2: constraints, indexes, views.
func TestLive_OracleConstraintsIndexesViews(t *testing.T) {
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
	if patients.PrimaryKey == nil || patients.PrimaryKey.Columns[0] != "PATIENT_ID" {
		t.Fatalf("pk = %+v", patients.PrimaryKey)
	}
	// Exactly the MRN unique entry + the mixed FBI with only its plain
	// column: the PK-backing index is absent, nothing reported twice.
	if len(patients.Indexes) != 2 {
		t.Fatalf("patients indexes must be exactly {mrn unique, mixed fbi}: %+v", patients.Indexes)
	}
	uq, fbi := false, false
	for _, ix := range patients.Indexes {
		switch {
		case ix.Unique && len(ix.Columns) == 1 && ix.Columns[0] == "MRN":
			uq = true
		case ix.Name == "PATIENTS_MIXED_FX":
			if len(ix.Columns) != 1 || ix.Columns[0] != "MRN" {
				t.Fatalf("FBI must carry only resolvable plain columns: %+v", ix)
			}
			fbi = true
		}
	}
	if !uq || !fbi {
		t.Fatalf("unique mrn or mixed fbi missing: %+v", patients.Indexes)
	}
	ck := false
	for _, c := range patients.Checks {
		if strings.Contains(c.Expression, "weight_kg >= 0") {
			ck = true
		}
		if strings.Contains(c.Expression, "IS NOT NULL") {
			t.Fatalf("system-generated NOT NULL check leaked: %+v", c)
		}
	}
	if !ck {
		t.Fatalf("check missing: %+v", patients.Checks)
	}
	if len(admissions.ForeignKeys) != 1 || admissions.ForeignKeys[0].RefTable != "PATIENTS" ||
		admissions.ForeignKeys[0].RefColumns[0] != "PATIENT_ID" {
		t.Fatalf("fk = %+v", admissions.ForeignKeys)
	}
	ward := false
	for _, ix := range admissions.Indexes {
		if ix.Name == "ADMISSIONS_WARD_IX" && len(ix.Columns) == 2 && ix.Columns[0] == "WARD" {
			ward = true
		}
	}
	if !ward {
		t.Fatalf("index missing: %+v", admissions.Indexes)
	}
	view := false
	for _, v := range area.Databases[0].Views {
		if v.Name == "RECENT_ADMISSIONS" && strings.Contains(v.Definition, "JOIN") && v.SourceDigest != "" {
			view = true
		}
	}
	if !view {
		t.Fatalf("view missing: %+v", area.Databases[0].Views)
	}
}

// AC-OSC-08 — increment 2: sequences with snapshot-time state.
func TestLive_OracleSequences(t *testing.T) {
	cfg := liveCfg(t, "ELEVARQ_MIGRATION")
	area, _, err := Collect(cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	found := false
	for _, sq := range area.Databases[0].Sequences {
		if strings.HasPrefix(sq.Name, "ISEQ$$") {
			t.Fatalf("identity-backing sequence leaked: %+v", sq)
		}
		if sq.Name == "VISIT_SEQ" {
			if sq.IncrementBy != "10" || sq.CacheSize != 20 || sq.LastNumber == "" {
				t.Fatalf("visit_seq = %+v", sq)
			}
			found = true
		}
	}
	if !found {
		t.Fatalf("VISIT_SEQ missing: %+v", area.Databases[0].Sequences)
	}
}

// AC-OSEC-01 — grants, ownership, principals (#1079).
func TestLive_OracleSecurityFixture(t *testing.T) {
	cfg := liveCfg(t, "ELEVARQ_MIGRATION")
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
				if g.State != "grant" || g.Grantor != "ELEVARQ_MIGRATION" {
					t.Fatalf("grant shape: %+v", g)
				}
				return
			}
		}
		t.Fatalf("grant %s/%s on %s missing: %+v", grantee, priv, object, scope.Grants)
	}
	wantGrant("ELEVARQ_APP_ROLE", "select", "PATIENTS")
	wantGrant("ELEVARQ_APP_ROLE", "insert", "ADMISSIONS")
	wantGrant("ELEVARQ_APP_ROLE", "execute", "WARD_CENSUS")

	owns := map[string]string{}
	for _, o := range scope.Ownership {
		owns[o.ObjectType+":"+o.Object] = o.Owner
	}
	if owns["table:PATIENTS"] != "ELEVARQ_MIGRATION" || owns["function:WARD_CENSUS"] != "ELEVARQ_MIGRATION" {
		t.Fatalf("ownership = %v", owns)
	}
	kinds := map[string]string{}
	for _, p := range scope.Principals {
		kinds[p.Name] = p.Kind
	}
	if kinds["ELEVARQ_MIGRATION"] != "user" || kinds["ELEVARQ_APP_ROLE"] != "role" {
		t.Fatalf("principals = %v (evidence-bounded kind classification)", kinds)
	}

	raw1, _ := json.Marshal(area)
	area2, err := CollectSecurity(cfg)
	if err != nil {
		t.Fatalf("collect 2: %v", err)
	}
	raw2, _ := json.Marshal(area2)
	if string(raw1) != string(raw2) {
		t.Fatalf("payload not deterministic (INV-OSEC-01)")
	}
}

// AC-OSEC-02 — membership limitation recorded honestly.
func TestLive_OracleSecurityMembershipLimitation(t *testing.T) {
	cfg := liveCfg(t, "ELEVARQ_MIGRATION")
	area, err := CollectSecurity(cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	scope := area.Databases[0]
	if scope.Status != migrationsnapshot.StatusCollected {
		t.Fatalf("scope must stay collected: %+v", scope)
	}
	// Affirmative (gate-hardened): the dev login cannot read DBA_ROLE_PRIVS
	// (verified ORA-00942), so memberships MUST be absent and the limitation
	// MUST be named — a USER_ROLE_PRIVS fallback would violate the spec.
	if len(scope.Memberships) != 0 {
		t.Fatalf("memberships must be absent without DBA_ROLE_PRIVS access: %+v", scope.Memberships)
	}
	if !strings.Contains(scope.StatusDetail, "memberships") {
		t.Fatalf("omitted memberships must be named in status detail: %+v", scope)
	}
}

// AC-OSC-09 — increment 3 (#1096): the Oracle identity block.
func TestLive_OracleSourceIdentity(t *testing.T) {
	cfg := liveCfg(t, "ELEVARQ_MIGRATION")
	a1, _, err := Collect(cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	d1 := a1.Databases[0]
	if d1.Identity == nil {
		t.Fatal("identity block missing")
	}
	if d1.Identity.EngineDBID <= 0 || d1.Identity.Created == "" || d1.Identity.ServerName != "FREE" {
		t.Fatalf("identity = %+v", d1.Identity)
	}
	if len(d1.Identity.PDBGuid) != 32 {
		t.Fatalf("pdb_guid = %q, want 32 hex chars", d1.Identity.PDBGuid)
	}
	a2, _, err := Collect(cfg)
	if err != nil {
		t.Fatalf("collect 2: %v", err)
	}
	if a2.Databases[0].Identity == nil || *a1.Databases[0].Identity != *a2.Databases[0].Identity {
		t.Fatalf("identity not stable: %+v vs %+v", a1.Databases[0].Identity, a2.Databases[0].Identity)
	}
}

// AC-OSC-10 — a failed identity read is a named gap; the scope stands.
func TestLive_OracleSourceIdentityGap(t *testing.T) {
	orig := readOracleIdentity
	readOracleIdentity = func(db *sql.DB) (*migrationsnapshot.SourceIdentity, string, error) {
		return nil, "", errors.New("injected identity failure")
	}
	defer func() { readOracleIdentity = orig }()

	area, _, err := Collect(liveCfg(t, "ELEVARQ_MIGRATION"))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	d := area.Databases[0]
	if d.Identity != nil {
		t.Fatalf("identity must be absent on failure: %+v", d.Identity)
	}
	if d.Status != migrationsnapshot.StatusCollected || len(d.Tables) == 0 {
		t.Fatalf("scope must stay collected with tables: %s / %d", d.Status, len(d.Tables))
	}
	if !strings.Contains(d.StatusDetail, "identity") {
		t.Fatalf("status_detail must name the identity gap, got %q", d.StatusDetail)
	}
}

// AC-OSC-11 — partial identity (dbid readable, v$pdbs not) is explicit.
func TestLive_OracleSourceIdentityPartial(t *testing.T) {
	orig := readOracleIdentity
	readOracleIdentity = func(db *sql.DB) (*migrationsnapshot.SourceIdentity, string, error) {
		return &migrationsnapshot.SourceIdentity{EngineDBID: 42, Created: "2026-01-01T00:00:00", ServerName: "FREE"},
			"pdb_guid unavailable: ORA-00942 on v$pdbs", nil
	}
	defer func() { readOracleIdentity = orig }()

	area, _, err := Collect(liveCfg(t, "ELEVARQ_MIGRATION"))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	d := area.Databases[0]
	if d.Identity == nil || d.Identity.EngineDBID != 42 || d.Identity.PDBGuid != "" {
		t.Fatalf("partial identity block = %+v", d.Identity)
	}
	if d.Status != migrationsnapshot.StatusCollected {
		t.Fatalf("scope = %s, want collected", d.Status)
	}
	if !strings.Contains(d.StatusDetail, "pdb_guid") {
		t.Fatalf("status_detail must name the pdb_guid gap, got %q", d.StatusDetail)
	}
}

// AC-OSC-12/13/14 — increment 4 (#1077/#1098): materialized views,
// synonyms, comments (fixtures in scripts/dev/oracle-fixture-parity.sql).
func TestLive_OracleMviewsSynonymsComments(t *testing.T) {
	area, _, err := Collect(liveCfg(t, "ELEVARQ_MIGRATION"))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	d := area.Databases[0]

	// AC-OSC-12 — the fixture mview with refresh facts.
	var mv *migrationsnapshot.MaterializedView
	for i := range d.MaterializedViews {
		if d.MaterializedViews[i].Name == "WARD_CENSUS_MV" {
			mv = &d.MaterializedViews[i]
		}
	}
	if mv == nil {
		t.Fatal("WARD_CENSUS_MV missing (apply scripts/dev/oracle-fixture-parity.sql)")
	}
	if !strings.Contains(strings.ToLower(mv.Query), "group by ward") || len(mv.SourceDigest) != 64 {
		t.Fatalf("mview = %+v", mv)
	}
	if mv.RefreshMode != "DEMAND" || mv.RefreshMethod != "COMPLETE" || mv.BuildMode != "IMMEDIATE" {
		t.Fatalf("mview refresh facts = %+v", mv)
	}

	// AC-OSC-13 — the fixture synonym.
	var syn *migrationsnapshot.Synonym
	for i := range d.Synonyms {
		if d.Synonyms[i].Name == "PATIENTS_SYN" {
			syn = &d.Synonyms[i]
		}
	}
	if syn == nil || syn.TargetOwner != "ELEVARQ_MIGRATION" || syn.TargetName != "PATIENTS" || syn.DBLink != "" {
		t.Fatalf("synonym = %+v", syn)
	}

	// AC-OSC-14 — verbatim comments, omitempty elsewhere.
	byName := map[string]*migrationsnapshot.Table{}
	for i := range d.Tables {
		byName[d.Tables[i].Name] = &d.Tables[i]
	}
	p := byName["PATIENTS"]
	if p == nil || p.Comment != "Master patient index" {
		t.Fatalf("patients comment = %+v", p)
	}
	mrnFound := false
	for _, c := range p.Columns {
		if c.Name == "MRN" {
			mrnFound = true
			if c.Comment != "Medical record number" {
				t.Fatalf("mrn comment = %q", c.Comment)
			}
		} else if c.Comment != "" && c.Name != "MRN" {
			// only MRN is commented in the fixture
			t.Fatalf("unexpected comment on %s: %q", c.Name, c.Comment)
		}
	}
	if !mrnFound {
		t.Fatal("MRN column missing")
	}
	if a := byName["ADMISSIONS"]; a == nil || a.Comment != "" {
		t.Fatalf("admissions must carry no comment: %+v", a)
	}
}

// AC-OSC-15/16 — increment 5 (#1077/#1098): type facts and domains.
func TestLive_OracleTypesAndDomains(t *testing.T) {
	area, _, err := Collect(liveCfg(t, "ELEVARQ_MIGRATION"))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	d := area.Databases[0]

	var addr *migrationsnapshot.ObjectType
	for i := range d.ObjectTypes {
		if d.ObjectTypes[i].Name == "ADDRESS_T" {
			addr = &d.ObjectTypes[i]
		}
	}
	if addr == nil || len(addr.Attrs) != 2 {
		t.Fatalf("ADDRESS_T = %+v (apply scripts/dev/oracle-fixture-parity.sql)", addr)
	}
	if addr.Attrs[0].Name != "STREET" || addr.Attrs[1].Name != "CITY" || addr.Attrs[0].Type != "VARCHAR2" {
		t.Fatalf("ADDRESS_T attrs = %+v (ordered)", addr.Attrs)
	}

	var tags *migrationsnapshot.CollectionType
	for i := range d.CollectionTypes {
		if d.CollectionTypes[i].Name == "TAG_LIST_T" {
			tags = &d.CollectionTypes[i]
		}
	}
	if tags == nil || tags.Kind != "VARYING ARRAY" || tags.UpperBound != 10 || tags.ElemType != "VARCHAR2" {
		t.Fatalf("TAG_LIST_T = %+v", tags)
	}

	var dom *migrationsnapshot.Domain
	for i := range d.Domains {
		if d.Domains[i].Name == "MRN_D" {
			dom = &d.Domains[i]
		}
	}
	if dom == nil || len(dom.Columns) != 1 || dom.Columns[0].DataType != "VARCHAR2" {
		t.Fatalf("MRN_D = %+v", dom)
	}
	if dom.Display != "" {
		t.Fatalf("MRN_D is a plain domain: display must be absent, got %q (AC-OSC-16 — never fabricated)", dom.Display)
	}
}

// AC-OPC-06 — increment 2 (#1077/#1098): type DDL verbatim.
func TestLive_OracleTypeDDL(t *testing.T) {
	area, err := CollectProcedural(liveCfg(t, "ELEVARQ_MIGRATION"))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	byName := map[string]migrationsnapshot.ProceduralObject{}
	for _, o := range area.Databases[0].Objects {
		if o.ObjectType == "type" || o.ObjectType == "type body" {
			byName[o.Name] = o
		}
	}
	addr, ok := byName["ADDRESS_T"]
	if !ok || !strings.Contains(strings.ToLower(addr.Source), "street") || len(addr.SourceDigest) != 64 {
		t.Fatalf("ADDRESS_T DDL = %+v (present %v)", addr, ok)
	}
	tags, ok := byName["TAG_LIST_T"]
	if !ok || !strings.Contains(strings.ToLower(tags.Source), "varray(10)") {
		t.Fatalf("TAG_LIST_T DDL = %+v (present %v)", tags, ok)
	}
	// B7's TYPE BODY branch: the fixture type with a member function.
	spec, ok := byName["MEASURED_T"]
	if !ok || spec.ObjectType != "type body" && spec.ObjectType != "type" {
		t.Fatalf("MEASURED_T = %+v (present %v)", spec, ok)
	}
	bodyFound := false
	for _, o := range area.Databases[0].Objects {
		if o.Name == "MEASURED_T" && o.ObjectType == "type body" {
			bodyFound = true
			if !strings.Contains(strings.ToLower(o.Source), "doubled") || len(o.SourceDigest) != 64 {
				t.Fatalf("MEASURED_T body = %+v", o)
			}
		}
	}
	if !bodyFound {
		t.Fatal("MEASURED_T type body missing as object_type \"type body\"")
	}
}

// AC-OSC-17 — increment 6 (#1077/#1098): identity generation detail.
func TestLive_OracleIdentityDetail(t *testing.T) {
	area, _, err := Collect(liveCfg(t, "ELEVARQ_MIGRATION"))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	byTable := map[string]*migrationsnapshot.Table{}
	for i := range area.Databases[0].Tables {
		byTable[area.Databases[0].Tables[i].Name] = &area.Databases[0].Tables[i]
	}
	col := func(table, name string) *migrationsnapshot.Column {
		tb := byTable[table]
		if tb == nil {
			t.Fatalf("table %s missing", table)
		}
		for i := range tb.Columns {
			if tb.Columns[i].Name == name {
				return &tb.Columns[i]
			}
		}
		t.Fatalf("column %s.%s missing", table, name)
		return nil
	}
	pid := col("PATIENTS", "PATIENT_ID")
	if pid.IdentityGeneration != "ALWAYS" || !strings.Contains(pid.IdentityOptions, "START WITH: 1") {
		t.Fatalf("patient_id identity = %q / %q", pid.IdentityGeneration, pid.IdentityOptions)
	}
	aid := col("ADMISSIONS", "ADMISSION_ID")
	if aid.IdentityGeneration != "BY DEFAULT" {
		t.Fatalf("admission_id identity_generation = %q", aid.IdentityGeneration)
	}
	mrn := col("PATIENTS", "MRN")
	if mrn.IdentityGeneration != "" || mrn.IdentityOptions != "" {
		t.Fatalf("non-identity column must carry neither field: %+v", mrn)
	}
}
