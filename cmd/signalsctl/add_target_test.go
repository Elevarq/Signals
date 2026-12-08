package main

import (
	"strings"
	"testing"
)

// OGF-R001 (#870): add-target parses a DSN, inferring the engine and
// defaulting a missing port to 5432; a non-PostgreSQL scheme is a usage error.

// AC-OGF-01 (normal): URL DSN with no port -> engine PostgreSQL, port 5432.
func TestAddTarget_URLDSNInfersEngineAndDefaultPort(t *testing.T) {
	opts, err := dsnToConnectOptions("postgres://mon@db.example.com/appdb?sslmode=require")
	if err != nil {
		t.Fatalf("parse URL DSN: %v", err)
	}
	if opts.Host != "db.example.com" {
		t.Errorf("host = %q, want db.example.com", opts.Host)
	}
	if opts.Port != 5432 {
		t.Errorf("port = %d, want 5432 (default inferred)", opts.Port)
	}
	if opts.DBName != "appdb" {
		t.Errorf("dbname = %q, want appdb", opts.DBName)
	}
	if opts.User != "mon" {
		t.Errorf("user = %q, want mon", opts.User)
	}
}

// URL DSN with an explicit port keeps it.
func TestAddTarget_URLDSNExplicitPort(t *testing.T) {
	opts, err := dsnToConnectOptions("postgresql://mon@db:6432/appdb")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if opts.Port != 6432 {
		t.Errorf("port = %d, want 6432", opts.Port)
	}
}

// AC-OGF-02 (normal): keyword DSN parsed; missing port defaults to 5432.
func TestAddTarget_KeywordDSNParsed(t *testing.T) {
	opts, err := dsnToConnectOptions("host=db dbname=app user=mon sslmode=disable")
	if err != nil {
		t.Fatalf("parse keyword DSN: %v", err)
	}
	if opts.Host != "db" || opts.DBName != "app" || opts.User != "mon" {
		t.Errorf("fields mis-parsed: %+v", opts)
	}
	if opts.Port != 5432 {
		t.Errorf("port = %d, want 5432", opts.Port)
	}
}

// AC-OGF-03 (invalid): a non-PostgreSQL scheme is a usage error naming the
// supported engine; no connection is attempted (pure parse).
func TestAddTarget_NonPostgresSchemeIsUsageError(t *testing.T) {
	_, err := dsnToConnectOptions("mysql://mon@db:3306/app")
	if err == nil {
		t.Fatal("non-postgres scheme should fail")
	}
	if !strings.Contains(err.Error(), "PostgreSQL") || !strings.Contains(err.Error(), "mysql") {
		t.Errorf("error should name the bad engine and the supported one: %v", err)
	}
}

// An empty DSN is a usage error.
func TestAddTarget_EmptyDSNIsError(t *testing.T) {
	if _, err := dsnToConnectOptions("   "); err == nil {
		t.Fatal("empty DSN should fail")
	}
}
