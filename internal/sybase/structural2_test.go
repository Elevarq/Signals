//go:build ase_freetds

package sybase

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/migrationsnapshot"
	freetds "github.com/minus5/gofreetds"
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

// AC-ASC-14 — increment 3 (#1085): computed columns carry the virtual
// marking and their verbatim expressions.
func TestLive_ASEComputedColumns(t *testing.T) {
	area, err := Collect(context.Background(), liveConfig(t))
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	var lines *migrationsnapshot.Table
	for di := range area.Databases {
		if area.Databases[di].Name != "pubs2" {
			continue
		}
		for ti := range area.Databases[di].Tables {
			if area.Databases[di].Tables[ti].Name == "order_lines" {
				lines = &area.Databases[di].Tables[ti]
			}
		}
	}
	if lines == nil {
		t.Fatalf("fixture table order_lines missing (apply scripts/dev/ase-fixture-computed.sql)")
	}
	byName := map[string]migrationsnapshot.Column{}
	for _, c := range lines.Columns {
		byName[c.Name] = c
	}
	total := byName["line_total"]
	if !total.Virtual || !strings.Contains(total.DefaultExpression, "qty * unit_price materialized") {
		t.Fatalf("line_total = %+v (verbatim materialized expression required)", total)
	}
	upper := byName["descr_upper"]
	if !upper.Virtual || !strings.Contains(upper.DefaultExpression, "upper(descr)") {
		t.Fatalf("descr_upper = %+v", upper)
	}
	if qty := byName["qty"]; qty.Virtual || qty.DefaultExpression != "" {
		t.Fatalf("ordinary column polluted: %+v", qty)
	}
}

// AC-ASC-15/16/17 — increment 4 (#1085): lock scheme, identity gap,
// ignore_dup_key, and the fixed restrict referential action.
func TestLive_ASEStructuralMetadata(t *testing.T) {
	d := collectDB(t, "pubs2")
	tables := map[string]*migrationsnapshot.Table{}
	for i := range d.Tables {
		tables[d.Tables[i].Name] = &d.Tables[i]
	}
	locked := tables["meta_locked"]
	if locked == nil {
		t.Fatalf("fixture table meta_locked missing (apply scripts/dev/ase-fixture-metadata.sql)")
	}

	// AC-ASC-15 — lock scheme + identity gap.
	if locked.LockScheme != "datarows" {
		t.Fatalf("meta_locked lock_scheme = %q, want datarows", locked.LockScheme)
	}
	if locked.IdentityGap != 250 {
		t.Fatalf("meta_locked identity_gap = %d, want 250", locked.IdentityGap)
	}
	titles := tables["titles"]
	if titles == nil || titles.LockScheme != "allpages" {
		t.Fatalf("titles lock_scheme = %+v, want allpages", titles)
	}
	if titles.IdentityGap != 0 {
		t.Fatalf("titles identity_gap = %d, want 0 (unset)", titles.IdentityGap)
	}

	// AC-ASC-16 — ignore_dup_key derived from status bit 1.
	byIdx := map[string]migrationsnapshot.Index{}
	for _, ix := range locked.Indexes {
		byIdx[ix.Name] = ix
	}
	dup, ok := byIdx["ix_meta_dup"]
	if !ok || !dup.IgnoreDupKey || !dup.Unique {
		t.Fatalf("ix_meta_dup = %+v (want unique + ignore_dup_key)", dup)
	}
	plain, ok := byIdx["ix_meta_plain"]
	if !ok || plain.IgnoreDupKey || plain.Unique {
		t.Fatalf("ix_meta_plain = %+v (want neither)", plain)
	}

	// AC-ASC-17 — declarative FK carries the fixed restrict action.
	child := tables["meta_child"]
	if child == nil || len(child.ForeignKeys) == 0 {
		t.Fatalf("meta_child foreign key missing: %+v", child)
	}
	if got := child.ForeignKeys[0].ReferentialAction; got != "restrict" {
		t.Fatalf("meta_child fk referential_action = %q, want restrict", got)
	}
}

