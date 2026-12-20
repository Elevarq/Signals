//go:build ase_freetds

package sybase

import (
	"context"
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
