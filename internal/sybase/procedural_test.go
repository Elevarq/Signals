//go:build ase_freetds

package sybase

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

func collectPubs2Procedural(t *testing.T) migrationsnapshot.ProceduralArea {
	t.Helper()
	area, err := CollectProcedural(context.Background(), liveConfig(t))
	if err != nil {
		t.Fatalf("collect procedural: %v", err)
	}
	if area.Status != migrationsnapshot.StatusCollected || len(area.Databases) != 1 {
		t.Fatalf("area = %+v", area)
	}
	return area
}

// AC-APC-01
func TestASEProcedural_Live_SourceAndDigests(t *testing.T) {
	area := collectPubs2Procedural(t)
	var byroyalty *migrationsnapshot.ProceduralObject
	procs, trigs := 0, 0
	for i := range area.Databases[0].Objects {
		o := &area.Databases[0].Objects[i]
		switch o.ObjectType {
		case "procedure":
			procs++
		case "trigger":
			trigs++
		}
		if o.Name == "byroyalty" {
			byroyalty = o
		}
		if !o.Hidden && (o.Source == "" || len(o.SourceDigest) != 64) {
			t.Fatalf("%s: missing verbatim source or digest", o.Name)
		}
	}
	if procs < 8 || trigs < 2 {
		t.Fatalf("pubs2 procedural counts: procs=%d trigs=%d", procs, trigs)
	}
	if byroyalty == nil || !strings.Contains(byroyalty.Source, "titleauthor") {
		t.Fatalf("byroyalty source must contain its titleauthor query")
	}
}

// AC-APC-02
func TestASEProcedural_Live_GroupsAndTriggers(t *testing.T) {
	area := collectPubs2Procedural(t)
	var ordinals []int
	historyObjects := 0
	events := map[string][]string{}
	tables := map[string]string{}
	for _, o := range area.Databases[0].Objects {
		if o.Name == "demo_group" {
			ordinals = append(ordinals, o.GroupOrdinal)
		}
		if o.Name == "history_proc" {
			historyObjects++
			if o.GroupOrdinal != 0 {
				t.Fatalf("multi-chunk history_proc is not a group, got ordinal %d", o.GroupOrdinal)
			}
		}
		if o.ObjectType == "trigger" {
			events[o.Name] = o.TriggerEvents
			tables[o.Name] = o.TriggerTable
		}
	}
	sort.Ints(ordinals)
	if len(ordinals) != 2 || ordinals[0] != 1 || ordinals[1] != 2 {
		t.Fatalf("demo_group ordinals = %v, want [1 2]", ordinals)
	}
	if historyObjects != 1 {
		t.Fatalf("history_proc chunk concatenation produced %d objects, want 1", historyObjects)
	}
	if tables["totalsales_trig"] != "salesdetail" ||
		strings.Join(events["totalsales_trig"], ",") != "delete,insert,update" {
		t.Fatalf("totalsales_trig binding = %s %v", tables["totalsales_trig"], events["totalsales_trig"])
	}
	if tables["deltitle"] != "titles" || strings.Join(events["deltitle"], ",") != "delete" {
		t.Fatalf("deltitle binding = %s %v", tables["deltitle"], events["deltitle"])
	}
}

// AC-APC-03
func TestASEProcedural_Live_Dependencies(t *testing.T) {
	area := collectPubs2Procedural(t)
	found := false
	for _, d := range area.Databases[0].Dependencies {
		if d.Reliability != "declared" {
			t.Fatalf("increment 1 edges must be declared, got %q", d.Reliability)
		}
		if d.FromDatabase == "" || d.FromOwner == "" || d.ToDatabase == "" || d.ToOwner == "" {
			t.Fatalf("edge endpoints must carry database+owner: %+v", d)
		}
		if d.From == "byroyalty" && d.To == "titleauthor" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected declared edge byroyalty -> titleauthor")
	}
}

// AC-APC-05
func TestASEProcedural_Live_InsufficientPrivileges(t *testing.T) {
	cfg := liveConfig(t)
	cfg.User, cfg.Password = "lowpriv", "lowpriv123"
	cfg.Databases = []string{"privtest"}
	area, err := CollectProcedural(context.Background(), cfg)
	if err != nil {
		t.Fatalf("permission problems must classify, not error: %v", err)
	}
	scope := area.Databases[0]
	if scope.Status != migrationsnapshot.StatusInsufficientPrivileges || scope.StatusDetail == "" || len(scope.Objects) != 0 {
		t.Fatalf("scope = %+v", scope)
	}
}

