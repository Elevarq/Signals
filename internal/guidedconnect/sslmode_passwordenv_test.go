package guidedconnect

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/collector"
	"github.com/elevarq/signals/internal/config"
	"github.com/elevarq/signals/internal/conntest"
)

// Elevarq/Signals#881 — `connect auto` must be usable for a plain self-hosted
// non-TLS + password PostgreSQL: a --sslmode flag (default verify-full) and a
// --password-env flag for non-interactive password auth, without regressing
// the secure verify-full default or the TTY-prompt fallback.

// TestRun_SelfHostedNonTLS_PasswordEnv covers CONNECT-AC009: with
// --sslmode=disable and --password-env against a non-TLS password target, the
// password is read from the env var (no prompt), the diagnostic runs over
// sslmode=disable, and the emitted block echoes sslmode: disable — with no
// credential in the output.
func TestRun_SelfHostedNonTLS_PasswordEnv(t *testing.T) {
	const secret = "s3lf-hosted-pw"
	var cap capture
	// PasswordPrompt is deliberately NOT set: this is the non-interactive path.
	out, err := Run(context.Background(), Options{
		Host:        "db.internal",
		DBName:      "app",
		User:        "signals",
		AuthMethod:  config.AuthMethodPassword,
		SSLMode:     "disable",
		PasswordEnv: "SIGNALS_PGPASSWORD",
		Getenv:      envFunc(map[string]string{"SIGNALS_PGPASSWORD": secret}),
	}, Deps{Diagnose: fakeDiagnoser(&cap, conntest.CategoryOK, "")})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !out.Success {
		t.Fatalf("want success, got: %+v", out)
	}
	// The diagnostic ran over the chosen sslmode.
	if cap.tgt.SSLMode != "disable" {
		t.Fatalf("diagnostic target sslmode = %q, want disable", cap.tgt.SSLMode)
	}
	// The password from the env var reached the resolver — prove it by
	// resolving the captured resolver.
	cred, rerr := cap.res.Resolve(context.Background(), cap.tgt)
	if rerr != nil {
		t.Fatalf("resolve: %v", rerr)
	}
	if cred.Password != secret {
		t.Fatalf("resolver password = %q, want the env-var value", cred.Password)
	}
	// The emitted block echoes the chosen sslmode and leaks no credential.
	if !strings.Contains(out.ConfigBlock, "sslmode: disable") {
		t.Errorf("config block missing sslmode: disable:\n%s", out.ConfigBlock)
	}
	if strings.Contains(out.ConfigBlock, secret) || strings.Contains(out.Message, secret) {
		t.Errorf("credential leaked into output")
	}
}

// TestRun_DefaultSSLModeVerifyFull covers CONNECT-AC010: with neither
// --sslmode nor --password-env set, the diagnostic and emitted block use
// verify-full (no regression from the pre-#881 behaviour).
func TestRun_DefaultSSLModeVerifyFull(t *testing.T) {
	var cap capture
	out, err := Run(context.Background(), Options{
		Host:       "db.internal",
		DBName:     "app",
		User:       "signals",
		AuthMethod: config.AuthMethodPassword,
		Password:   "pw", // supplied directly; no prompt, no env
		Getenv:     envFunc(nil),
	}, Deps{Diagnose: fakeDiagnoser(&cap, conntest.CategoryOK, "")})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cap.tgt.SSLMode != "verify-full" {
		t.Fatalf("default sslmode = %q, want verify-full", cap.tgt.SSLMode)
	}
	if !strings.Contains(out.ConfigBlock, "sslmode: verify-full") {
		t.Errorf("config block missing sslmode: verify-full:\n%s", out.ConfigBlock)
	}
}

// TestRun_PasswordEnvUnsetFallsThrough covers the FC006 boundary: a
// --password-env naming an unset variable (and no prompt) is treated as no
// password source — the operator is guided, not crashed.
func TestRun_PasswordEnvUnsetFallsThrough(t *testing.T) {
	out, err := Run(context.Background(), Options{
		Host:        "db.internal",
		DBName:      "app",
		User:        "signals",
		AuthMethod:  config.AuthMethodPassword,
		PasswordEnv: "NOT_SET_ANYWHERE",
		Getenv:      envFunc(nil),
	}, Deps{Diagnose: func(_ context.Context, _ config.TargetConfig, _ collector.CredentialResolver) conntest.Result {
		t.Fatal("diagnose must not run when no password source is available")
		return conntest.Result{}
	}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Success {
		t.Fatalf("want fixable gap, got success")
	}
	if out.Category != string(conntest.CategoryConfig) {
		t.Fatalf("category = %q, want config (CONNECT-FC006)", out.Category)
	}
}

// TestRun_InvalidSSLMode covers CONNECT-AC011: a bad --sslmode is a usage
// error (exit 2) naming the valid modes; no connection is attempted.
func TestRun_InvalidSSLMode(t *testing.T) {
	_, err := Run(context.Background(), Options{
		Host:    "db.internal",
		DBName:  "app",
		User:    "signals",
		SSLMode: "bogus",
		Getenv:  envFunc(nil),
	}, Deps{Diagnose: func(_ context.Context, _ config.TargetConfig, _ collector.CredentialResolver) conntest.Result {
		t.Fatal("diagnose must not run for an invalid sslmode")
		return conntest.Result{}
	}})
	if err == nil {
		t.Fatal("want a usage error for an invalid sslmode")
	}
	var ue *UsageError
	if !errors.As(err, &ue) {
		t.Fatalf("want *UsageError, got %T: %v", err, err)
	}
	if !strings.Contains(ue.Msg, "verify-full") || !strings.Contains(ue.Msg, "bogus") {
		t.Fatalf("usage error should name the bad value and the valid modes, got: %q", ue.Msg)
	}
}
