// Copyright (c) 2026 Scantr LLC. All rights reserved.
// Elevarq is a trade name of Scantr LLC.
// This file is part of Elevarq Signals. Use is governed by the
// commercial license at LICENSE in the repository root.

package doctor

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// CheckExportDestWritable (C7) diagnoses the scheduled-export destination under
// the daemon's ACTUAL runtime identity — the exact failure the JKL deployment
// hit ("Signals cannot write snapshot files to the shared disk"). It reports the
// configured path, the effective uid/gid, a best-effort mount hint, and
// exercises the full handoff lifecycle (traverse, create, write, rename,
// remove) so a permission/ownership/mount problem surfaces as an actionable
// diagnostic instead of a silent delivery failure.
//
// Secure-by-contract: it writes a fixed, non-secret probe byte sequence and
// removes it immediately (never customer metadata), never touches a PostgreSQL
// target, and never prints secrets (INV-DOC-02 / INV-DOC-03). It does NOT widen
// the permissions of a pre-existing operator-managed directory — only a
// directory it self-provisions is chmod'd to setgid group-writable 2770
// (RID-R004, #1036; consistent with the daemon's #882 export preflight).
func CheckExportDestWritable(dest string, isS3 bool) CheckResult {
	start := time.Now()
	r := CheckResult{ID: "C7", Name: "export_dest_writable"}
	ident := fmt.Sprintf("uid=%d gid=%d", os.Getuid(), os.Getgid())

	switch {
	case dest == "":
		r.Status = StatusWarn
		r.Detail = "no export_dest configured — pull-only delivery (" + ident + ")"
		r.Duration = time.Since(start)
		return r
	case isS3:
		r.Status = StatusWarn
		r.Detail = "export_dest is an s3:// URI — object-store delivery; filesystem checks skipped (" + ident + ")"
		r.Duration = time.Since(start)
		return r
	}

	fail := func(format string, args ...any) CheckResult {
		r.Status = StatusFail
		r.Detail = fmt.Sprintf(format, args...)
		r.Duration = time.Since(start)
		return r
	}

	// Backend-specific remediation — not only chown/fsGroup. The export
	// destination is commonly a shared mount with its own ownership semantics.
	// RID-R006 (#1036): the primary fix is the share-group model (one
	// configurable group, setgid 2770 exchange dir, membership via group_add);
	// every value below is the ACTUAL runtime identity, never a literal uid.
	remedy := fmt.Sprintf("make %s writable by the Signals runtime identity (%s) — "+
		"share group (preferred): `chgrp <share-gid> %s && chmod 2770 %s` and run Signals "+
		"and consumers with that supplementary group (group_add); local/bind alternative: `chown %d %s`; "+
		"NFS: export with a matching uid or `all_squash,anonuid=%d,anongid=%d` (no_root_squash is NOT required); "+
		"SMB/CIFS: mount with `uid=%d,gid=<share-gid>,file_mode=0640,dir_mode=0770`; "+
		"ACLs: `setfacl -m u:%d:rwx %s` (and a default ACL for new files); "+
		"Kubernetes: set `securityContext.fsGroup`. Never use 0777.",
		dest, ident, dest, dest, os.Getuid(), dest,
		os.Getuid(), os.Getgid(), os.Getuid(), os.Getuid(), dest)

	// Traverse / self-provision.
	_, statErr := os.Stat(dest)
	selfProvisioned := os.IsNotExist(statErr)
	if err := os.MkdirAll(dest, 0o770); err != nil {
		return fail("export_dest %s could not be created by %s: %v — %s", dest, ident, err, remedy)
	}
	if selfProvisioned {
		// Only a dir we created — never widen an operator-provisioned mount.
		// Setgid group-writable 2770 (RID-R004): share-group access, no world
		// bits, group inheritance for handoff ZIPs.
		_ = os.Chmod(dest, 0o770|os.ModeSetgid)
	}

	// Create + write a probe.
	probe, err := os.CreateTemp(dest, ".signals-doctor-export-*")
	if err != nil {
		return fail("export_dest %s is not writable by %s: %v — %s", dest, ident, err, remedy)
	}
	probePath := probe.Name()
	if _, err := probe.WriteString("signals-doctor-probe"); err != nil {
		_ = probe.Close()
		_ = os.Remove(probePath)
		return fail("export_dest %s: write probe failed (%s): %v", dest, ident, err)
	}
	if err := probe.Close(); err != nil {
		_ = os.Remove(probePath)
		return fail("export_dest %s: close probe failed (%s): %v", dest, ident, err)
	}

	// Rename — the scheduled exporter finalizes each handoff ZIP with an atomic
	// rename, so prove rename works here (it fails on some FUSE/SMB mounts).
	renamed := filepath.Join(dest, filepath.Base(probePath)+".final")
	if err := os.Rename(probePath, renamed); err != nil {
		_ = os.Remove(probePath)
		return fail("export_dest %s: atomic rename failed (%s): %v — the scheduled handoff write "+
			"would fail here (check the mount's rename support)", dest, ident, err)
	}

	// Remove.
	if err := os.Remove(renamed); err != nil {
		return fail("export_dest %s: remove probe %s failed (%s): %v", dest, renamed, ident, err)
	}

	// Best-effort mount hint (cross-unix): the device id distinguishes a
	// separate mount (shared disk / NFS / SMB) from the container rootfs.
	mount := ""
	if fi, err := os.Stat(dest); err == nil {
		if sys, ok := fi.Sys().(*syscall.Stat_t); ok {
			mount = fmt.Sprintf(" dev=%d", sys.Dev)
		}
	}

	r.Status = StatusOK
	r.Detail = fmt.Sprintf("%s writable (%s)%s — traverse/create/write/rename/remove OK", dest, ident, mount)
	r.Duration = time.Since(start)
	return r
}
