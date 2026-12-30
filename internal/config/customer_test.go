package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Tests for the customer configuration facade (customer-config-facade.md,
// Elevarq/Signals #1015). They exercise the real Load path (discovery +
// translate + the shared env/port/duration tail) via a temp config.yaml, and
// assert the resolved in-memory Config and load-error behavior.

func writeFacade(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, CustomerConfigBasename)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatalf("write config.yaml: %v", err)
	}
	return p
}

func targetByName(cfg Config, name string) (TargetConfig, bool) {
	for _, tgt := range cfg.Targets {
		if tgt.Name == name {
			return tgt, true
		}
	}
	return TargetConfig{}, false
}

const kentFacade = `
defaults:
  ca_file: /etc/ssl/db-ca.pem
  collection_interval: 1h
export_directory: /srv/shared/signals
databases:
  - name: pg-primary
    engine: postgresql
    host: pg1.internal
    database: appdb
    username: signals_ro
  - name: pg-reporting
    engine: postgresql
    host: pg2.internal
    database: reporting
    username: signals_ro
  - name: mysql-orders
    engine: mysql
    host: mysql1.internal
    username: signals_ro
`

// TC-CCF-01: Kent scenario resolves three targets (normal).
func TestCustomerFacadeKentScenario(t *testing.T) {
	cfg, err := Load(writeFacade(t, kentFacade))
	if err != nil {
		t.Fatalf("Load facade: %v", err)
	}
	if len(cfg.Targets) != 3 {
		t.Fatalf("want 3 targets, got %d", len(cfg.Targets))
	}
	if cfg.Signals.ExportDest != "/srv/shared/signals" {
		t.Errorf("export dest = %q, want /srv/shared/signals", cfg.Signals.ExportDest)
	}
	if !cfg.Signals.ScheduledExportEnabled() {
		t.Errorf("scheduled export should be enabled when export_directory is set")
	}
	wantPort := map[string]int{"pg-primary": 5432, "pg-reporting": 5432, "mysql-orders": 3306}
	for name, port := range wantPort {
		tgt, ok := targetByName(cfg, name)
		if !ok {
			t.Fatalf("missing target %q", name)
		}
		if tgt.Port != port {
			t.Errorf("%s: port = %d, want %d", name, tgt.Port, port)
		}
		if tgt.SSLMode != "verify-full" {
			t.Errorf("%s: sslmode = %q, want verify-full", name, tgt.SSLMode)
		}
		if tgt.SSLRootCertFile != "/etc/ssl/db-ca.pem" {
			t.Errorf("%s: sslrootcert = %q, want the global default CA", name, tgt.SSLRootCertFile)
		}
		if want := filepath.Join(CredentialMountDir, name); tgt.PasswordFile != want {
			t.Errorf("%s: password_file = %q, want %q (credential defaults to name)", name, tgt.PasswordFile, want)
		}
		if !tgt.Enabled {
			t.Errorf("%s: target should be enabled", name)
		}
	}
	if _, err := ValidateStrict(cfg); err != nil {
		t.Fatalf("valid Kent facade must pass ValidateStrict: %v", err)
	}
}

// TC-CCF-02: omitted collection_interval defaults to 1h; MySQL omits database
// (server-wide) and is accepted, never defaulted to postgres (boundary).
func TestCustomerFacadeDefaultIntervalAndServerWideDB(t *testing.T) {
	body := `
export_directory: /srv/exports
databases:
  - name: mysql-a
    engine: mysql
    host: my.internal
    username: ro
    password_env: MYSQL_A_PW
`
	cfg, err := Load(writeFacade(t, body))
	if err != nil {
		t.Fatalf("Load facade: %v", err)
	}
	if cfg.Signals.PollInterval != time.Hour {
		t.Errorf("poll interval = %s, want 1h", cfg.Signals.PollInterval)
	}
	tgt := cfg.Targets[0]
	if tgt.DBName != "" {
		t.Errorf("mysql dbname = %q, want empty (server-wide, never defaulted to postgres)", tgt.DBName)
	}
}

// TC-CCF-03: an unknown/misspelled field fails loud (invalid).
func TestCustomerFacadeUnknownFieldFailsLoud(t *testing.T) {
	body := `
export_directory: /srv/exports
databases:
  - name: pg
    engine: postgresql
    host: h
    database: d
    username: ro
    passwrod: oops
`
	_, err := Load(writeFacade(t, body))
	if err == nil {
		t.Fatal("misspelled field must be a hard load error")
	}
	if !strings.Contains(err.Error(), "passwrod") {
		t.Errorf("error should name the offending key, got: %v", err)
	}
}

