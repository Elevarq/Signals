package config

import (
	"path/filepath"
	"strings"
	"testing"
)

// TC-CCF-14 (CCF-R011, #1146): label is the preferred spelling of the identity
// key and an exact alias of name — switching the key alone changes NOTHING
// observable (target identity, default credential reference, explicit
// credential override, plan-relevant fields).

const labelFacadeTmpl = `export_directory: /srv/shared/signals
databases:
  - %s: orders-production
    engine: postgresql
    host: 192.0.2.10
    port: 5432
    database: orders
    username: signals_ro
  - %s: orders-dr
    engine: postgresql
    host: 192.0.2.11
    database: orders
    username: signals_ro
    credential: shared-ro
`

func TestCustomerFacadeLabelAliasesName(t *testing.T) {
	var got [2]Config
	for i, key := range []string{"label", "name"} {
		yaml := strings.ReplaceAll(labelFacadeTmpl, "%s", key)
		cfg, err := Load(writeFacade(t, yaml))
		if err != nil {
			t.Fatalf("Load facade with %s: %v", key, err)
		}
		got[i] = cfg
	}
	for _, cfg := range got {
		if len(cfg.Targets) != 2 {
			t.Fatalf("want 2 targets, got %d", len(cfg.Targets))
		}
	}
	for i := range got[0].Targets {
		l, n := got[0].Targets[i], got[1].Targets[i]
		if l.Name != n.Name {
			t.Errorf("target %d: Name %q (label) != %q (name)", i, l.Name, n.Name)
		}
		if l.PasswordFile != n.PasswordFile {
			t.Errorf("target %d: PasswordFile %q (label) != %q (name)", i, l.PasswordFile, n.PasswordFile)
		}
		if l.DBName != n.DBName || l.Host != n.Host || l.Port != n.Port || l.User != n.User || l.Engine != n.Engine {
			t.Errorf("target %d: connection fields differ between label and name spellings", i)
		}
	}
	// The default credential reference is the label; the explicit credential
	// override is preserved (CCF-R004 semantics unchanged).
	if want := filepath.Join(CredentialMountDir, "orders-production"); got[0].Targets[0].PasswordFile != want {
		t.Errorf("default credential ref = %q, want %q (defaults to the label)", got[0].Targets[0].PasswordFile, want)
	}
	if want := filepath.Join(CredentialMountDir, "shared-ro"); got[0].Targets[1].PasswordFile != want {
		t.Errorf("explicit credential ref = %q, want %q", got[0].Targets[1].PasswordFile, want)
	}
}

// TC-CCF-14: two hosts, same connection database, distinct labels — the
// customer problem that motivated the key (#1146).
func TestCustomerFacadeLabelDistinctSameDatabase(t *testing.T) {
	cfg, err := Load(writeFacade(t, `export_directory: /srv/shared/signals
databases:
  - label: orders-production
    engine: postgresql
    host: 192.0.2.10
    database: orders
    username: signals_ro
  - label: orders-staging
    engine: postgresql
    host: 192.0.2.20
    database: orders
    username: signals_ro
`))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Targets) != 2 {
		t.Fatalf("want 2 targets, got %d", len(cfg.Targets))
	}
	if cfg.Targets[0].Name == cfg.Targets[1].Name {
		t.Errorf("labels must stay distinct identities, both = %q", cfg.Targets[0].Name)
	}
	if cfg.Targets[0].DBName != "orders" || cfg.Targets[1].DBName != "orders" {
		t.Errorf("both targets must connect to database 'orders'")
	}

	// Duplicate EFFECTIVE identity across mixed spellings is rejected.
	_, err = Load(writeFacade(t, `export_directory: /srv/shared/signals
databases:
  - label: orders
    engine: postgresql
    host: 192.0.2.10
    database: orders
    username: signals_ro
  - name: orders
    engine: postgresql
    host: 192.0.2.20
    database: orders
    username: signals_ro
`))
	if err == nil {
		t.Fatal("duplicate effective identity (label + name spelling the same value) must be rejected")
	}
	if !strings.Contains(err.Error(), "orders") {
		t.Errorf("duplicate error should name the value, got: %v", err)
	}
}

// TC-CCF-15 (failure): both keys together is a hard error with a correction
// naming both keys; neither key keeps the existing missing-identity error;
// label values get the same token validation as name.
func TestCustomerFacadeLabelAndNameConflict(t *testing.T) {
	_, err := Load(writeFacade(t, `export_directory: /srv/shared/signals
databases:
  - label: orders-production
    name: orders
    engine: postgresql
    host: 192.0.2.10
    database: orders
    username: signals_ro
`))
	if err == nil {
		t.Fatal("an entry with both label and name must fail to load")
	}
	msg := err.Error()
	for _, want := range []string{"label", "name"} {
		if !strings.Contains(msg, want) {
			t.Errorf("conflict error must name %q; got: %v", want, err)
		}
	}

	_, err = Load(writeFacade(t, `export_directory: /srv/shared/signals
databases:
  - engine: postgresql
    host: 192.0.2.10
    database: orders
    username: signals_ro
`))
	if err == nil {
		t.Fatal("an entry with neither label nor name must fail to load")
	}
}

func TestCustomerFacadeLabelValidation(t *testing.T) {
	_, err := Load(writeFacade(t, `export_directory: /srv/shared/signals
databases:
  - label: ../escape
    engine: postgresql
    host: 192.0.2.10
    database: orders
    username: signals_ro
`))
	if err == nil {
		t.Fatal("a path-shaped label must be rejected (it is the default credential reference)")
	}
	// The rejection must come from TOKEN VALIDATION, not from the strict
	// decoder not knowing the key — that would pass vacuously pre-#1146.
	if strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("label was rejected as an unknown key, not by token validation: %v", err)
	}
	if !strings.Contains(err.Error(), "label") {
		t.Errorf("label validation error should say 'label', got: %v", err)
	}
	if !strings.Contains(err.Error(), "[A-Za-z0-9._-]") {
		t.Errorf("label validation error should state the token rule like name does, got: %v", err)
	}
}
