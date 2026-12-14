package config

import (
	"reflect"
	"testing"
)

// Tests for the installer introspection plan (customer-install-mechanism.md,
// CIM; derives from the facade loader so installer + daemon never disagree).

func TestCustomerInstallPlan_DerivesCredsCAsAndExport(t *testing.T) {
	body := `
defaults:
  ca_file: /etc/ssl/global-ca.pem
export_directory: /srv/shared/signals
databases:
  - name: pg-primary
    engine: postgresql
    host: h
    database: d
    username: ro
  - name: pg-reporting
    engine: postgresql
    host: h
    database: d
    username: ro
    credential: shared-ro
  - name: special
    engine: postgresql
    host: h
    database: d
    username: ro
    ca_file: /etc/ssl/special-ca.pem
  - name: vault-target
    engine: postgresql
    host: h
    database: d
    username: ro
    password_env: VAULT_PW
`
	plan, err := CustomerInstallPlan([]byte(body))
	if err != nil {
		t.Fatalf("CustomerInstallPlan: %v", err)
	}
	if plan.ExportDirectory != "/srv/shared/signals" {
		t.Errorf("export dir = %q", plan.ExportDirectory)
	}
	// credential refs: pg-primary (default name), shared-ro (explicit); special
	// defaults to its name "special"; vault-target uses advanced auth -> excluded.
	wantCreds := []string{"pg-primary", "shared-ro", "special"}
	if !reflect.DeepEqual(plan.CredentialRefs, wantCreds) {
		t.Errorf("credential refs = %v, want %v", plan.CredentialRefs, wantCreds)
	}
	// CA files: global default (shared by pg-primary/pg-reporting/vault-target) +
	// the per-target special CA; distinct + sorted.
	wantCAs := []string{"/etc/ssl/global-ca.pem", "/etc/ssl/special-ca.pem"}
	if !reflect.DeepEqual(plan.CAFiles, wantCAs) {
		t.Errorf("ca files = %v, want %v", plan.CAFiles, wantCAs)
	}
	// Advanced-auth target carries no credential ref.
	for _, pt := range plan.Targets {
		if pt.Name == "vault-target" && pt.CredentialRef != "" {
			t.Errorf("advanced-auth target must have no credential ref, got %q", pt.CredentialRef)
		}
		if pt.Name == "special" && pt.CAFile != "/etc/ssl/special-ca.pem" {
			t.Errorf("special target CA = %q, want its override", pt.CAFile)
		}
	}
}

func TestCustomerInstallPlan_PropagatesFacadeError(t *testing.T) {
	// A missing required field must surface the facade's fail-loud error, not a
	// partial plan.
	_, err := CustomerInstallPlan([]byte("export_directory: /x\ndatabases:\n  - name: pg\n    engine: postgresql\n    database: d\n    username: ro\n"))
	if err == nil {
		t.Fatal("missing host must produce a hard error from the plan")
	}
}

// TC-CIM-09 (CIM-R009): unsafe paths are rejected fail-loud — including the
// independent review's Compose service-directive injection string and the
// benign space/colon silent-mis-mount cases.
func TestCustomerInstallPlan_RejectsUnsafePaths(t *testing.T) {
	base := func(exportDir, caFile string) string {
		return "defaults:\n  ca_file: " + caFile + "\nexport_directory: " + exportDir + "\ndatabases:\n  - name: pg\n    engine: postgresql\n    host: h\n    database: d\n    username: ro\n"
	}
	bad := []struct{ name, yaml string }{
		{"newline injection in export_directory",
			base(`"/data/exports\n    user: \"0:0\"\n    privileged: true"`, "/ca.pem")},
		{"space in export_directory", base(`"/srv/a b"`, "/ca.pem")},
		{"colon in export_directory", base(`"/srv/a:b"`, "/ca.pem")},
		{"relative export_directory", base(`"exports"`, "/ca.pem")},
		{"dotdot in export_directory", base(`"/srv/../etc"`, "/ca.pem")},
		{"root as export_directory", base(`"/"`, "/ca.pem")},
		{"newline injection in ca_file",
			base("/srv/exports", `"/ca.pem\n    privileged: true"`)},
		{"colon in ca_file", base("/srv/exports", `"/etc/ssl/a:b.pem"`)},
		{"space in ca_file", base("/srv/exports", `"/etc/ssl/my ca.pem"`)},
	}
	for _, c := range bad {
		if _, err := CustomerInstallPlan([]byte(c.yaml)); err == nil {
			t.Errorf("%s: must be a hard plan error", c.name)
		}
	}
	// Valid conservative paths pass unchanged.
	if _, err := CustomerInstallPlan([]byte(base("/srv/shared/signals", "/etc/ssl/jkl-db-ca.pem"))); err != nil {
		t.Errorf("valid paths must pass: %v", err)
	}
}

// TC-CIM-09 (CIM-R009): unsafe credential references / target names are
// rejected fail-loud naming the target — a space would word-split in shell and
// a separator/traversal shape would escape the credentials volume.
func TestCustomerInstallPlan_RejectsUnsafeRefs(t *testing.T) {
	withRef := func(name, cred string) string {
		c := ""
		if cred != "" {
			c = "    credential: " + cred + "\n"
		}
		return "defaults:\n  ca_file: /ca.pem\nexport_directory: /srv/exports\ndatabases:\n  - name: " + name + "\n    engine: postgresql\n    host: h\n    database: d\n    username: ro\n" + c
	}
	bad := []struct{ name, yaml string }{
		{"space in default ref (target name)", withRef(`"pg primary"`, "")},
		{"space in explicit credential", withRef("pg", `"shared ro"`)},
		{"separator in explicit credential", withRef("pg", `"a/b"`)},
		{"traversal-shaped credential", withRef("pg", `"../../etc/shadow"`)},
	}
	for _, c := range bad {
		if _, err := CustomerInstallPlan([]byte(c.yaml)); err == nil {
			t.Errorf("%s: must be a hard plan error", c.name)
		}
	}
	if _, err := CustomerInstallPlan([]byte(withRef("pg-primary", "shared-ro.v2"))); err != nil {
		t.Errorf("valid refs must pass: %v", err)
	}
}
