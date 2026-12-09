// Copyright (c) 2026 Scantr LLC. All rights reserved.
// Elevarq is a trade name of Scantr LLC.
// This file is part of Elevarq Signals. Use is governed by the
// commercial license at LICENSE in the repository root.

package tests

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/elevarq/signals/internal/config"
)

// CFG-R001 / AC-CFG-01..03: every customer-facing configuration EXAMPLE must
// parse through the ACTUAL production loader (config.Load) with strict
// unknown-field rejection, and carry the intended effective values. This is the
// automated guard against the JKL installation failure — a doc/example with a
// misspelled field (username vs user, tls vs sslmode) can never again look
// "valid" while silently dropping the field.

func TestConfigExamples_ParseUnderProductionLoader(t *testing.T) {
	root := repoRoot(t)
	examples, err := filepath.Glob(filepath.Join(root, "examples", "*.yaml"))
	if err != nil || len(examples) == 0 {
		t.Fatalf("no example configs found: %v", err)
	}
	for _, path := range examples {
		t.Run(filepath.Base(path), func(t *testing.T) {
			cfg, err := config.Load(path)
			if err != nil {
				t.Fatalf("example %s does not parse under the production loader: %v", filepath.Base(path), err)
			}
			// Every target carries a real, supported engine and a host (per-target
			// independent config). The engine must be in SupportedEngines.
			for i, tgt := range cfg.Targets {
				eng := tgt.EffectiveEngine()
				ok := false
				for _, e := range config.SupportedEngines {
					if eng == e {
						ok = true
						break
					}
				}
				if !ok {
					t.Errorf("%s target[%d]: engine %q not in SupportedEngines", filepath.Base(path), i, eng)
				}
				if tgt.Host == "" {
					t.Errorf("%s target[%d]: empty host", filepath.Base(path), i)
				}
			}
		})
	}
}

// AC-CFG-02 (failure): a misspelled field (username instead of user) is a HARD
// error naming the field — never silently dropped to an empty user.
func TestConfigLoader_RejectsUnknownField(t *testing.T) {
	bad := `targets:
  - name: db1
    engine: postgresql
    host: db.example.com
    username: signals_ro
`
	f := filepath.Join(t.TempDir(), "bad.yaml")
	if err := os.WriteFile(f, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := config.Load(f)
	if err == nil {
		t.Fatal("loader accepted a misspelled field 'username' — it must reject unknown fields (CFG-R001)")
	}
}

// AC-CFG-03 (failure): the non-PostgreSQL TLS misspelling (tls/tls_root_ca_file)
// that broke a JKL MySQL target is also rejected.
func TestConfigLoader_RejectsWrongTLSFields(t *testing.T) {
	bad := `targets:
  - name: mysql1
    engine: mysql
    host: mysql.example.com
    tls: verify-full
    tls_root_ca_file: /etc/signals/ca.crt
`
	f := filepath.Join(t.TempDir(), "bad-tls.yaml")
	if err := os.WriteFile(f, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load(f); err == nil {
		t.Fatal("loader accepted 'tls'/'tls_root_ca_file' — the schema is sslmode/sslrootcert_file (CFG-R001)")
	}
}
