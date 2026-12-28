package migrationsnapshot

import (
	"bytes"
	"testing"
)

// AC-ADP-04 — canonical ordering under shuffled input.
func TestDataProfileArea_Deterministic(t *testing.T) {
	mk := func(flip bool) DataProfileArea {
		tabs := []TableProfile{{Name: "alpha"}, {Name: "beta"}}
		dbs := []DataProfileDatabase{{Name: "db1", Tables: tabs}, {Name: "db2"}}
		if flip {
			tabs[0], tabs[1] = tabs[1], tabs[0]
			dbs[0], dbs[1] = dbs[1], dbs[0]
		}
		return DataProfileArea{SchemaVersion: DataProfileAreaSchemaVersion, Status: StatusCollected, Databases: dbs}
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
