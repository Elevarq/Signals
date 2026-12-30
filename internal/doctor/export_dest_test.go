// Copyright (c) 2026 Scantr LLC. All rights reserved.
// Elevarq is a trade name of Scantr LLC.
// This file is part of Elevarq Signals. Use is governed by the
// commercial license at LICENSE in the repository root.

package doctor

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// C7 (export_dest_writable) — AC-DOC-07: the export-destination diagnostic
// reports the effective identity and the full handoff lifecycle, self-provisions
// a missing directory, and fails loud with an actionable remedy on a
// non-writable operator directory. It never leaves a probe file behind.

func TestCheckExportDestWritable_Unconfigured(t *testing.T) {
	r := CheckExportDestWritable("", false)
	if r.Status != StatusWarn {
		t.Fatalf("empty dest want WARN, got %s (%q)", r.Status, r.Detail)
	}
	if !strings.Contains(r.Detail, "pull-only") {
		t.Errorf("detail should explain pull-only: %q", r.Detail)
	}
}

func TestCheckExportDestWritable_S3(t *testing.T) {
	r := CheckExportDestWritable("s3://bucket/prefix", true)
	if r.Status != StatusWarn {
		t.Fatalf("s3 dest want WARN, got %s", r.Status)
	}
	if !strings.Contains(r.Detail, "s3://") {
		t.Errorf("detail should name the object store: %q", r.Detail)
	}
}

func TestCheckExportDestWritable_WritableReportsIdentityAndLifecycle(t *testing.T) {
	dest := t.TempDir()
	r := CheckExportDestWritable(dest, false)
	if r.Status != StatusOK {
		t.Fatalf("writable dest want OK, got %s (%q)", r.Status, r.Detail)
	}
	for _, want := range []string{dest, "uid=", "gid=", "protect", "rename"} {
		if !strings.Contains(r.Detail, want) {
			t.Errorf("OK detail missing %q: %q", want, r.Detail)
		}
	}
	// No probe file left behind.
	entries, _ := os.ReadDir(dest)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".signals-doctor-export-") {
			t.Errorf("probe file left behind: %s", e.Name())
		}
	}
}

func TestCheckExportDestWritable_SelfProvisionsMissingDir(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root defeats permission checks")
	}
	old := syscall.Umask(0o077)
	defer syscall.Umask(old)
	dest := filepath.Join(t.TempDir(), "nested", "exports")
	r := CheckExportDestWritable(dest, false)
	if r.Status != StatusOK {
		t.Fatalf("self-provisioned dest want OK, got %s (%q)", r.Status, r.Detail)
	}
	fi, err := os.Stat(dest)
	if err != nil {
		t.Fatalf("dest not created: %v", err)
	}
	// Setgid group-writable 2770 despite the restrictive umask (RID-R004,
	// #1036): share-group consumers traverse via group membership; no world
	// bits — consistent with the daemon's EDW self-provisioning.
	if got := fi.Mode().Perm(); got != 0o770 {
		t.Errorf("self-provisioned dir mode = %o, want 0770 (group rwx, no world bits)", got)
	}
	if fi.Mode()&os.ModeSetgid == 0 {
		t.Errorf("self-provisioned dir lacks the setgid bit (RID-R004 group inheritance)")
	}
}

func TestCheckExportDestWritable_NonWritableFailsWithRemedy(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root defeats permission checks")
	}
	parent := t.TempDir()
	ro := filepath.Join(parent, "ro")
	if err := os.Mkdir(ro, 0o500); err != nil {
		t.Fatalf("mkdir ro: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(ro, 0o700) })
	// A child under the read-only dir cannot be created -> fail loud.
	dest := filepath.Join(ro, "exports")
	r := CheckExportDestWritable(dest, false)
	if r.Status != StatusFail {
		t.Fatalf("non-writable dest want FAIL, got %s (%q)", r.Status, r.Detail)
	}
	// Remediation must cover the real shared-storage backends, not only
	// chown/fsGroup: local group, NFS, SMB/CIFS, and ACLs.
	for _, want := range []string{dest, "storage", "NFS", "SMB", "read-write", "rename", "uid=", "gid="} {
		if !strings.Contains(r.Detail, want) {
			t.Errorf("FAIL remedy missing %q: %q", want, r.Detail)
		}
	}
	for _, cmd := range []string{"chmod", "chown", "chgrp", "setfacl", "0777", "anonuid"} {
		if strings.Contains(r.Detail, cmd) {
			t.Errorf("unexpected permission prescription %s", cmd)
		}
	}
}

func TestC7InvalidConfiguration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("targets: ["), 0600); err != nil {
		t.Fatal(err)
	}
	report, err := Run(t.Context(), path, []string{"C7"})
	if err != nil || report.Summary.Fail != 1 {
		t.Fatalf("expected C7 failure: %+v %v", report, err)
	}
}