// AC-APC-06 — B5
func TestASEProcedural_Live_HiddenSource(t *testing.T) {
	area := collectPubs2Procedural(t)
	for _, o := range area.Databases[0].Objects {
		if o.Name == "hidden_demo_proc" {
			if !o.Hidden || o.HiddenReason == "" || o.Source != "" || o.SourceDigest != "" {
				t.Fatalf("hidden object must be a classified gap: %+v", o)
			}
			return
		}
	}
	t.Fatalf("hidden_demo_proc not found in collection")
}

// AC-APC-07
func TestASEProceduralCollector_InvalidConfig(t *testing.T) {
	for name, cfg := range map[string]Config{
		"empty":   {},
		"no-host": {Port: 5100, User: "sa", Password: "x", Databases: []string{"pubs2"}},
	} {
		if _, err := CollectProcedural(context.Background(), cfg); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("%s: expected ErrInvalidConfig, got %v", name, err)
		}
	}
}

// AC-APC-08 — increment 2 (#1086): scalar functions collected verbatim with
// declared dependency edges, identical handling to procedures.
func TestLive_ASEFunctions(t *testing.T) {
	area, err := CollectProcedural(context.Background(), liveConfig(t))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	var fn *migrationsnapshot.ProceduralObject
	edge := false
	for di := range area.Databases {
		db := &area.Databases[di]
		if db.Name != "pubs2" {
			continue
		}
		for oi := range db.Objects {
			o := &db.Objects[oi]
			if o.Name == "full_title" && o.ObjectType == "function" {
				fn = o
			}
		}
		for _, e := range db.Dependencies {
			if e.From == "full_title" && e.To == "titles" && e.Reliability == "declared" {
				edge = true
			}
		}
	}
	if fn == nil {
		t.Fatalf("function full_title missing (type SF must be collected)")
	}
	if !strings.Contains(fn.Source, "returns varchar(140)") || fn.SourceDigest == "" {
		t.Fatalf("function source not verbatim: %+v", fn)
	}
	if !edge {
		t.Fatalf("declared edge full_title -> titles missing")
	}
}

// AC-SEC-01 — principals, memberships, grants, ownership (#1087).
func TestLive_ASESecurityFixture(t *testing.T) {
	area, err := CollectSecurity(context.Background(), liveConfig(t))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	var pubs2 *migrationsnapshot.SecurityDatabase
	for di := range area.Databases {
		if area.Databases[di].Name == "pubs2" {
			pubs2 = &area.Databases[di]
		}
	}
	if pubs2 == nil || pubs2.Status != migrationsnapshot.StatusCollected {
		t.Fatalf("pubs2 scope missing: %+v", area.Databases)
	}
	kinds := map[string]string{}
	for _, p := range pubs2.Principals {
		kinds[p.Name] = p.Kind
	}
	if kinds["dbo"] != "user" || kinds["public"] != "group" || kinds["accounting"] != "group" {
		t.Fatalf("principals = %v", kinds)
	}
	wantGrant := func(grantee, priv, object string) {
		t.Helper()
		for _, g := range pubs2.Grants {
			if g.Grantee == grantee && g.Privilege == priv && g.Object == object {
				if g.State != "grant" || g.Grantor == "" {
					t.Fatalf("grant shape: %+v", g)
				}
				return
			}
		}
		t.Fatalf("grant %s/%s on %s missing", grantee, priv, object)
	}
	wantGrant("accounting", "update", "titles")
	wantGrant("public", "execute", "byroyalty")
	owns := map[string]string{}
	for _, o := range pubs2.Ownership {
		owns[o.ObjectType+":"+o.Object] = o.Owner
	}
	if owns["table:titles"] != "dbo" || owns["procedure:byroyalty"] != "dbo" {
		t.Fatalf("ownership = %v", owns)
	}
	raw1, _ := json.Marshal(area)
	area2, err := CollectSecurity(context.Background(), liveConfig(t))
	if err != nil {
		t.Fatalf("collect 2: %v", err)
	}
	raw2, _ := json.Marshal(area2)
	if string(raw1) != string(raw2) {
		t.Fatalf("payload not deterministic (INV-SEC-01)")
	}
}

