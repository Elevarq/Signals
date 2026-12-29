package migrationsnapshot

import (
	"bytes"
	"testing"
)

// AC-PCC-04 — canonical ordering under shuffled input.
func TestCollationArea_Deterministic(t *testing.T) {
	mk := func(flip bool) CollationArea {
		cols := []CollationFact{{Name: "a"}, {Name: "b"}}
		deps := []CollationDepend{{Index: "i1"}, {Index: "i2"}}
		if flip {
			cols[0], cols[1] = cols[1], cols[0]
			deps[0], deps[1] = deps[1], deps[0]
		}
		return CollationArea{SchemaVersion: CollationAreaSchemaVersion, Status: StatusCollected,
			Collations: cols, DependentIndexes: deps}
	}
	b1, d1, err := mk(false).MarshalDeterministic()
	if err != nil {
		t.Fatal(err)
	}
	b2, d2, err := mk(true).MarshalDeterministic()
	if err != nil {
		t.Fatal(err)
	}
	if d1 != d2 || !bytes.Equal(b1, b2) {
		t.Fatalf("shuffled input must yield canonical bytes:\n%s\n%s", b1, b2)
	}
}
