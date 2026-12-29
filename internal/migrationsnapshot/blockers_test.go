package migrationsnapshot

import (
	"bytes"
	"testing"
)

// AC-PBC-04 — canonical ordering under shuffled input.
func TestBlockerArea_Deterministic(t *testing.T) {
	mk := func(flip bool) BlockerArea {
		ts := []Tablespace{{Name: "a"}, {Name: "b"}}
		rc := []RegColumn{{Table: "t1", Column: "c"}, {Table: "t2", Column: "c"}}
		ev := []EventTrigger{{Name: "e1"}, {Name: "e2"}}
		mv := []MatView{{Name: "m1"}, {Name: "m2"}}
		px := []PreparedXact{{GID: "g1"}, {GID: "g2"}}
		if flip {
			ts[0], ts[1] = ts[1], ts[0]
			rc[0], rc[1] = rc[1], rc[0]
			ev[0], ev[1] = ev[1], ev[0]
			mv[0], mv[1] = mv[1], mv[0]
			px[0], px[1] = px[1], px[0]
		}
		return BlockerArea{SchemaVersion: BlockerAreaSchemaVersion, Status: StatusCollected,
			Tablespaces: ts, RegColumns: rc, EventTriggers: ev, MatViews: mv,
			Prepared: px, PreparedCount: 2}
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
