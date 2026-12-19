package migrationsnapshot

import (
	"bytes"
	"testing"
)

// AC-APC-04
func TestProceduralArea_DeterministicSerialization(t *testing.T) {
	build := func(swap bool) ProceduralArea {
		objs := []ProceduralObject{
			{Database: "pubs2", SchemaOrOwner: "dbo", Name: "byroyalty", ObjectType: "procedure", Source: "create proc ...", SourceDigest: "aa"},
			{Database: "pubs2", SchemaOrOwner: "dbo", Name: "history_proc", ObjectType: "procedure", GroupOrdinal: 2, Source: "x", SourceDigest: "bb"},
			{Database: "pubs2", SchemaOrOwner: "dbo", Name: "history_proc", ObjectType: "procedure", GroupOrdinal: 1, Source: "y", SourceDigest: "cc"},
		}
		deps := []DependencyEdge{
			{FromDatabase: "pubs2", FromOwner: "dbo", From: "byroyalty", ToDatabase: "pubs2", ToOwner: "dbo", To: "titleauthor", Reliability: "declared"},
			{FromDatabase: "pubs2", FromOwner: "dbo", From: "deltitle", ToDatabase: "pubs2", ToOwner: "dbo", To: "titles", Reliability: "declared"},
		}
		if swap {
			objs[0], objs[2] = objs[2], objs[0]
			deps[0], deps[1] = deps[1], deps[0]
		}
		return ProceduralArea{
			SchemaVersion: ProceduralAreaSchemaVersion,
			Status:        StatusCollected,
			Databases:     []ProceduralDatabase{{Name: "pubs2", Status: StatusCollected, Objects: objs, Dependencies: deps}},
		}
	}
	ba, da, err := build(false).MarshalDeterministic()
	if err != nil {
		t.Fatal(err)
	}
	bb, db, err := build(true).MarshalDeterministic()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(ba, bb) || da != db {
		t.Fatalf("procedural marshaling not deterministic")
	}
}
