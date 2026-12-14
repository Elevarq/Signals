package collector

import (
	"crypto/x509"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/elevarq/signals/internal/config"
)

// CCF-R008 / TC-CCF-06b (customer-config-facade.md, Elevarq/Signals#1018):
// PostgreSQL system-trust fallback. With sslmode=verify-full and NO
// sslrootcert_file, the pgx connect path must verify the full chain against
// the host SYSTEM trust store plus the hostname — explicitly, via
// sslrootcert=system (pgconn loads x509.SystemCertPool and keeps verify-full),
// so it can never silently depend on a stray ~/.postgresql/root.crt and never
// relies on libpq's fail-if-absent root.crt fallback. Explicit-CA behavior is
// byte-identical (private CA pinned, exactly that CA in the pool).
//
// HOME is pinned to an empty temp dir so pgconn's ~/.postgresql defaults
// cannot leak into the assertions on a developer machine.

// testCAPEM returns a path to a PEM file holding one self-signed CA, plus the
// pool containing exactly that CA (for byte-identical explicit-CA assertions).
// CA generation reuses genCertKeyPEM (credprovider_mtls_test.go) — hermetic,
// never operator key material.
func testCAPEM(t *testing.T) (string, *x509.CertPool) {
	t.Helper()
	pemBytes, _ := genCertKeyPEM(t, time.Now().Add(24*time.Hour))
	p := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(p, pemBytes, 0o600); err != nil {
		t.Fatalf("write ca: %v", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pemBytes) {
		t.Fatal("test CA did not parse")
	}
	return p, pool
}

func TestBuildConnConfig_SystemTrustVerifyFull(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	sys, err := x509.SystemCertPool()
	if err != nil {
		t.Fatalf("system cert pool unavailable on this platform: %v", err)
	}

	tgt := config.TargetConfig{
		Name: "t", Host: "db.example.com", Port: 5432, DBName: "app",
		User: "signals", SSLMode: "verify-full",
	}
	cfg, err := BuildConnConfig(tgt)
	if err != nil {
		t.Fatalf("verify-full with no CA (system trust) must not error: %v", err)
	}
	if cfg.TLSConfig == nil {
		t.Fatal("verify-full must produce a TLS config, never plaintext")
	}
	if cfg.TLSConfig.InsecureSkipVerify {
		t.Error("system-trust verify-full must NOT set InsecureSkipVerify")
	}
	if cfg.TLSConfig.ServerName != "db.example.com" {
		t.Errorf("system-trust verify-full must set ServerName for hostname verification, got %q", cfg.TLSConfig.ServerName)
	}
	if cfg.TLSConfig.RootCAs == nil || !cfg.TLSConfig.RootCAs.Equal(sys) {
		t.Error("system-trust verify-full must root in x509.SystemCertPool (explicit, not an implicit nil)")
	}
}

func TestBuildConnConfig_ExplicitCAUnchanged(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	caPath, caPool := testCAPEM(t)

	tgt := config.TargetConfig{
		Name: "t", Host: "db.example.com", Port: 5432, DBName: "app",
		User: "signals", SSLMode: "verify-full", SSLRootCertFile: caPath,
	}
	cfg, err := BuildConnConfig(tgt)
	if err != nil {
		t.Fatalf("explicit CA: %v", err)
	}
	if cfg.TLSConfig == nil || cfg.TLSConfig.InsecureSkipVerify {
		t.Fatal("explicit-CA verify-full must fully verify")
	}
	if cfg.TLSConfig.ServerName != "db.example.com" {
		t.Errorf("ServerName = %q, want the host", cfg.TLSConfig.ServerName)
	}
	if cfg.TLSConfig.RootCAs == nil || !cfg.TLSConfig.RootCAs.Equal(caPool) {
		t.Error("explicit-CA pool must contain exactly the configured CA (byte-identical behavior)")
	}
}

func TestBuildConnConfig_SystemTrustVerifyCA(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	tgt := config.TargetConfig{
		Name: "t", Host: "db.example.com", Port: 5432, DBName: "app",
		User: "signals", SSLMode: "verify-ca",
	}
	cfg, err := BuildConnConfig(tgt)
	if err != nil {
		t.Fatalf("verify-ca with no CA (system trust) must not error: %v", err)
	}
	if cfg.TLSConfig == nil {
		t.Fatal("verify-ca must produce a TLS config, never plaintext")
	}
	// pgconn's verify-ca: the chain is checked in VerifyPeerCertificate (roots
	// nil -> system pool), hostname deliberately not constrained — unchanged
	// verify-ca semantics with a system root source.
	if !cfg.TLSConfig.InsecureSkipVerify || cfg.TLSConfig.VerifyPeerCertificate == nil {
		t.Error("system-trust verify-ca must keep pgconn's custom chain verification")
	}
	if cfg.TLSConfig.RootCAs != nil {
		t.Error("system-trust verify-ca must not pin a CA pool (nil roots = system store)")
	}
}

func TestBuildSafeDSN_SystemTrust(t *testing.T) {
	// verify-full with no CA: the diagnostic DSN carries sslrootcert=system so
	// doctor/conntest verify against the same system roots as the collector.
	tgt := config.TargetConfig{
		Name: "t", Host: "db.example.com", Port: 5432, DBName: "app",
		User: "signals", SSLMode: "verify-full",
	}
	dsn, err := BuildSafeDSN(tgt)
	if err != nil {
		t.Fatalf("BuildSafeDSN: %v", err)
	}
	if !strings.Contains(dsn, "sslrootcert='system'") {
		t.Errorf("system-trust verify-full DSN must set sslrootcert='system', got %q", dsn)
	}

	// Explicit CA (non-mTLS): #1005 (owner-authorized for Beta5) — the
	// diagnostic DSN pins the configured CA for EVERY auth method, matching
	// the collector path. Before the fix this case omitted sslrootcert, so
	// doctor/conntest false-failed healthy private-CA targets while a MITM
	// holding a publicly-trusted cert would have PASSED the diagnostic.
	tgt.SSLRootCertFile = "/etc/signals/ca.pem"
	dsn, err = BuildSafeDSN(tgt)
	if err != nil {
		t.Fatalf("BuildSafeDSN explicit CA: %v", err)
	}
	if !strings.Contains(dsn, "sslrootcert='/etc/signals/ca.pem'") {
		t.Errorf("#1005: explicit-CA non-mTLS DSN must pin the configured CA, got %q", dsn)
	}
	if strings.Contains(dsn, "sslrootcert='system'") {
		t.Errorf("#1005: the explicit CA must win over the system-trust fallback, got %q", dsn)
	}

	// verify-ca with no CA: no sslrootcert key (pgx verifies the chain against
	// the system roots; `system` would force verify-full and change semantics).
	tgt.SSLRootCertFile = ""
	tgt.SSLMode = "verify-ca"
	dsn, err = BuildSafeDSN(tgt)
	if err != nil {
		t.Fatalf("BuildSafeDSN verify-ca: %v", err)
	}
	if strings.Contains(dsn, "sslrootcert") {
		t.Errorf("verify-ca no-CA DSN must not set sslrootcert, got %q", dsn)
	}
}
