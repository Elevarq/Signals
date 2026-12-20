package oracle

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// AC-OPC-04 (unit) — configuration sentinel.
func TestOracleProcedural_ConfigSentinel(t *testing.T) {
	_, err := CollectProcedural(Config{Host: "h", Port: 1521, Service: "s", User: "u", Password: "p"})
	if !errors.Is(err, ErrInvalidConfig) || !strings.Contains(err.Error(), "schemas") {
		t.Fatalf("err = %v, want ErrInvalidConfig naming schemas", err)
	}
}

func findObject(a *migrationsnapshot.ProceduralArea, name, typ string) *migrationsnapshot.ProceduralObject {
	for di := range a.Databases {
		for oi := range a.Databases[di].Objects {
			o := &a.Databases[di].Objects[oi]
			if o.Name == name && o.ObjectType == typ {
				return o
			}
		}
	}
	return nil
}

// AC-OPC-01 — verbatim source, one object per (name, type), determinism.
func TestLive_OracleProceduralFixture(t *testing.T) {
	cfg := liveCfg(t, "ELEVARQ_MIGRATION")
	area, err := CollectProcedural(cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	want := map[[2]string]string{
		{"ADMIT_PATIENT", "procedure"}: "INSERT INTO admissions",
		{"WARD_CENSUS", "function"}:    "RETURN v_n",
		{"BILLING", "package"}:         "FUNCTION rate",
		{"BILLING", "package body"}:    "WHEN 'ICU' THEN 1000",
	}
	for key, marker := range want {
		o := findObject(area, key[0], key[1])
		if o == nil {
			t.Fatalf("object %v missing", key)
		}
		if !strings.Contains(o.Source, marker) {
			t.Fatalf("%v source not verbatim (missing %q):\n%s", key, marker, o.Source)
		}
		if o.SourceDigest == "" {
			t.Fatalf("%v missing source digest", key)
		}
	}
	raw1, _ := json.Marshal(area)
	area2, err := CollectProcedural(cfg)
	if err != nil {
		t.Fatalf("collect 2: %v", err)
	}
	raw2, _ := json.Marshal(area2)
	if string(raw1) != string(raw2) {
		t.Fatalf("payload not deterministic (INV-OPC-01)")
	}
}

// AC-OPC-02 — wrapped source classified, never dropped.
func TestLive_OracleWrappedClassified(t *testing.T) {
	cfg := liveCfg(t, "ELEVARQ_MIGRATION")
	area, err := CollectProcedural(cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	o := findObject(area, "SECRET_BILLING_ADJUSTMENT", "procedure")
	if o == nil {
		t.Fatalf("wrapped object dropped (INV-OPC-02)")
	}
	if !o.Hidden || o.HiddenReason != "wrapped" || o.Source != "" {
		t.Fatalf("wrapped classification = %+v", o)
	}
}

// AC-OPC-03 — trigger facts and declared dependency edges.
func TestLive_OracleTriggerAndDependencies(t *testing.T) {
	cfg := liveCfg(t, "ELEVARQ_MIGRATION")
	area, err := CollectProcedural(cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	trig := findObject(area, "ADMISSIONS_AUDIT", "trigger")
	if trig == nil {
		t.Fatalf("trigger missing")
	}
	if trig.TriggerTable != "ADMISSIONS" || len(trig.TriggerEvents) != 1 || trig.TriggerEvents[0] != "insert" {
		t.Fatalf("trigger facts = %+v (B4)", trig)
	}
	found := false
	for _, db := range area.Databases {
		for _, e := range db.Dependencies {
			if e.From == "ADMIT_PATIENT" && e.To == "ADMISSIONS" && e.Reliability == "declared" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("declared edge ADMIT_PATIENT -> ADMISSIONS missing (B5)")
	}
}

// AC-OPC-04 (live half) — absent scope classified while the fixture collects.
func TestLive_OracleProceduralScopes(t *testing.T) {
	cfg := liveCfg(t, "ELEVARQ_MIGRATION", "NO_SUCH_SCHEMA_X1")
	area, err := CollectProcedural(cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	statuses := map[string]migrationsnapshot.AreaStatus{}
	for _, db := range area.Databases {
		statuses[db.Name] = db.Status
	}
	if statuses["ELEVARQ_MIGRATION"] != migrationsnapshot.StatusCollected ||
		statuses["NO_SUCH_SCHEMA_X1"] != migrationsnapshot.StatusUnavailable {
		t.Fatalf("scopes = %v (B6)", statuses)
	}
}
