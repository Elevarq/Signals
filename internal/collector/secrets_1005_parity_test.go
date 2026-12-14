package collector

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/elevarq/signals/internal/config"
)

// #1005 (owner-authorized for Beta5): diagnostics (doctor/conntest) must use
// the SAME effective connection security as the collector — explicit CA,
// system trust, and explicitly authorized plaintext alike. These tests parse
// the diagnostic DSN with the real pgx parser and assert the resolved TLS
// posture per mode, so the inconsistency (not just a doctor symptom) is
// regression-guarded at the layer that caused it.

func writeTestCA(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("gen key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "signals-1005-test-ca"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create ca: %v", err)
	}
	p := filepath.Join(t.TempDir(), "ca.pem")
	f, err := os.Create(p)
	if err != nil {
		t.Fatalf("create ca file: %v", err)
	}
	defer f.Close()
	if err := pem.Encode(f, &pem.Block{Type: "CERTIFICATE", Bytes: der}); err != nil {
		t.Fatalf("pem encode: %v", err)
	}
	return p
}

func TestBuildSafeDSN_DiagnosticMatchesCollectorTLS(t *testing.T) {
	caFile := writeTestCA(t)

	base := config.TargetConfig{
		Name: "t", Host: "db.example.com", Port: 5432, DBName: "app",
		User: "signals", Enabled: true,
	}

	t.Run("explicit CA (password auth) pins the configured CA", func(t *testing.T) {
		tgt := base
		tgt.SSLMode = "verify-full"
		tgt.SSLRootCertFile = caFile
		dsn, err := BuildSafeDSN(tgt)
		if err != nil {
			t.Fatalf("BuildSafeDSN: %v", err)
		}
		pc, err := pgx.ParseConfig(dsn)
		if err != nil {
			t.Fatalf("pgx.ParseConfig(%q): %v", dsn, err)
		}
		if pc.TLSConfig == nil {
			t.Fatal("#1005: explicit-CA diagnostic must carry a TLS config")
		}
		if pc.TLSConfig.RootCAs == nil {
			t.Fatal("#1005: explicit-CA diagnostic must pin the configured CA pool, got nil RootCAs (pre-fix behavior: home/system roots)")
		}
		if pc.TLSConfig.InsecureSkipVerify {
			// pgconn implements verify-full via ServerName; what must never
			// happen is a skip-verify diagnostic. (verify-full keeps standard
			// verification: ServerName set, no custom verifier.)
			if pc.TLSConfig.VerifyPeerCertificate == nil {
				t.Fatal("#1005: diagnostic TLS must verify the chain")
			}
		}
	})

	t.Run("no CA (verify-full) uses system trust deterministically", func(t *testing.T) {
		tgt := base
		tgt.SSLMode = "verify-full"
		dsn, err := BuildSafeDSN(tgt)
		if err != nil {
			t.Fatalf("BuildSafeDSN: %v", err)
		}
		pc, err := pgx.ParseConfig(dsn)
		if err != nil {
			t.Fatalf("pgx.ParseConfig(%q): %v", dsn, err)
		}
		if pc.TLSConfig == nil {
			t.Fatal("CCF-R008: system-trust diagnostic must carry a TLS config")
		}
		if pc.TLSConfig.InsecureSkipVerify && pc.TLSConfig.VerifyPeerCertificate == nil {
			t.Fatal("CCF-R008: system-trust diagnostic must verify the chain")
		}
	})

	t.Run("explicitly authorized plaintext stays plaintext", func(t *testing.T) {
		tgt := base
		tgt.SSLMode = "disable"
		tgt.TLSExplicitlyDisabled = true
		dsn, err := BuildSafeDSN(tgt)
		if err != nil {
			t.Fatalf("BuildSafeDSN: %v", err)
		}
		pc, err := pgx.ParseConfig(dsn)
		if err != nil {
			t.Fatalf("pgx.ParseConfig(%q): %v", dsn, err)
		}
		if pc.TLSConfig != nil {
			t.Fatal("CCF-R009: an explicitly opted-out diagnostic must be plaintext (nil TLSConfig)")
		}
		if len(pc.Fallbacks) != 0 {
			t.Fatalf("CCF-R009: plaintext diagnostic must not carry fallbacks, got %d", len(pc.Fallbacks))
		}
	})

	t.Run("genuine certificate failures remain visible", func(t *testing.T) {
		// The fix aligns the ROOTS, not the verdicts: a diagnostic DSN with a
		// nonexistent CA file must fail at parse time (fail loud), never
		// silently fall back to other roots.
		tgt := base
		tgt.SSLMode = "verify-full"
		tgt.SSLRootCertFile = filepath.Join(t.TempDir(), "missing-ca.pem")
		dsn, err := BuildSafeDSN(tgt)
		if err != nil {
			t.Fatalf("BuildSafeDSN: %v", err)
		}
		if _, err := pgx.ParseConfig(dsn); err == nil {
			t.Fatal("#1005: a missing pinned CA must fail loud at parse time, not fall back")
		}
	})
}
