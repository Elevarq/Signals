package migrationsnapshot

import (
	"bytes"
	"testing"
)

// AC-ACC-05 — determinism under deliberately shuffled input order.
func TestConfigArea_Deterministic(t *testing.T) {
	mk := func(dbFirst, devFirst, parFirst bool) ConfigArea {
		dbs := []DatabaseOptions{{Name: "alpha", SizePages: 1}, {Name: "beta", SizePages: 2}}
		devs := []Device{{Name: "d1"}, {Name: "d2"}}
		pars := []ConfigParameter{{Name: "a-param", Value: 1}, {Name: "b-param", Value: 2}}
		if !dbFirst {
			dbs[0], dbs[1] = dbs[1], dbs[0]
		}
		if !devFirst {
			devs[0], devs[1] = devs[1], devs[0]
		}
		if !parFirst {
			pars[0], pars[1] = pars[1], pars[0]
		}
		return ConfigArea{
			SchemaVersion: ConfigAreaSchemaVersion, Status: StatusCollected,
			Server:    ServerEnvironment{VersionString: "v", PageSize: 16384, Parameters: pars},
			Databases: dbs, Devices: devs,
		}
	}
	b1, d1, err := mk(true, true, true).MarshalDeterministic()
	if err != nil {
		t.Fatal(err)
	}
	b2, d2, err := mk(false, false, false).MarshalDeterministic()
	if err != nil {
		t.Fatal(err)
	}
	if d1 != d2 || !bytes.Equal(b1, b2) {
		t.Fatalf("shuffled input must yield canonical bytes:\n%s\n%s", b1, b2)
	}
}

// AC-ACC-06 — tri-state case sensitivity, never guessed (INV-ACC-04).
func TestCaseSensitivityDerivation(t *testing.T) {
	cases := []struct {
		order string
		want  string // "true" | "false" | "absent"
	}{
		{"bin_iso_1", "true"},
		{"dictionary", "true"},
		{"nocase_iso1", "false"},
		{"altnoacc", "absent"},
	}
	for _, c := range cases {
		got := CaseSensitivityFor(c.order)
		switch c.want {
		case "true":
			if got == nil || !*got {
				t.Fatalf("%s: want true, got %v", c.order, got)
			}
		case "false":
			if got == nil || *got {
				t.Fatalf("%s: want false, got %v", c.order, got)
			}
		case "absent":
			if got != nil {
				t.Fatalf("%s: want absent (unknown family must carry no claim), got %v", c.order, *got)
			}
		}
	}
}