// TC-CCF-04: a missing required target field names the target (failure).
func TestCustomerFacadeMissingHostNamesTarget(t *testing.T) {
	body := `
export_directory: /srv/exports
databases:
  - name: pg-primary
    engine: postgresql
    database: d
    username: ro
`
	_, err := Load(writeFacade(t, body))
	if err == nil {
		t.Fatal("missing host must be a hard load error")
	}
	if !strings.Contains(err.Error(), "pg-primary") || !strings.Contains(err.Error(), "host") {
		t.Errorf("error should name the target and the missing field, got: %v", err)
	}
}

// TC-CCF-05: all five engines resolve correct default ports; an explicit port
// wins (clickhouse 9440); an unsupported engine is rejected, never downgraded.
func TestCustomerFacadeAllEnginesDefaultPorts(t *testing.T) {
	body := `
export_directory: /srv/exports
databases:
  - name: pg
    engine: postgresql
    host: h
    database: d
    username: ro
  - name: my
    engine: mysql
    host: h
    username: ro
    password_env: P
  - name: maria
    engine: mariadb
    host: h
    username: ro
    password_env: P
  - name: ss
    engine: singlestore
    host: h
    username: ro
    password_env: P
  - name: ch
    engine: clickhouse
    host: h
    username: ro
    password_env: P
  - name: ch-tls
    engine: clickhouse
    host: h
    port: 9440
    username: ro
    password_env: P
`
	cfg, err := Load(writeFacade(t, body))
	if err != nil {
		t.Fatalf("Load facade: %v", err)
	}
	want := map[string]int{"pg": 5432, "my": 3306, "maria": 3306, "ss": 3306, "ch": 9000, "ch-tls": 9440}
	for name, port := range want {
		tgt, ok := targetByName(cfg, name)
		if !ok {
			t.Fatalf("missing target %q", name)
		}
		if tgt.Port != port {
			t.Errorf("%s: port = %d, want %d", name, tgt.Port, port)
		}
	}

	bad := `
export_directory: /srv/exports
databases:
  - name: ora
    engine: oracle
    host: h
    username: ro
    password_env: P
`
	cfg2, err := Load(writeFacade(t, bad))
	if err != nil {
		t.Fatalf("Load (unsupported engine still parses): %v", err)
	}
	if _, verr := ValidateStrict(cfg2); verr == nil || !strings.Contains(verr.Error(), "not supported") {
		t.Errorf("unsupported engine must be rejected by ValidateStrict, got: %v", verr)
	}
}

// TC-CCF-06: global default CA + per-target override; verify-full preserved.
func TestCustomerFacadeCAPrecedence(t *testing.T) {
	body := `
defaults:
  ca_file: /etc/ssl/global-ca.pem
export_directory: /srv/exports
databases:
  - name: pg-global
    engine: postgresql
    host: h
    database: d
    username: ro
  - name: pg-override
    engine: postgresql
    host: h
    database: d
    username: ro
    ca_file: /etc/ssl/special-ca.pem
`
	cfg, err := Load(writeFacade(t, body))
	if err != nil {
		t.Fatalf("Load facade: %v", err)
	}
	g, _ := targetByName(cfg, "pg-global")
	o, _ := targetByName(cfg, "pg-override")
	if g.SSLRootCertFile != "/etc/ssl/global-ca.pem" {
		t.Errorf("global target CA = %q, want the default", g.SSLRootCertFile)
	}
	if o.SSLRootCertFile != "/etc/ssl/special-ca.pem" {
		t.Errorf("override target CA = %q, want its own", o.SSLRootCertFile)
	}
	for _, tgt := range cfg.Targets {
		if tgt.SSLMode != "verify-full" {
			t.Errorf("%s: sslmode = %q, want verify-full (never weakened)", tgt.Name, tgt.SSLMode)
		}
	}
}

