package collector

import (
	"testing"
	"time"

	"github.com/elevarq/signals/internal/config"
)

// TC-CCF-11 (c) — MySQL-wire mapping for the explicit TLS opt-out (CCF-R009,
// #1028): sslmode=disable maps to the go-sql-driver key "false" — the driver
// never negotiates TLS with that key — and NOTHING may flip the connection
// back into a TLS mode: no TLSVerify, no TLSRootCAFile, even when the target
// erroneously carries a CA path. The genuinely-plaintext and no-downgrade
// WIRE behavior is proven in internal/mysqlwire
// (TestOpen_TLSFalseNeverNegotiatesTLS, TestOpen_TLSRequiredRefusesPlaintextServer).
func TestSingleStoreConnConfig_DisablePlaintext(t *testing.T) {
	tgt := config.TargetConfig{
		Name: "legacy", Host: "my-old.internal", Port: 3306, User: "u",
		Engine: "mysql", SSLMode: "disable", TLSExplicitlyDisabled: true,
		// Defensive: even if a CA were present on the target, the disable
		// mapping must not carry it into a verifying TLS config.
		SSLRootCertFile: "/etc/ssl/stray-ca.pem",
		Enabled:         true,
	}
	cc := singleStoreConnConfig(tgt, "pw", 2*time.Second)
	if cc.TLS != "false" {
		t.Errorf("TLS key = %q, want \"false\" (never opportunistic/preferred)", cc.TLS)
	}
	if cc.TLSVerify {
		t.Error("TLSVerify must not be set for the explicit opt-out")
	}
	if cc.TLSRootCAFile != "" {
		t.Errorf("TLSRootCAFile = %q, want empty — a CA must not re-enable TLS on a disabled target", cc.TLSRootCAFile)
	}
	if cc.TLSVerifyHostname {
		t.Error("TLSVerifyHostname must not be set for the explicit opt-out")
	}
	// (mysqlwire's resolveTLS passthrough of the "false" key — no registered
	// TLS config — is asserted in internal/mysqlwire's TestOpen_TLSFalseNeverNegotiatesTLS.)
}
