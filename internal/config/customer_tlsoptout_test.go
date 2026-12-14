package config

import (
	"strings"
	"testing"
)

// Tests for the explicit per-target TLS opt-out (CCF-R009, INV-CCF-04;
// customer-config-facade.md, Elevarq/Signals#1028, owner decision 2026-12-14):
// `tls: false` in the customer config.yaml is the ONLY expressible departure
// from verify-full — plaintext, permitted in every environment including prod,
// never silent (ValidateStrict warning), never a fallback. TC-CCF-11.

const mixedTLSFacade = `
defaults:
  ca_file: /etc/ssl/db-ca.pem
export_directory: /srv/shared/signals
databases:
  - name: pg-legacy
    engine: postgresql
    host: pg-old.internal
    database: appdb
    username: signals_ro
    tls: false
  - name: pg-primary
    engine: postgresql
    host: pg1.internal
    database: appdb
    username: signals_ro
  - name: mysql-orders
    engine: mysql
    host: mysql1.internal
    username: signals_ro
    tls: true
`

// TC-CCF-11 (a): a mixed config — one tls: false, one omitted, one tls: true —
// loads with the opted-out target at sslmode=disable (marker set, NO CA, not
// even the global default), the others at verify-full with the global CA; the
// full validation chain accepts it under env=prod with no env override; and
// exactly one non-blocking security warning names the opted-out target.
func TestCustomerFacadeTLSOptOutMixed(t *testing.T) {
	cfg, err := Load(writeFacade(t, mixedTLSFacade))
	if err != nil {
		t.Fatalf("mixed tls/non-tls facade must load: %v", err)
	}
	if len(cfg.Targets) != 3 {
		t.Fatalf("want 3 targets, got %d", len(cfg.Targets))
	}

	legacy, ok := targetByName(cfg, "pg-legacy")
	if !ok {
		t.Fatal("pg-legacy target missing")
	}
	if legacy.SSLMode != "disable" {
		t.Errorf("tls: false target sslmode = %q, want disable", legacy.SSLMode)
	}
	if !legacy.TLSExplicitlyDisabled {
		t.Error("tls: false target must carry the explicit opt-out marker")
	}
	if legacy.SSLRootCertFile != "" {
		t.Errorf("tls: false target must carry NO CA (got %q) — the global default must not apply", legacy.SSLRootCertFile)
	}

	for _, name := range []string{"pg-primary", "mysql-orders"} {
		tgt, ok := targetByName(cfg, name)
		if !ok {
			t.Fatalf("%s target missing", name)
		}
		if tgt.SSLMode != "verify-full" {
			t.Errorf("%s: sslmode = %q, want verify-full (tls omitted/true = secure default)", name, tgt.SSLMode)
		}
		if tgt.TLSExplicitlyDisabled {
			t.Errorf("%s: opt-out marker set on a TLS target", name)
		}
		if tgt.SSLRootCertFile != "/etc/ssl/db-ca.pem" {
			t.Errorf("%s: SSLRootCertFile = %q, want the global default CA", name, tgt.SSLRootCertFile)
		}
	}

	// Validation accepts the opt-out in EVERY environment, with NO env-var
	// override: strict, prod TLS policy, and the effective-config gate.
	cfg.Env = "prod"
	if cfg.AllowInsecurePgTLS {
		t.Fatal("precondition: no insecure-TLS env override may be involved")
	}
	warnings, err := ValidateStrict(cfg)
	if err != nil {
		t.Fatalf("ValidateStrict must accept the mixed facade: %v", err)
	}
	if err := ValidateProdTLS(cfg); err != nil {
		t.Fatalf("ValidateProdTLS must permit the explicit opt-out in prod: %v", err)
	}
	effWarnings, err := ValidateEffective("prod", cfg)
	if err != nil {
		t.Fatalf("ValidateEffective(prod) must accept the mixed facade: %v", err)
	}

	// Exactly one opt-out warning, naming pg-legacy, on both warning surfaces.
	for surface, ws := range map[string][]string{"ValidateStrict": warnings, "ValidateEffective": effWarnings} {
		var hits []string
		for _, w := range ws {
			if strings.Contains(w, "TLS is explicitly disabled") {
				hits = append(hits, w)
			}
		}
		if len(hits) != 1 {
			t.Fatalf("%s: want exactly 1 TLS opt-out warning, got %d (%v)", surface, len(hits), hits)
		}
		if !strings.Contains(hits[0], "pg-legacy") {
			t.Errorf("%s: opt-out warning must name the target, got %q", surface, hits[0])
		}
		if !strings.Contains(hits[0], "UNENCRYPTED") {
			t.Errorf("%s: opt-out warning must state the connection is unencrypted, got %q", surface, hits[0])
		}
	}
}

