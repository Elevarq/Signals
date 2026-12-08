package main

import (
	"bytes"
	"strings"
	"testing"
)

// OGF-R003/R004 (#870): print-grant emits the exact least-privilege
// PostgreSQL monitoring-role SQL and never a superuser; an unsupported
// engine is a usage error.

// AC-OGF-04 (normal): grant SQL is least-privilege, no superuser.
func TestPrintGrant_PostgresLeastPrivNoSuperuser(t *testing.T) {
	cmd := printGrantCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("print-grant: %v", err)
	}
	got := out.String()
	for _, want := range []string{"CREATE ROLE signals", "GRANT pg_monitor TO signals"} {
		if !strings.Contains(got, want) {
			t.Errorf("print-grant output missing %q:\n%s", want, got)
		}
	}
	// Never CREATE/ALTER a role WITH SUPERUSER, and never GRANT a superuser
	// role. (A prose comment may mention the word "superuser" to say it is
	// NOT required; the check targets the dangerous SQL forms, not the word.)
	up := strings.ToUpper(got)
	for _, bad := range []string{"WITH SUPERUSER", "SUPERUSER;", "GRANT SUPERUSER"} {
		if strings.Contains(up, bad) {
			t.Errorf("print-grant must never advise a superuser (%q):\n%s", bad, got)
		}
	}
}

// AC-OGF-05 (boundary): a custom role name flows through.
func TestPrintGrant_CustomRoleName(t *testing.T) {
	cmd := printGrantCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"--role", "observer"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("print-grant --role: %v", err)
	}
	got := out.String()
	if !strings.Contains(got, "CREATE ROLE observer") || !strings.Contains(got, "GRANT pg_monitor TO observer") {
		t.Errorf("custom role not applied:\n%s", got)
	}
}

// AC-OGF-06 (invalid): an unsupported engine is a usage error naming the set.
func TestPrintGrant_UnsupportedEngineIsUsageError(t *testing.T) {
	cmd := printGrantCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"--engine", "mysql"})
	err := cmd.Execute()
	if err == nil {
		t.Fatal("print-grant --engine mysql should be a usage error")
	}
	if _, ok := err.(usageError); !ok {
		t.Errorf("want usageError, got %T: %v", err, err)
	}
	if !strings.Contains(err.Error(), "postgresql") {
		t.Errorf("usage error should name the supported engine: %v", err)
	}
}

// "postgres" is accepted as an alias of "postgresql".
func TestPrintGrant_PostgresAliasAccepted(t *testing.T) {
	cmd := printGrantCmd()
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SetArgs([]string{"--engine", "postgres"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("print-grant --engine postgres should succeed: %v", err)
	}
}