// AC-ASC-19 — increment 5 (#1096): engine-native stable identity.
func TestLive_ASESourceIdentity(t *testing.T) {
	d1 := collectDB(t, "pubs2")
	if d1.Identity == nil {
		t.Fatal("pubs2 identity block missing")
	}
	if d1.Identity.EngineDBID <= 0 || d1.Identity.Created == "" || d1.Identity.ServerName != "MYSYBASE" {
		t.Fatalf("identity = %+v", d1.Identity)
	}
	d2 := collectDB(t, "pubs2")
	if d2.Identity == nil || *d1.Identity != *d2.Identity {
		t.Fatalf("identity not stable across collections: %+v vs %+v", d1.Identity, d2.Identity)
	}
}

// AC-ASC-21 — increment 5 (#1096): a failed identity read is a named
// gap, never silent; the scope itself stays collected.
func TestLive_ASESourceIdentityGap(t *testing.T) {
	orig := readSourceIdentity
	readSourceIdentity = func(conn *freetds.Conn, db string) (*migrationsnapshot.SourceIdentity, error) {
		return nil, errors.New("injected identity failure")
	}
	defer func() { readSourceIdentity = orig }()

	d := collectDB(t, "pubs2")
	if d.Identity != nil {
		t.Fatalf("identity must be absent on read failure: %+v", d.Identity)
	}
	if d.Status != migrationsnapshot.StatusCollected || len(d.Tables) == 0 {
		t.Fatalf("scope must stay collected with tables: status=%s tables=%d", d.Status, len(d.Tables))
	}
	if !strings.Contains(d.StatusDetail, "identity") {
		t.Fatalf("status_detail must name the identity gap, got %q", d.StatusDetail)
	}
}

// AC-ASC-22 / AC-SEC-04 — #1098 parity: user messages verbatim in the
// backend's read order, and aliases name-resolved (fixture:
// scripts/dev/ase-fixture-parity2.sql).
func TestLive_ASEUserMessagesAndParity(t *testing.T) {
	d := collectDB(t, "pubs2")
	var msg *migrationsnapshot.UserMessage
	for i := range d.UserMessages {
		if d.UserMessages[i].Error == 20001 {
			msg = &d.UserMessages[i]
		}
	}
	if msg == nil || msg.Description != "test message for parity" {
		t.Fatalf("user message 20001 = %+v (apply scripts/dev/ase-fixture-parity2.sql)", msg)
	}
	if !sort.SliceIsSorted(d.UserMessages, func(i, j int) bool {
		a, b := d.UserMessages[i], d.UserMessages[j]
		if a.Error != b.Error {
			return a.Error < b.Error
		}
		return a.LangID < b.LangID
	}) {
		t.Fatal("user messages not in the backend's (error, langid) order")
	}

	cfg := liveConfig(t)
	cfg.Databases = []string{"pubs2", "privtest"}
	sec, err := CollectSecurity(context.Background(), cfg)
	if err != nil {
		t.Fatalf("security: %v", err)
	}
	byDB := map[string]migrationsnapshot.SecurityDatabase{}
	for _, db := range sec.Databases {
		byDB[db.Name] = db
	}
	found := false
	for _, a := range byDB["pubs2"].Aliases {
		if a.Login == "lowpriv" && a.User == "dbo" {
			found = true
		}
	}
	if !found {
		t.Fatalf("pubs2 alias lowpriv->dbo missing: %+v", byDB["pubs2"].Aliases)
	}
	if n := len(byDB["privtest"].Aliases); n != 0 {
		t.Fatalf("privtest must carry no aliases, has %d", n)
	}
	// B-SEC-ALIAS ordering: two fixture aliases make order observable.
	al := byDB["pubs2"].Aliases
	if len(al) < 2 {
		t.Fatalf("fixture provides two aliases, got %d", len(al))
	}
	if !sort.SliceIsSorted(al, func(i, j int) bool { return al[i].Login < al[j].Login }) {
		t.Fatalf("aliases not canonically ordered: %+v", al)
	}
	// B15 omitempty: a message-less scope carries no user_messages.
	pv := collectDB(t, "privtest")
	if n := len(pv.UserMessages); n != 0 {
		t.Fatalf("privtest must carry no user_messages, has %d", n)
	}
}
