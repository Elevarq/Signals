//go:build ase_freetds

package sybase

import (
	"context"
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

func collectDB(t *testing.T, db string) migrationsnapshot.Database {
	t.Helper()
	cfg := liveConfig(t)
	cfg.Databases = []string{db}
	area, err := Collect(context.Background(), cfg)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if len(area.Databases) != 1 || area.Databases[0].Status != migrationsnapshot.StatusCollected {
		t.Fatalf("scope = %+v", area.Databases)
	}
	return area.Databases[0]
}

func findTable(t *testing.T, d migrationsnapshot.Database, name string) migrationsnapshot.Table {
	t.Helper()
	for _, tb := range d.Tables {
		if tb.Name == name {
			return tb
		}
	}
	t.Fatalf("table %s not found", name)
	return migrationsnapshot.Table{}
}

// AC-ASC-08 — B6. Declarative PK asserted on pubs3 (pubs2 predates
// declarative constraints: its titleidind is a plain unique index and must
// remain an Index, never an inferred PrimaryKey).
func TestASEStructural2_Live_KeysAndIndexes(t *testing.T) {
	d3 := collectDB(t, "pubs3")
	titles := findTable(t, d3, "titles")
	if titles.PrimaryKey == nil || strings.Join(titles.PrimaryKey.Columns, ",") != "title_id" {
		t.Fatalf("pubs3 titles primary key = %+v", titles.PrimaryKey)
	}
	d := collectDB(t, "pubs2")
	t2 := findTable(t, d, "titles")
	if t2.PrimaryKey != nil {
		t.Fatalf("pubs2 titles has no declarative PK; inferring one from titleidind is dishonest: %+v", t2.PrimaryKey)
	}
	authors := findTable(t, d, "authors")
	var aunmind *migrationsnapshot.Index
	for i := range authors.Indexes {
		if authors.Indexes[i].Name == "aunmind" {
			aunmind = &authors.Indexes[i]
		}
		if authors.Indexes[i].EngineStatus == nil {
			t.Fatalf("raw status bits must be preserved on %s", authors.Indexes[i].Name)
		}
	}
	// aunmind keys (au_lname, au_fname): ASE keycnt=3 includes the row
	// pointer on nonclustered indexes; trailing NULL slots are dropped.
	if aunmind == nil || aunmind.Unique || len(aunmind.Columns) != 2 {
		t.Fatalf("aunmind = %+v", aunmind)
	}
	if aunmind.Columns[0] != "au_lname" || aunmind.Columns[1] != "au_fname" {
		t.Fatalf("aunmind column order = %v", aunmind.Columns)
	}
}

// AC-ASC-09 — B7
func TestASEStructural2_Live_ForeignKeys(t *testing.T) {
	d := collectDB(t, "pubs3")
	titles := findTable(t, d, "titles")
	var fk *migrationsnapshot.ForeignKey
	for i := range titles.ForeignKeys {
		if titles.ForeignKeys[i].RefTable == "publishers" {
			fk = &titles.ForeignKeys[i]
		}
	}
	if fk == nil {
		t.Fatalf("titles -> publishers FK not found: %+v", titles.ForeignKeys)
	}
	if strings.Join(fk.Columns, ",") != "pub_id" || strings.Join(fk.RefColumns, ",") != "pub_id" || fk.RefOwner == "" || fk.Name == "" {
		t.Fatalf("fk = %+v", fk)
	}
}

// AC-ASC-10 — B8
func TestASEStructural2_Live_ChecksAndDefaults(t *testing.T) {
	d := collectDB(t, "pubs2")
	demo := findTable(t, d, "parity_demo")
	var chk *migrationsnapshot.Check
	for i := range demo.Checks {
		if demo.Checks[i].Name == "chk_qty_positive" {
			chk = &demo.Checks[i]
		}
	}
	if chk == nil || !strings.Contains(chk.Expression, "qty > 0") {
		t.Fatalf("check = %+v", chk)
	}
	authors := findTable(t, d, "authors")
	for _, c := range authors.Columns {
		if c.Name == "phone" {
			if !c.HasDefault || !strings.Contains(c.DefaultExpression, "UNKNOWN") {
				t.Fatalf("authors.phone default = %+v", c)
			}
			return
		}
	}
	t.Fatalf("authors.phone not found")
}

// AC-ASC-11 — B9
func TestASEStructural2_Live_ViewsAndUserTypes(t *testing.T) {
	d := collectDB(t, "pubs2")
	var view *migrationsnapshot.View
	for i := range d.Views {
		if d.Views[i].Name == "parity_view" {
			view = &d.Views[i]
		}
	}
	if view == nil || !strings.Contains(view.Definition, "price > 10") || len(view.SourceDigest) != 64 {
		t.Fatalf("parity_view = %+v", view)
	}
	var tid *migrationsnapshot.UserType
	for i := range d.UserTypes {
		if d.UserTypes[i].Name == "tid" {
			tid = &d.UserTypes[i]
		}
	}
	if tid == nil || !strings.Contains(tid.BaseType, "varchar") || tid.Length != 6 {
		t.Fatalf("tid = %+v", tid)
	}
}
