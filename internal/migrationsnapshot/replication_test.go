package migrationsnapshot

import (
	"bytes"
	"testing"
)

// AC-PRC-05 — canonical ordering under shuffled input.
func TestReplicationArea_Deterministic(t *testing.T) {
	mk := func(flip bool) ReplicationArea {
		sl := []ReplicationSlot{{Name: "s1"}, {Name: "s2"}}
		pb := []Publication{{Name: "p1"}, {Name: "p2"}}
		sb := []Subscription{{Name: "u1"}, {Name: "u2"}}
		tr := []RelationSize{{Name: "r1", Bytes: 2}, {Name: "r2", Bytes: 2}}
		if flip {
			sl[0], sl[1] = sl[1], sl[0]
			pb[0], pb[1] = pb[1], pb[0]
			sb[0], sb[1] = sb[1], sb[0]
			tr[0], tr[1] = tr[1], tr[0]
		}
		return ReplicationArea{SchemaVersion: ReplicationAreaSchemaVersion, Status: StatusCollected,
			Slots: sl, Publications: pb, Subscriptions: sb, TopRelations: tr}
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
