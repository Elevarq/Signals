// Package mysqlwire is the shared MySQL-wire connector for Signals: it opens
// a bounded, read-only-by-use connection to a MySQL-protocol server (MySQL or
// SingleStore), reads the identity probe variables, and delegates engine
// classification to internal/engineid.
//
// It is the shared foundation for MySQL (Elevarq/Signals#525) and SingleStore
// (#526): #535 (shared wire) + #548 (connect + identify SingleStore). This
// package never classifies an engine itself (INV-WIRE-03) and never issues a
// write (INV-WIRE-01). PostgreSQL uses the separate pgx path and never reaches
// here.
//
// Specification: specifications/singlestore-wire-connect.md
// (WIRE-R001..R005, INV-WIRE-01..03).
package mysqlwire

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"time"

	"github.com/elevarq/signals/internal/engineid"
	"github.com/go-sql-driver/mysql"
)

const (
	defaultPort           = 3306
	defaultTLS            = "preferred"
	defaultConnectTimeout = 5 * time.Second
	defaultQueryTimeout   = 10 * time.Second
)

// ConnConfig describes a MySQL-wire target. Self-contained for the POC;
// mapping from config.TargetConfig is a later increment.
type ConnConfig struct {
	Host           string
	Port           int
	User           string
	Password       string
	DBName         string
	TLS            string // go-sql-driver key: true/false/skip-verify/preferred
	ConnectTimeout time.Duration
	QueryTimeout   time.Duration
	// TLSRootCAFile, when set, is a PEM CA bundle used to verify the server
	// certificate for the declared sslmode (verify-ca / verify-full). When
	// empty and TLSVerify is false, the TLS key above is used unchanged.
	// TLSVerifyHostname is true only for verify-full (hostname checked);
	// verify-ca verifies the chain but not the hostname (#585, SCH-R001/R002).
	TLSRootCAFile     string
	TLSVerifyHostname bool
	// TLSVerify marks a verify-ca/verify-full request (CCF-R008, #1018): when
	// true and TLSRootCAFile is empty, Open still builds a VERIFYING config —
	// rooted in the host system trust store — instead of passing the
	// opportunistic TLS key through. Explicit-CA behavior is unchanged.
	TLSVerify bool
}

// ScalarQuery runs a query that yields a single string cell. It is the seam
// that makes Identify unit-testable without a live server.
type ScalarQuery func(ctx context.Context, query string) (string, error)

// driverConfig builds a go-sql-driver *mysql.Config from ConnConfig, applying
// the defaults and the injection-safe InterpolateParams=false (WIRE-R002).
func (c ConnConfig) driverConfig() *mysql.Config {
	port := c.Port
	if port == 0 {
		port = defaultPort // WIRE-R001
	}
	tlsKey := c.TLS
	if tlsKey == "" {
		tlsKey = defaultTLS // WIRE-R005
	}
	ct := c.ConnectTimeout
	if ct == 0 {
		ct = defaultConnectTimeout
	}
	qt := c.QueryTimeout
	if qt == 0 {
		qt = defaultQueryTimeout
	}

	dc := mysql.NewConfig()
	dc.Net = "tcp"
	dc.Addr = net.JoinHostPort(c.Host, strconv.Itoa(port))
	dc.User = c.User
	dc.Passwd = c.Password
	dc.DBName = c.DBName
	dc.TLSConfig = tlsKey
	dc.Timeout = ct
	dc.ReadTimeout = qt
	dc.InterpolateParams = false // WIRE-R002: no client-side interpolation
	return dc
}

// BuildDSN returns the go-sql-driver DSN for a ConnConfig.
func BuildDSN(c ConnConfig) string {
	return c.driverConfig().FormatDSN()
}

// Redacted returns a DSN with the password blanked — the only DSN form
// intended for logging (INV-WIRE-02).
func Redacted(c ConnConfig) string {
	dc := c.driverConfig()
	dc.Passwd = ""
	return dc.FormatDSN()
}