// AC-SEC-02 — unknown action codes preserved verbatim (INV-SEC-02).
func TestLive_ASESecurityUnknownActions(t *testing.T) {
	area, err := CollectSecurity(context.Background(), liveConfig(t))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	found := false
	for _, db := range area.Databases {
		if db.Name != "pubs2" {
			continue
		}
		for _, g := range db.Grants {
			if strings.HasPrefix(g.Privilege, "action-") {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("installed guest grants carry codes beyond the named set; none surfaced as action-<n>")
	}
}

// AC-APC-09/10 — increment 3 (#1086): rules and defaults as code
// objects with verbatim source and binding edges both ways (fixture:
// scripts/dev/ase-fixture-rulebind.sql).
func TestLive_ASERulesDefaults(t *testing.T) {
	cfg := liveConfig(t)
	cfg.Databases = []string{"pubs2"}
	area, err := CollectProcedural(context.Background(), cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	objs := map[string]migrationsnapshot.ProceduralObject{}
	for _, d := range area.Databases {
		for _, o := range d.Objects {
			objs[o.Name] = o
		}
	}

	// AC-APC-09 — the five standalone objects, verbatim with digests;
	// the CHECK-constraint artifact stays structural.
	if _, ok := objs["chk_qty_positive"]; ok {
		t.Fatal("chk_qty_positive is a CHECK-constraint artifact, not a standalone rule — must not appear as a procedural object")
	}
	for name, typ := range map[string]string{
		"title_idrule": "rule", "pub_idrule": "rule",
		"datedflt": "default", "phonedflt": "default", "typedflt": "default",
	} {
		o, ok := objs[name]
		if !ok {
			t.Fatalf("object %s missing", name)
		}
		if o.ObjectType != typ || len(o.SourceDigest) != 64 ||
			!strings.Contains(strings.ToLower(o.Source), "create "+typ) {
			t.Fatalf("%s = {type %s, digest %d chars, source %.40q}", name, o.ObjectType, len(o.SourceDigest), o.Source)
		}
	}

	// AC-APC-10 — bindings both ways, deterministically ordered.
	wantCol := func(name, table, column string) {
		t.Helper()
		o := objs[name]
		for _, b := range o.Bindings {
			if b.Kind == "column" && b.Table == table && b.Column == column {
				return
			}
		}
		t.Fatalf("%s: column binding {%s,%s} missing: %+v", name, table, column, o.Bindings)
	}
	wantCol("title_idrule", "titles", "title_id")
	wantCol("typedflt", "titles", "type")
	wantCol("datedflt", "titles", "pubdate")
	wantUT := func(name, ut string) {
		t.Helper()
		o := objs[name]
		for _, b := range o.Bindings {
			if b.Kind == "user_type" && b.UserType == ut {
				return
			}
		}
		t.Fatalf("%s: user_type binding %s missing: %+v", name, ut, o.Bindings)
	}
	wantUT("meta_code_rule", "meta_code")
	wantUT("meta_code_dflt", "meta_code")
	wantCol("phonedflt", "authors", "phone")
	if n := len(objs["meta_unbound_dflt"].Bindings); n != 0 {
		t.Fatalf("meta_unbound_dflt must carry no bindings, has %d", n)
	}
	if _, ok := objs["meta_unbound_dflt"]; !ok {
		t.Fatal("fixture object meta_unbound_dflt missing (apply scripts/dev/ase-fixture-rulebind.sql)")
	}
	// Deterministic order: sorted by kind, then table/column/user_type.
	for name, o := range objs {
		if !sort.SliceIsSorted(o.Bindings, func(i, j int) bool {
			a, b := o.Bindings[i], o.Bindings[j]
			if a.Kind != b.Kind {
				return a.Kind < b.Kind
			}
			if a.Table != b.Table {
				return a.Table < b.Table
			}
			if a.Column != b.Column {
				return a.Column < b.Column
			}
			return a.UserType < b.UserType
		}) {
			t.Fatalf("%s bindings not canonically ordered: %+v", name, o.Bindings)
		}
	}
}
