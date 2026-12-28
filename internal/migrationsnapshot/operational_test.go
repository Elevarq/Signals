package migrationsnapshot

import (
	"bytes"
	"testing"
)

// AC-AOP-03 — canonical ordering under shuffled input.
func TestOperationalArea_Deterministic(t *testing.T) {
	mk := func(flip bool) OperationalArea {
		srv := []RemoteServer{{Name: "alpha"}, {Name: "beta"}}
		if flip {
			srv[0], srv[1] = srv[1], srv[0]
		}
		return OperationalArea{SchemaVersion: OperationalAreaSchemaVersion,
			Status: StatusCollected, RemoteServers: srv,
			Jobs: JobsScope{Status: StatusUnavailable, StatusDetail: "x"}}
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
