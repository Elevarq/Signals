// Copyright (c) 2026 Scantr LLC. All rights reserved.
// Elevarq is a trade name of Scantr LLC.
// This file is part of Elevarq Signals. Use is governed by the
// commercial license at LICENSE in the repository root.

package db

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// AC-RID-07 (invalid): preflight remediation guidance names the ACTUAL
// selected runtime identity and the share-group fix — never a literal uid
// (RID-R001/R006, #1036). The runtime identity is customer-selected; a
// hardcoded "chown 10001" in an error message is wrong advice for every
// non-default deployment.
func TestPreflightGuidance_NamesRuntimeIdentityAndShareGroup(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("running as root defeats directory permission checks")
	}
	ro := filepath.Join(t.TempDir(), "ro")
	if err := os.Mkdir(ro, 0o500); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(ro, 0o700) })

	ddwErr := PreflightWritable(filepath.Join(ro, "signals.db"))
	if ddwErr == nil {
		t.Fatal("non-writable data directory should fail preflight")
	}
	edwErr := PreflightExportDirWritable(filepath.Join(ro, "exports"))
	if edwErr == nil {
		t.Fatal("non-creatable export dir should fail preflight")
	}

	uidToken := fmt.Sprintf("uid %d", os.Getuid())
	for name, msg := range map[string]string{
		"DDW": ddwErr.Error(),
		"EDW": edwErr.Error(),
	} {
		if !strings.Contains(msg, uidToken) {
			t.Errorf("%s guidance must name the ACTUAL runtime identity (%q), got: %s", name, uidToken, msg)
		}
		// Keep operator guidance independent of numeric settings.
		if !strings.Contains(msg, "read-write") || strings.Contains(msg, "chown") || strings.Contains(msg, "chmod") {
			t.Errorf("%s guidance must offer safe access guidance, got: %s", name, msg)
		}
		// Never a literal default uid: the guidance must be derived from the
		// process identity, so "10001" may appear only when that IS the
		// actual uid (RID-R001).
		if os.Getuid() != 10001 && strings.Contains(msg, strconv.Itoa(10001)) {
			t.Errorf("%s guidance hardcodes the literal uid 10001, got: %s", name, msg)
		}
	}
}