// TC-CCF-07: credential reference mapping and advanced-auth passthrough.
func TestCustomerFacadeCredentialMapping(t *testing.T) {
	body := `
defaults:
  ca_file: /ca.pem
export_directory: /srv/exports
databases:
  - name: default-cred
    engine: postgresql
    host: h
    database: d
    username: ro
  - name: named-cred
    engine: postgresql
    host: h
    database: d
    username: ro
    credential: shared-ro
  - name: env-cred
    engine: postgresql
    host: h
    database: d
    username: ro
    password_env: ENV_PW
`
	cfg, err := Load(writeFacade(t, body))
	if err != nil {
		t.Fatalf("Load facade: %v", err)
	}
	dflt, _ := targetByName(cfg, "default-cred")
	if want := filepath.Join(CredentialMountDir, "default-cred"); dflt.PasswordFile != want {
		t.Errorf("default credential password_file = %q, want %q", dflt.PasswordFile, want)
	}
	named, _ := targetByName(cfg, "named-cred")
	if want := filepath.Join(CredentialMountDir, "shared-ro"); named.PasswordFile != want {
		t.Errorf("named credential password_file = %q, want %q", named.PasswordFile, want)
	}
	env, _ := targetByName(cfg, "env-cred")
	if env.PasswordFile != "" {
		t.Errorf("advanced auth target password_file = %q, want empty", env.PasswordFile)
	}
	if env.PasswordEnv != "ENV_PW" {
		t.Errorf("advanced auth password_env = %q, want ENV_PW", env.PasswordEnv)
	}
}

// TC-CCF-08: config.yaml and signals.yaml in the same directory is a
// deterministic fail-loud; signals.yaml alone loads the advanced path.
func TestCustomerFacadeConfigCollision(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, CustomerConfigBasename), []byte("export_directory: /x\ndatabases: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, AdvancedConfigBasename), []byte("env: dev\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	_, err := Load("")
	if err == nil || !strings.Contains(err.Error(), "ambiguous configuration") {
		t.Fatalf("both files present must be a fail-loud ambiguity, got: %v", err)
	}

	// INV-CCF-05: with only signals.yaml present, discovery resolves it and its
	// (advanced) content is NOT treated as the facade.
	if err := os.Remove(filepath.Join(dir, CustomerConfigBasename)); err != nil {
		t.Fatal(err)
	}
	resolved, rerr := resolveConfigPath("")
	if rerr != nil {
		t.Fatalf("resolveConfigPath: %v", rerr)
	}
	if filepath.Base(resolved) != AdvancedConfigBasename {
		t.Errorf("signals.yaml alone must be resolved, got %q", resolved)
	}
	data, _ := os.ReadFile(resolved)
	if isFacadeContent(data) {
		t.Errorf("advanced signals.yaml content must not be detected as the facade")
	}
}

// Advanced-schema content in a file named config.yaml must still load as the
// advanced path (format is decided by content, not file name) — this is the
// regression the full suite caught (doctor/guidedconnect write advanced
// config.yaml fixtures).
func TestCustomerFacadeAdvancedContentNotMisrouted(t *testing.T) {
	advanced := "env: dev\ntargets:\n  - name: t1\n    host: h\n    dbname: d\n    user: u\n    sslrootcert_file: /ca.pem\n    sslmode: verify-full\n"
	if isFacadeContent([]byte(advanced)) {
		t.Fatal("advanced content (targets:) must not be detected as the facade")
	}
	cfg, err := Load(writeNamed(t, "config.yaml", advanced))
	if err != nil {
		t.Fatalf("advanced content in a config.yaml-named file must load: %v", err)
	}
	if len(cfg.Targets) != 1 || cfg.Targets[0].Name != "t1" {
		t.Errorf("advanced parse wrong: %+v", cfg.Targets)
	}
}

func writeNamed(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return p
}

// TC-CCF-07b / INV-CCF-02: an inline password is not a facade field — the
// customer YAML can never carry a secret value.
func TestCustomerFacadeRejectsInlinePassword(t *testing.T) {
	body := `
export_directory: /srv/exports
databases:
  - name: pg
    engine: postgresql
    host: h
    database: d
    username: ro
    password: hunter2
`
	if _, err := Load(writeFacade(t, body)); err == nil {
		t.Fatal("an inline 'password' must be rejected — the facade carries no secret value")
	}
}

// TC-CCF-09: no customer field names a container internal (rejected as unknown).
func TestCustomerFacadeRejectsInternalKnob(t *testing.T) {
	for _, knob := range []string{"uid: 42", "gid: 43", "runAsUser: 123", "share_gid: 42", "data_dir: /data", "listen_addr: 0.0.0.0:8081", "database:\n  path: /data/x.db"} {
		body := "export_directory: /srv/exports\n" + knob + "\ndatabases:\n  - name: pg\n    engine: postgresql\n    host: h\n    database: d\n    username: ro\n"
		if _, err := Load(writeFacade(t, body)); err == nil {
			t.Errorf("internal knob %q must be rejected as an unknown facade field", knob)
		}
	}
}

