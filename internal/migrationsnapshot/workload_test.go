package migrationsnapshot

import (
	"bytes"
	"testing"
)

// AC-AWC-03 — canonical ordering under shuffled input.
func TestWorkloadArea_Deterministic(t *testing.T) {
	mk := func(flip bool) WorkloadArea {
		rows := []UsageEntry{{Object: "alpha", IndexID: 0}, {Object: "alpha", IndexID: 2}, {Object: "beta"}}
		dbs := []WorkloadDatabase{{Name: "db1", ObjectUsage: rows}, {Name: "db2"}}
		cfg := []ConfigParameter{{Name: "a", Value: 1}, {Name: "b", Value: 1}}
		if flip {
			rows[0], rows[2] = rows[2], rows[0]
			dbs[0], dbs[1] = dbs[1], dbs[0]
			cfg[0], cfg[1] = cfg[1], cfg[0]
		}
		return WorkloadArea{SchemaVersion: WorkloadAreaSchemaVersion, Status: StatusCollected,
			MonitoringConfig: cfg, Databases: dbs}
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
