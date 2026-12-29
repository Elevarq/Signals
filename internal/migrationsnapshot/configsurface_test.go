package migrationsnapshot

import (
	"bytes"
	"testing"
)

// AC-PCS-06 — canonical ordering under shuffled input.
func TestConfigSurfaceArea_Deterministic(t *testing.T) {
	mk := func(flip bool) ConfigSurfaceArea {
		s := []SettingFact{{Name: "a"}, {Name: "b"}}
		o := []SettingScope{{Database: "d1"}, {Database: "d2"}}
		if flip {
			s[0], s[1] = s[1], s[0]
			o[0], o[1] = o[1], o[0]
		}
		return ConfigSurfaceArea{SchemaVersion: ConfigSurfaceAreaSchemaVersion, Status: StatusCollected,
			Settings: s, Overrides: o}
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
