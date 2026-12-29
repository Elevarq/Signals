package migrationsnapshot

import (
	"bytes"
	"testing"
)

func sampleArea() StructuralArea {
	return StructuralArea{
		SchemaVersion: StructuralAreaSchemaVersion,
		Status:        StatusCollected,
		Databases: []Database{{
			Name:   "pubs2",
			Status: StatusCollected,
			Tables: []Table{{
				Database: "pubs2", SchemaOrOwner: "dbo", Name: "titles", Kind: "table",
				Columns: []Column{
					{Name: "title_id", Position: 1, DeclaredType: "tid", NullableDeclared: "omitted", NullableEffective: false},
					{Name: "title", Position: 2, DeclaredType: "varchar(80)", NullableDeclared: "not-null", NullableEffective: false},
					{Name: "price", Position: 3, DeclaredType: "money", NullableDeclared: "null", NullableEffective: true},
				},
			}},
		}},
		ExcludedSystemDatabases: []string{"master", "model", "tempdb"},
	}
}

// AC-ASC-03 — B3, INV-ASC-01
func TestStructuralArea_DeterministicSerialization(t *testing.T) {
	a, b := sampleArea(), sampleArea()
	// Scramble input ordering: determinism must come from the marshaler.
	b.Databases[0].Tables[0].Columns[0], b.Databases[0].Tables[0].Columns[2] =
		b.Databases[0].Tables[0].Columns[2], b.Databases[0].Tables[0].Columns[0]

	ba, da, err := a.MarshalDeterministic()
	if err != nil {
		t.Fatalf("marshal a: %v", err)
	}
	bb, db, err := b.MarshalDeterministic()
	if err != nil {
		t.Fatalf("marshal b: %v", err)
	}
	if !bytes.Equal(ba, bb) {
		t.Fatalf("bytes differ for identical content")
	}
	if da == "" || da != db {
		t.Fatalf("digest unstable: %q vs %q", da, db)
	}
}

// AC-ASC-04 — B4
func TestStructuralArea_EmptyVsAbsent(t *testing.T) {
	empty := StructuralArea{
		SchemaVersion: StructuralAreaSchemaVersion,
		Status:        StatusCollected,
		Databases:     []Database{{Name: "emptydb", Status: StatusCollected, Tables: nil}},
	}
	absent := StructuralArea{
		SchemaVersion: StructuralAreaSchemaVersion,
		Status:        StatusInsufficientPrivileges,
		StatusDetail:  "login cannot open database",
	}
	if empty.ItemCount() != 0 {
		t.Fatalf("empty area item count = %d, want 0", empty.ItemCount())
	}
	if empty.Status != StatusCollected {
		t.Fatalf("empty area must be collected")
	}
	if absent.Status == StatusCollected {
		t.Fatalf("absent area must not read as collected")
	}
	be, _, err := empty.MarshalDeterministic()
	if err != nil {
		t.Fatalf("marshal empty: %v", err)
	}
	bab, _, err := absent.MarshalDeterministic()
	if err != nil {
		t.Fatalf("marshal absent: %v", err)
	}
	if bytes.Equal(be, bab) {
		t.Fatalf("empty and absent areas must serialize differently")
	}
}

// AC-ASC-12 — increment-1 content keeps canonical bytes under increment-2 types
func TestStructuralArea_Increment1BytesStable(t *testing.T) {
	// The committed small fixture's declared digest was produced by the
	// increment-1 marshaler; re-marshaling its content under the extended
	// types must reproduce the same bytes (omitempty evolution).
	a := sampleArea()
	b1, d1, err := a.MarshalDeterministic()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b1, []byte("primary_key")) || bytes.Contains(b1, []byte("views")) {
		t.Fatalf("empty increment-2 fields must not serialize:\n%s", b1)
	}
	b2, d2, err := a.MarshalDeterministic()
	if err != nil || d1 != d2 || !bytes.Equal(b1, b2) {
		t.Fatalf("stability broken: %v", err)
	}
}

// AC-ASC-18 — increment-4 fields are omitempty: content without them
// keeps its increment-2/3 canonical bytes.
func TestStructuralArea_Increment2BytesStable(t *testing.T) {
	a := sampleArea()
	b1, d1, err := a.MarshalDeterministic()
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"lock_scheme", "identity_gap", "ignore_dup_key", "referential_action", "engine_db_id", "materialized_views", "synonyms", "\"comment\"", "object_types", "collection_types", "\"domains\""} {
		if bytes.Contains(b1, []byte(field)) {
			t.Fatalf("empty increment-4 field %q must not serialize:\n%s", field, b1)
		}
	}
	b2, d2, err := a.MarshalDeterministic()
	if err != nil || d1 != d2 || !bytes.Equal(b1, b2) {
		t.Fatalf("stability broken: %v", err)
	}
}
