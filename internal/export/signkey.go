// Copyright (c) 2026 Scantr LLC. All rights reserved.
// Elevarq is a trade name of Scantr LLC.
// This file is part of Elevarq Signals. Use is governed by the
// commercial license at LICENSE in the repository root.

// Export signing key resolution (#864, SAR-R005/R006). Resolves the
// Ed25519 key used to sign export manifests, pure-Go (crypto/ed25519),
// so exports are tamper-evident and their origin authenticatable without
// any external signing tool or cgo dependency.
package export

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// signingKeyFileName is the default key filename, persisted beside the
// SQLite database when no SIGNALS_EXPORT_SIGNING_KEY is configured.
const signingKeyFileName = "export-signing.key"

// signingKeyEnv names the optional operator override: a path to a file
// holding a 32-byte Ed25519 seed as 64 hex characters.
const signingKeyEnv = "SIGNALS_EXPORT_SIGNING_KEY"

// signer holds the resolved Ed25519 private key used to sign export
// manifests. It is resolved lazily and once (SAR-R005): a configured or
// persisted key yields a stable public_key across restarts; absent both,
// a key is generated and persisted so it is stable thereafter.
type signer struct {
	priv ed25519.PrivateKey
}

// sign returns the detached Ed25519 signature over msg.
func (s *signer) sign(msg []byte) []byte { return ed25519.Sign(s.priv, msg) }

// publicHex returns the lowercase-hex Ed25519 public key.
func (s *signer) publicHex() string {
	return hex.EncodeToString(s.priv.Public().(ed25519.PublicKey))
}

// resolveSigner resolves the export signing key (SAR-R005):
//
//  1. SIGNALS_EXPORT_SIGNING_KEY — a path to a 64-hex-char seed. When set
//     it MUST be readable and well-formed; a malformed/unreadable value is
//     a loud failure (never an ephemeral fallback, which would silently
//     break authenticity — SAR-R005 / AC-SAR-09).
//  2. <dbDir>/export-signing.key — reuse the persisted seed if present.
//  3. otherwise generate a seed and persist it at mode 0600.
//
// dbDir is the directory holding the SQLite database; it is where the
// default key is persisted so the key shares the data volume's lifecycle.
func resolveSigner(dbDir string) (*signer, error) {
	if env := strings.TrimSpace(os.Getenv(signingKeyEnv)); env != "" {
		seed, err := readSeedFile(env)
		if err != nil {
			return nil, fmt.Errorf("export signing key %s=%q: %w", signingKeyEnv, env, err)
		}
		return &signer{priv: ed25519.NewKeyFromSeed(seed)}, nil
	}

	keyPath := filepath.Join(dbDir, signingKeyFileName)
	if seed, err := readSeedFile(keyPath); err == nil {
		return &signer{priv: ed25519.NewKeyFromSeed(seed)}, nil
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("export signing key %s: %w", keyPath, err)
	}

	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return nil, fmt.Errorf("generate export signing key: %w", err)
	}
	if err := writeSeedFile(keyPath, seed); err != nil {
		return nil, fmt.Errorf("persist export signing key %s: %w", keyPath, err)
	}
	return &signer{priv: ed25519.NewKeyFromSeed(seed)}, nil
}

// readSeedFile reads a 64-hex-char (32-byte) Ed25519 seed from path.
func readSeedFile(path string) ([]byte, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // operator-controlled key path
	if err != nil {
		return nil, err
	}
	seed, err := hex.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		return nil, fmt.Errorf("not valid hex: %w", err)
	}
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("want %d-byte seed, got %d bytes", ed25519.SeedSize, len(seed))
	}
	return seed, nil
}

// writeSeedFile writes the seed as hex at mode 0600 (SAR-R006: the key is
// private and must never be group/world readable). Written atomically so a
// reader never observes a half-written key.
func writeSeedFile(path string, seed []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(hex.EncodeToString(seed)), 0o600); err != nil {
		return err
	}
	// Defensive: WriteFile honours umask on some platforms, so force 0600.
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// newEphemeralSigner generates an in-memory Ed25519 key, not persisted. Used
// when no signing directory is configured (SAR-R005 fallback): the export is
// still signed and tamper-evident; cross-restart public-key stability does
// not apply to a one-shot Builder.
func newEphemeralSigner() (*signer, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate ephemeral export signing key: %w", err)
	}
	return &signer{priv: priv}, nil
}

// lazySigner memoises the resolved signer per Builder so repeated exports do
// not re-read/re-generate the key. When ephemeral is true, dir is ignored and
// an in-memory key is generated once.
type lazySigner struct {
	once      sync.Once
	s         *signer
	err       error
	dir       string
	ephemeral bool
}

func (l *lazySigner) get() (*signer, error) {
	l.once.Do(func() {
		if l.ephemeral {
			l.s, l.err = newEphemeralSigner()
			return
		}
		l.s, l.err = resolveSigner(l.dir)
	})
	return l.s, l.err
}
