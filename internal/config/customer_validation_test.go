package config

import (
	"fmt"
	"strings"
	"testing"
)

// TC-CCF-12. Include refs that filepath.Join would silently normalize.
func TestCustomerFacadeRawRefs(t *testing.T) {
	for _, ref := range []string{".", "..", "../x", "a/../b", "b/", "./x", "a..b", " x ", `a\b`, "/x"} {
		for _, field := range []string{"name", "credential"} {
			body := "export_directory: /exports\ndatabases:\n  - engine: mysql\n    host: h\n    username: u\n"
			if field == "name" {
				body += fmt.Sprintf("    name: %q\n    credential: explicit\n", ref)
			} else {
				body += fmt.Sprintf("    name: orders\n    credential: %q\n", ref)
			}
			for _, auth := range []string{"", "    password_env: DB_PASS\n"} {
				config := body + auth
				_, loadErr := Load(writeFacade(t, config))
				_, planErr := CustomerInstallPlan([]byte(config))
				for _, err := range []error{loadErr, planErr} {
					if err == nil || !strings.Contains(err.Error(), field) {
						t.Fatalf("%s %q must fail before path normalization, got %v", field, ref, err)
					}
				}
			}
		}
	}
}

func TestCustomerFacadeRejectsAmbiguity(t *testing.T) {
	for _, suffix := range []string{"---\n", "---\ntargets: []\n", "---\nmalformed: [", "targets: []\n", "signals: {}\n"} {
		cfg := kentFacade + suffix
		if _, err := Load(writeFacade(t, cfg)); err == nil {
			t.Errorf("Load accepted %q", suffix)
		}
		if _, err := CustomerInstallPlan([]byte(cfg)); err == nil {
			t.Errorf("plan accepted %q", suffix)
		}
	}
}

func TestCustomerFacadeAdvancedAuthOverridesExplicitRef(t *testing.T) {
	body := kentFacade + "    credential: unused\n    password_env: DB_PASS\n"
	cfg, err := Load(writeFacade(t, body))
	if err != nil {
		t.Fatal(err)
	}
	mysql, ok := targetByName(cfg, "mysql-orders")
	if !ok || mysql.PasswordFile != "" || mysql.PasswordEnv != "DB_PASS" {
		t.Fatal("password_env must win over explicit credential")
	}
	plan, err := CustomerInstallPlan([]byte(body))
	if err != nil || strings.Join(plan.CredentialRefs, " ") != "pg-primary pg-reporting" {
		t.Fatalf("unexpected plan %v, err %v", plan, err)
	}
}

// TC-CIM-11. A later mount with the same target can silently supplant
// private storage in Compose. Exercise both execution paths.
func TestCustomerMountSeparation(t *testing.T) {
	check := func(dest, ca, badField string) {
		t.Helper()
		input := strings.Replace(kentFacade, "/srv/shared/signals", dest, 1)
		input = strings.Replace(input, "/etc/ssl/db-ca.pem", ca, 1)
		_, loadErr := Load(writeFacade(t, input))
		plan, planErr := CustomerInstallPlan([]byte(input))
		for _, err := range []error{loadErr, planErr} {
			if (err == nil) != (badField == "") || err != nil && !strings.Contains(err.Error(), badField) {
				t.Errorf("export=%q ca=%q want failure field %q, got %v", dest, ca, badField, err)
			}
		}
		if badField != "" && plan.ExportDirectory != "" {
			t.Errorf("invalid export=%q ca=%q returned a plan", dest, ca)
		}
	}
	for _, dest := range []string{
		"/data", "/data/exports", "//data//.", "/./data/signals.db",
		"/etc", "/etc/signals", "/etc/signals/exports",
		"/run", "/run/signals", "/run/signals/credentials",
		"/var/run/./signals/credentials/primary", "/run/signals//credentials/primary",
	} {
		check(dest, "/srv/ca/pg.pem", "export_directory")
	}
	for _, ca := range []string{
		"/data/db.pem", "/etc/signals/config.yaml", "/etc/signals/signals.yaml", "/etc",
		"/run/signals", "/var/run/signals/credentials/primary", "/srv/exchange", "/srv/exchange/ca.pem", "/srv",
	} {
		check("/srv/exchange", ca, "ca_file")
	}
	for _, dest := range []string{"/srv/signals/exchange", "/data-warehouse", "/run/signals/credentials-copy", "/etc/signals-other"} {
		check(dest, "/etc/signals/ca/db.pem", "")
	}
}
