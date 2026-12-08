// Copyright (c) 2026 Scantr LLC. All rights reserved.
// Elevarq is a trade name of Scantr LLC.
// This file is part of Elevarq Signals. Use is governed by the
// commercial license at LICENSE in the repository root.

package export

import (
	"crypto/ed25519"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

// Export-signing key resolution guards (#864, SAR-R005/R006).

// AC-SAR-07 (normal): a persisted key yields a stable public_key across
// independent signer resolutions (simulating process restarts).
func TestSignKey_StableAcrossRestarts(t *testing.T) {
	dir := t.TempDir()

	s1, err := resolveSigner(dir)
	if err != nil {
		t.Fatalf("first resolveSigner: %v", err)
	}
	s2, err := resolveSigner(dir)
	if err != nil {
		t.Fatalf("second resolveSigner: %v", err)
	}
	if s1.publicHex() != s2.publicHex() {
		t.Errorf("public key not stable across resolutions: %s vs %s", s1.publicHex(), s2.publicHex())
	}
}

// AC-SAR-08 (boundary): the persisted key file is created at mode 0600.
func TestSignKey_PersistedFileIs0600(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("running as root defeats file permission checks")
	}
	dir := t.TempDir()
	if _, err := resolveSigner(dir); err != nil {
		t.Fatalf("resolveSigner: %v", err)
	}
	info, err := os.Stat(filepath.Join(dir, signingKeyFileName))
	if err != nil {
		t.Fatalf("stat key file: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("key file mode = %o, want 0600", got)
	}
}

// AC-SAR-09 (failure): SIGNALS_EXPORT_SIGNING_KEY pointing at a malformed
// file fails loud — no silent ephemeral fallback.
func TestSignKey_ConfiguredUnreadableFailsLoud(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.key")
	if err := os.WriteFile(bad, []byte("not-hex-and-too-short"), 0o600); err != nil {
		t.Fatalf("write bad key: %v", err)
	}
	t.Setenv(signingKeyEnv, bad)

	if _, err := resolveSigner(dir); err == nil {
		t.Fatal("malformed configured key must fail loud, got nil error")
	}
}

// AC-SAR-09 (failure): a configured key that does not exist fails loud.
func TestSignKey_ConfiguredMissingFailsLoud(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(signingKeyEnv, filepath.Join(dir, "does-not-exist.key"))
	if _, err := resolveSigner(dir); err == nil {
		t.Fatal("missing configured key must fail loud, got nil error")
	}
}

// A configured, well-formed key is used verbatim (its public key matches the
// seed it was given).
func TestSignKey_ConfiguredKeyUsedVerbatim(t *testing.T) {
	dir := t.TempDir()
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i)
	}
	keyPath := filepath.Join(dir, "configured.key")
	if err := os.WriteFile(keyPath, []byte(hex.EncodeToString(seed)), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
	t.Setenv(signingKeyEnv, keyPath)

	s, err := resolveSigner(dir)
	if err != nil {
		t.Fatalf("resolveSigner: %v", err)
	}
	want := hex.EncodeToString(ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey))
	if s.publicHex() != want {
		t.Errorf("public key = %s, want %s", s.publicHex(), want)
	}
	// The configured key must NOT create the default key file.
	if _, err := os.Stat(filepath.Join(dir, signingKeyFileName)); !os.IsNotExist(err) {
		t.Errorf("configured key must not persist a default key file")
	}
}