// TC-CCF-11 (a, default-on): tls omitted and tls: true are the identical
// secure default — verify-full, no marker, no opt-out warning.
func TestCustomerFacadeTLSDefaultOn(t *testing.T) {
	body := `
export_directory: /srv/exports
databases:
  - name: pg-a
    engine: postgresql
    host: pg.internal
    database: appdb
    username: ro
  - name: pg-b
    engine: postgresql
    host: pg2.internal
    database: appdb
    username: ro
    tls: true
`
	cfg, err := Load(writeFacade(t, body))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	for _, tgt := range cfg.Targets {
		if tgt.SSLMode != "verify-full" {
			t.Errorf("%s: sslmode = %q, want verify-full", tgt.Name, tgt.SSLMode)
		}
		if tgt.TLSExplicitlyDisabled {
			t.Errorf("%s: opt-out marker must not be set without an explicit tls: false", tgt.Name)
		}
	}
	warnings, err := ValidateStrict(cfg)
	if err != nil {
		t.Fatalf("ValidateStrict: %v", err)
	}
	for _, w := range warnings {
		if strings.Contains(w, "TLS is explicitly disabled") {
			t.Errorf("no opt-out warning may fire for default-on targets, got %q", w)
		}
	}
}

// TC-CCF-11 (b): tls: false + a per-target ca_file is a fail-loud
// contradiction naming the target. A GLOBAL defaults.ca_file is NOT a
// contradiction (covered by TestCustomerFacadeTLSOptOutMixed).
func TestCustomerFacadeTLSOptOutContradiction(t *testing.T) {
	body := `
export_directory: /srv/exports
databases:
  - name: pg-legacy
    engine: postgresql
    host: pg-old.internal
    database: appdb
    username: ro
    tls: false
    ca_file: /etc/ssl/own-ca.pem
`
	_, err := Load(writeFacade(t, body))
	if err == nil {
		t.Fatal("tls: false + ca_file on the same target must fail loud")
	}
	if !strings.Contains(err.Error(), "pg-legacy") {
		t.Errorf("contradiction error must name the target, got: %v", err)
	}
	if !strings.Contains(err.Error(), "tls: false") || !strings.Contains(err.Error(), "ca_file") {
		t.Errorf("contradiction error must name both contradicting fields, got: %v", err)
	}
}

// TC-CCF-11 (d): the opt-out is facade-only. The advanced signals.yaml schema
// cannot express the marker (strict decoding rejects it as unknown), and an
// advanced sslmode=disable target WITHOUT the marker is still rejected in prod
// — ValidateProdTLS is not globally relaxed.
func TestAdvancedSchemaRejectsTLSOptOutMarker(t *testing.T) {
	advanced := `
env: prod
targets:
  - name: t1
    host: h
    dbname: d
    user: u
    sslmode: disable
    tls_explicitly_disabled: true
`
	if _, err := Load(writeNamed(t, "signals.yaml", advanced)); err == nil {
		t.Fatal("the advanced schema must reject tls_explicitly_disabled as an unknown field")
	}

	// `tls:` is not an advanced-schema field either (the opt-out is facade-only).
	advancedTLS := `
targets:
  - name: t1
    host: h
    dbname: d
    user: u
    tls: false
`
	if _, err := Load(writeNamed(t, "signals.yaml", advancedTLS)); err == nil {
		t.Fatal("the advanced schema must reject tls: as an unknown field")
	}

	// Unmarked sslmode=disable keeps the existing prod rejection.
	cfg := DefaultConfig()
	cfg.Env = "prod"
	cfg.Targets = []TargetConfig{{
		Name: "t1", Host: "h", Port: 5432, DBName: "d", User: "u",
		SSLMode: "disable", Enabled: true,
	}}
	if err := ValidateProdTLS(cfg); err == nil {
		t.Fatal("unmarked sslmode=disable must still be rejected in prod")
	}
}