// TC-CCF-10: the facade never writes a generated signals.yaml / resolved-config.
func TestCustomerFacadeNoGeneratedFile(t *testing.T) {
	p := writeFacade(t, kentFacade)
	if _, err := Load(p); err != nil {
		t.Fatalf("Load facade: %v", err)
	}
	gen := filepath.Join(filepath.Dir(p), AdvancedConfigBasename)
	if _, err := os.Stat(gen); err == nil {
		t.Errorf("facade must not write a generated %s", AdvancedConfigBasename)
	}
}

// TC-CCF-06b (CCF-R008, INV-CCF-04; Elevarq/Signals#1018): a config.yaml with
// NO ca_file anywhere loads with every target at sslmode=verify-full and an
// empty SSLRootCertFile (= host system trust store), and validation — strict,
// prod TLS, and the effective-config gate under env=prod — ACCEPTS it. The
// prod weak-sslmode rejection is regression-guarded alongside (also covered by
// TestValidateProdTLSRejectsWeakSSLMode / ...RejectsRequireAcrossEngines in
// tests/).
func TestCustomerFacadeSystemTrustFallback(t *testing.T) {
	body := `
export_directory: /srv/exports
databases:
  - name: pg-main
    engine: postgresql
    host: pg.internal
    database: appdb
    username: ro
  - name: mysql-a
    engine: mysql
    host: my.internal
    username: ro
  - name: ch-a
    engine: clickhouse
    host: ch.internal
    username: ro
`
	cfg, err := Load(writeFacade(t, body))
	if err != nil {
		t.Fatalf("Load facade with no ca_file must succeed (system trust), got: %v", err)
	}
	if len(cfg.Targets) != 3 {
		t.Fatalf("want 3 targets, got %d", len(cfg.Targets))
	}
	for _, tgt := range cfg.Targets {
		if tgt.SSLMode != "verify-full" {
			t.Errorf("%s: sslmode = %q, want verify-full (never weakened)", tgt.Name, tgt.SSLMode)
		}
		if tgt.SSLRootCertFile != "" {
			t.Errorf("%s: SSLRootCertFile = %q, want empty (= system trust store)", tgt.Name, tgt.SSLRootCertFile)
		}
	}

	if _, err := ValidateStrict(cfg); err != nil {
		t.Fatalf("ValidateStrict must accept the no-CA facade: %v", err)
	}
	cfg.Env = "prod"
	if err := ValidateProdTLS(cfg); err != nil {
		t.Fatalf("ValidateProdTLS must accept verify-full with system trust in prod: %v", err)
	}
	if _, err := ValidateEffective("prod", cfg); err != nil {
		t.Fatalf("ValidateEffective(prod) must accept the no-CA facade: %v", err)
	}

	// Regression guard: allowing system trust must NOT have loosened the prod
	// strong-TLS floor — a weak sslmode is still rejected in prod, even with
	// the non-prod insecure override requested.
	for _, weak := range []string{"disable", "allow", "prefer", "require"} {
		weakCfg := DefaultConfig()
		weakCfg.Env = "prod"
		weakCfg.AllowInsecurePgTLS = true
		weakCfg.Targets = []TargetConfig{{
			Name: "w", Host: "db", Port: 5432, DBName: "app", User: "u",
			SSLMode: weak, Enabled: true,
		}}
		if err := ValidateProdTLS(weakCfg); err == nil {
			t.Errorf("prod accepted sslmode=%q — the weak-mode rejection must still fire", weak)
		}
	}
}

func TestCustomerEndpointScalars(t *testing.T) {
	for _, field := range []string{"port: 65535.5", "port: 5432.9", "port: -0.9", "port: 0.0", "port: 5432e0", "port: null", "port: DONTLEAK", "tls: off", "tls: no", "tls: null", "tls: DONTLEAK"} {
		body := strings.Replace(mixedTLSFacade, "tls: false", field, 1)
		key, _, _ := strings.Cut(field, ":")
		_, err := Load(writeFacade(t, body))
		if err == nil || !strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "DONTLEAK") {
			t.Errorf("expected a safe %s error for %s, got %v", key, field, err)
		}
	}
	for field, port := range map[string]int{"": 5432, "port: 0": 5432, "port: 1": 1, "port: 65535": 65535, "port: 5433": 5433} {
		body := strings.Replace(mixedTLSFacade, "tls: false", field, 1)
		cfg, err := Load(writeFacade(t, body))
		if err != nil || len(cfg.Targets) != 3 || cfg.Targets[0].Port != port || cfg.Targets[0].SSLMode != "verify-full" {
			t.Errorf("wrong endpoint for %q, err=%v", field, err)
		}
	}
}
