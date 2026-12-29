package migrationsnapshot

import (
	"bytes"
	"testing"
)

// AC-PEC-04 — canonical ordering under shuffled input.
func TestExtensionArea_Deterministic(t *testing.T) {
	mk := func(flip bool) ExtensionArea {
		exts := []ExtensionFact{{Name: "a"}, {Name: "b"}}
		deps := []ExtensionDep{{Extension: "a", Requires: "x"}, {Extension: "b", Requires: "y"}}
		if flip {
			exts[0], exts[1] = exts[1], exts[0]
			deps[0], deps[1] = deps[1], deps[0]
		}
		return ExtensionArea{SchemaVersion: ExtensionAreaSchemaVersion, Status: StatusCollected,
			Extensions: exts, Requires: deps}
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
