package migrationsnapshot

import "testing"

// MarshalDeterministic pins canonical ordering: shuffled input yields
// identical bytes and digest (sibling-area precedent).
func TestSecurityArea_MarshalDeterministic(t *testing.T) {
	mk := func(flip bool) SecurityArea {
		grants := []Grant{
			{Grantee: "b", Privilege: "select", ObjectType: "table", Object: "t2", State: "grant"},
			{Grantee: "a", Privilege: "update", ObjectType: "table", Object: "t1", State: "grant"},
		}
		principals := []Principal{{Name: "z", Kind: "user"}, {Name: "a", Kind: "group"}}
		owns := []Ownership{{Object: "t2", ObjectType: "table", Owner: "dbo"}, {Object: "p1", ObjectType: "procedure", Owner: "dbo"}}
		if flip {
			grants[0], grants[1] = grants[1], grants[0]
			principals[0], principals[1] = principals[1], principals[0]
			owns[0], owns[1] = owns[1], owns[0]
		}
		return SecurityArea{
			SchemaVersion: SecurityAreaSchemaVersion, Status: StatusCollected,
			Databases: []SecurityDatabase{{
				Name: "db1", Status: StatusCollected,
				Principals: principals, Grants: grants, Ownership: owns,
			}},
		}
	}
	r1, d1, err := mk(false).MarshalDeterministic()
	if err != nil {
		t.Fatal(err)
	}
	r2, d2, err := mk(true).MarshalDeterministic()
	if err != nil {
		t.Fatal(err)
	}
	if string(r1) != string(r2) || d1 != d2 || len(d1) != 64 {
		t.Fatalf("marshal not canonical:\n%s\nvs\n%s", r1, r2)
	}
	if n := mk(false).ItemCount(); n != 2 {
		t.Fatalf("ItemCount = %d, want 2 (grant rows)", n)
	}
}
