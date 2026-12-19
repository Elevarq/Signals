package migrationsnapshot

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func sampleManifest() Manifest {
	return Manifest{
		CollectorVersion: "test-0.1", CollectorCommit: "abc1234",
		CollectedAt: "2026-12-18T12:00:00Z",
		Engine:      "sybase-ase", EngineVersion: "16.0 SP02",
		RunMode: "on-demand",
		ConsistencyPoint: ConsistencyPoint{
			Mechanism: "isolated-clone", Reference: "test", RecordedAt: "2026-12-18T11:59:00Z",
		},
		Target: TargetRef{Name: "t", Host: "h", Port: 5000},
	}
}

func sampleAreaDoc(t *testing.T) AreaDoc {
	t.Helper()
	area := sampleArea()
	payload, digest, err := area.MarshalDeterministic()
	if err != nil {
		t.Fatal(err)
	}
	return AreaDoc{
		Status: string(area.Status), SchemaVersion: area.SchemaVersion,
		Digest: digest, ItemCount: area.ItemCount(), Payload: payload,
	}
}

// AC-EMT-01 — B1
func TestBuildDocument_DeterministicComplete(t *testing.T) {
	areas := map[string]AreaDoc{"structural-catalog": sampleAreaDoc(t)}
	a, err := BuildDocument(sampleManifest(), areas)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	b, err := BuildDocument(sampleManifest(), areas)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	if !bytes.Equal(a, b) {
		t.Fatalf("not deterministic")
	}
	var doc struct {
		Metadata struct {
			SchemaVersion string `json:"schema_version"`
			Kind          string `json:"kind"`
			Engine        string `json:"engine"`
		} `json:"metadata"`
		Areas map[string]struct {
			Status        string          `json:"status"`
			SchemaVersion string          `json:"schema_version"`
			Digest        string          `json:"digest"`
			ItemCount     int             `json:"item_count"`
			Payload       json.RawMessage `json:"payload"`
		} `json:"areas"`
	}
	if err := json.Unmarshal(a, &doc); err != nil {
		t.Fatalf("parse: %v", err)
	}
	if doc.Metadata.Kind != "migration-evidence" || doc.Metadata.SchemaVersion != "signals-snapshot.v1" {
		t.Fatalf("manifest constants wrong: %+v", doc.Metadata)
	}
	e, ok := doc.Areas["structural-catalog"]
	if !ok || e.Digest == "" || e.SchemaVersion == "" || e.Status == "" || len(e.Payload) == 0 || e.ItemCount != 1 {
		t.Fatalf("incomplete area entry: %+v", e)
	}
}

// AC-EMT-02 — B2
func TestBuildDocument_InvalidInput(t *testing.T) {
	if _, err := BuildDocument(sampleManifest(), nil); err == nil || !strings.Contains(err.Error(), "area") {
		t.Fatalf("empty areas must refuse with an areas reason, got %v", err)
	}
	m := sampleManifest()
	m.Engine = ""
	if _, err := BuildDocument(m, map[string]AreaDoc{"structural-catalog": sampleAreaDoc(t)}); err == nil || !strings.Contains(err.Error(), "engine") {
		t.Fatalf("missing engine must refuse, got %v", err)
	}
}

// AC-EMT-03 — B3
func TestBuildDocument_KindOwned(t *testing.T) {
	m := sampleManifest()
	m.Kind = "operational"
	out, err := BuildDocument(m, map[string]AreaDoc{"structural-catalog": sampleAreaDoc(t)})
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	var doc struct {
		Metadata struct {
			Kind string `json:"kind"`
		} `json:"metadata"`
	}
	_ = json.Unmarshal(out, &doc)
	if doc.Metadata.Kind != "migration-evidence" {
		t.Fatalf("kind = %q, builder must own it", doc.Metadata.Kind)
	}
}