// TC-CCF-11 (a): ValidateProdTLS permits EXACTLY the marked sslmode=disable
// combination; a marker paired with any other weak mode keeps the existing
// rules (there is no marked path to encrypted-but-unverified).
func TestValidateProdTLS_ExplicitOptOutPermittedWithWarning(t *testing.T) {
	base := func(mode string, marked bool) Config {
		cfg := DefaultConfig()
		cfg.Env = "prod"
		cfg.Targets = []TargetConfig{{
			Name: "legacy", Host: "h", Port: 5432, DBName: "d", User: "u",
			SSLMode: mode, Enabled: true, TLSExplicitlyDisabled: marked,
		}}
		return cfg
	}

	if err := ValidateProdTLS(base("disable", true)); err != nil {
		t.Errorf("marked sslmode=disable must be permitted in prod: %v", err)
	}
	// The permitted combination still carries the non-blocking warning.
	warnings, err := ValidateEffective("prod", base("disable", true))
	if err != nil {
		t.Fatalf("ValidateEffective must accept the marked opt-out: %v", err)
	}
	found := false
	for _, w := range warnings {
		if strings.Contains(w, "TLS is explicitly disabled") && strings.Contains(w, "legacy") {
			found = true
		}
	}
	if !found {
		t.Errorf("ValidateEffective must surface the opt-out security warning, got %v", warnings)
	}

	// Marker + any OTHER weak mode: unchanged prod rejection — no
	// encrypted-but-unverified mode rides in on the marker.
	for _, weak := range []string{"allow", "prefer", "require"} {
		if err := ValidateProdTLS(base(weak, true)); err == nil {
			t.Errorf("marked sslmode=%s must still be rejected in prod (only disable is the opt-out)", weak)
		}
	}
	// Unmarked disable: unchanged prod rejection.
	if err := ValidateProdTLS(base("disable", false)); err == nil {
		t.Error("unmarked sslmode=disable must still be rejected in prod")
	}
}

// CCF-R009: tls:false + mTLS client-certificate auth is a facade-level
// fail-loud contradiction naming `tls` (the knob the customer set) — the
// client certificate is presented inside the TLS handshake, so it cannot
// ride an unencrypted connection. (postgres-reviewer note on PR #1029: the
// downstream FC-MTLS-004 error names sslmode, which a facade customer never
// sees.)
func TestCustomerFacadeTLSOptOutMTLSContradiction(t *testing.T) {
	for name, extra := range map[string]string{
		"auth_method mtls": "    auth_method: mtls\n    sslcert: /c.pem\n    sslkey: /k.pem\n",
		"sslcert only":     "    sslcert: /c.pem\n",
		"sslkey only":      "    sslkey: /k.pem\n",
	} {
		body := "export_directory: /srv/exports\ndatabases:\n  - name: pg\n    engine: postgresql\n    host: h\n    database: d\n    username: ro\n    tls: false\n" + extra
		_, err := loadCustomerConfig([]byte(body))
		if err == nil {
			t.Errorf("%s: tls:false + mTLS material must be a fail-loud facade contradiction", name)
			continue
		}
		if !strings.Contains(err.Error(), "tls: false") || !strings.Contains(err.Error(), "pg") {
			t.Errorf("%s: error should name the target and tls: false, got: %v", name, err)
		}
	}
}