// Open dials the server with a small bounded pool and verifies reachability
// with a ping inside ConnectTimeout. On any failure it returns an error and
// no usable handle (the caller records a collection failure; nothing is
// mislabeled).
func Open(ctx context.Context, c ConnConfig) (*sql.DB, error) {
	// SCH-R003: resolve TLS BEFORE dialing. When a CA is configured for a
	// verified mode, this registers a verifying tls.Config and rewrites the
	// driver TLS key to it; a bad/unreadable CA fails closed here — no handle,
	// never a plaintext fallback.
	key, err := c.resolveTLS()
	if err != nil {
		return nil, fmt.Errorf("tls: %w", err)
	}
	c.TLS = key

	db, err := OpenDSN(BuildDSN(c))
	if err != nil {
		return nil, err
	}
	ct := c.ConnectTimeout
	if ct == 0 {
		ct = defaultConnectTimeout
	}
	pingCtx, cancel := context.WithTimeout(ctx, ct)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// OpenDSN opens a bounded pool for an already-formed DSN (used by the
// integration test and by Open).
func OpenDSN(dsn string) (*sql.DB, error) {
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(2)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(5 * time.Minute)
	return db, nil
}

// NewScalar adapts a *sql.DB into a ScalarQuery that reads a single string.
func NewScalar(db *sql.DB) ScalarQuery {
	return func(ctx context.Context, query string) (string, error) {
		var s string
		if err := db.QueryRowContext(ctx, query).Scan(&s); err != nil {
			return "", err
		}
		return s, nil
	}
}

// Identify reads the three identity probe variables over the MySQL wire and
// resolves the engine via engineid.Resolve. A failed @@memsql_version read is
// tolerated and treated as absent (WIRE-R003) — only SingleStore exposes that
// variable, so every other server rejects it. Only SELECTs are issued
// (WIRE-R004, INV-WIRE-01); classification is delegated (INV-WIRE-03).
func Identify(ctx context.Context, q ScalarQuery) (engine string, version string, err error) {
	var probe engineid.Probe
	// Tolerated: non-SingleStore servers reject this unknown variable.
	if v, e := q(ctx, "SELECT @@memsql_version"); e == nil {
		probe.MemsqlVersion = v
	}
	if v, e := q(ctx, "SELECT @@version_comment"); e == nil {
		probe.VersionComment = v
	}
	if v, e := q(ctx, "SELECT VERSION()"); e == nil {
		probe.Version = v
	}
	return engineid.Resolve(probe)
}

// BuildTLSConfig loads a PEM CA bundle into a RootCAs pool and returns a
// *tls.Config for a SingleStore (MySQL-wire) connection (#585, SCH-R001/R002).
//
//   - verifyHostname == true  (verify-full): ServerName is set and the standard
//     verification checks both the certificate chain and the hostname.
//   - verifyHostname == false (verify-ca):   the chain is verified against the
//     CA but the hostname is NOT checked. Go has no built-in "chain without
//     hostname" mode, so this disables default verification and performs the
//     chain check in VerifyPeerCertificate instead — a verification that is
//     stricter-by-construction than the default for the hostname dimension
//     only.
//
// It fails closed (returns an error, never a permissive config) when a
// CONFIGURED CA file is unreadable or carries no parseable certificate
// (SCH-R003). An EMPTY caFile means the host SYSTEM TRUST STORE (CCF-R008,
// customer-config-facade.md, Elevarq/Signals#1018): the pool stays nil, which
// Go's crypto/tls (default verification) and crypto/x509 (the verify-ca chain
// check) both resolve to the system root pool — the verify semantics are
// otherwise identical to the explicit-CA path.
func BuildTLSConfig(caFile, serverName string, verifyHostname bool) (*tls.Config, error) {
	var pool *x509.CertPool // nil = host system trust store (CCF-R008)
	if caFile != "" {
		pemBytes, err := os.ReadFile(caFile)
		if err != nil {
			return nil, fmt.Errorf("read CA file %q: %w", caFile, err)
		}
		pool = x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pemBytes) {
			return nil, fmt.Errorf("CA file %q contains no parseable certificate", caFile)
		}
	}
	cfg := &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	if verifyHostname {
		cfg.ServerName = serverName
		return cfg, nil
	}
	// verify-ca: verify the chain against the configured CA, skip ONLY the
	// hostname check. InsecureSkipVerify disables the default verification so
	// our VerifyPeerCertificate can run the chain check without a DNS-name
	// constraint; the connection is NOT unverified.
	cfg.InsecureSkipVerify = true // nosemgrep -- chain is verified in VerifyPeerCertificate below (verify-ca semantics, never unverified)
	cfg.VerifyPeerCertificate = func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
		certs := make([]*x509.Certificate, 0, len(rawCerts))
		for _, raw := range rawCerts {
			crt, perr := x509.ParseCertificate(raw)
			if perr != nil {
				return perr
			}
			certs = append(certs, crt)
		}
		if len(certs) == 0 {
			return errors.New("no peer certificate presented")
		}
		inter := x509.NewCertPool()
		for _, crt := range certs[1:] {
			inter.AddCert(crt)
		}
		_, verr := certs[0].Verify(x509.VerifyOptions{Roots: pool, Intermediates: inter})
		return verr
	}
	return cfg, nil
}

// resolveTLS returns the effective go-sql-driver TLS key. When a CA file is
// configured — or a verify mode is requested with no CA file (TLSVerify,
// CCF-R008 system trust) — it builds + registers a verifying tls.Config
// (SCH-R001/R002) and returns its registered name; otherwise the base key is
// returned unchanged. It fails closed on bad configured CA material (SCH-R003).
func (c ConnConfig) resolveTLS() (string, error) {
	if c.TLSRootCAFile == "" && !c.TLSVerify {
		return c.TLS, nil
	}
	cfg, err := BuildTLSConfig(c.TLSRootCAFile, c.Host, c.TLSVerifyHostname)
	if err != nil {
		return "", err
	}
	name := tlsConfigName(c)
	if err := mysql.RegisterTLSConfig(name, cfg); err != nil {
		return "", fmt.Errorf("register tls config: %w", err)
	}
	return name, nil
}

// tlsConfigName derives a deterministic, collision-resistant registration name
// from the CA path + host + verification mode, so repeated opens for the same
// target reuse (overwrite) the same registered config rather than leaking
// entries.
func tlsConfigName(c ConnConfig) string {
	h := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%d|%v", c.TLSRootCAFile, c.Host, c.Port, c.TLSVerifyHostname)))
	return "signals-ss-" + hex.EncodeToString(h[:8])
}
