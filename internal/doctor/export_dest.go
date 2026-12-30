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

	"github.com/elevarq/signals/internal/db"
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
		r.OperatorDetail = "No export folder configured. Delivery is pull-only."
		r.Detail = r.OperatorDetail + " (" + ident + ")"
		r.Duration = time.Since(start)
		return r
	case isS3:
		r.Status = StatusWarn
		r.OperatorDetail = "S3 (s3://) delivery configured. Filesystem checks skipped."
		r.Detail = r.OperatorDetail + " (" + ident + ")"
		r.Duration = time.Since(start)
		return r
	}

	const remedy = "Check that the intended storage is mounted read-write. Ask the storage administrator to verify Signals can create, rename and remove files and the recipient can read them. For NFS check server access rules. For SMB check the account used to connect. Run Doctor again."

	fail := func(format string, args ...any) CheckResult {
		r.Status = StatusFail
		r.OperatorDetail = fmt.Sprintf(format, args...) + ". " + remedy
		r.Detail = r.OperatorDetail + " (" + ident + ")"
		r.Duration = time.Since(start)
		return r
	}

	// Traverse / self-provision.
	if err := db.EnsureExportDir(dest); err != nil {
		return fail("Signals could not open or create the export folder %s: %v", dest, err)
	}

	// Create + write a probe.
	probe, err := os.CreateTemp(dest, ".signals-doctor-export-*")
	if err != nil {
		return fail("The export folder %s is not writable by Signals: %v", dest, err)
	}
	probePath := probe.Name()
	if _, err := probe.WriteString("signals-doctor-probe"); err != nil {
		_ = probe.Close()
		_ = os.Remove(probePath)
		return fail("export_dest %s: write probe failed: %v", dest, err)
	}
	// Some mounts permit creation and rename but refuse the final
	// protection applied by the scheduled exporter.
	if err := db.ProtectExportFile(probe); err != nil {
		_ = probe.Close()
		_ = os.Remove(probePath)
		return fail("Signals cannot protect new files in %s. Check the writer account and file access policy on the mount", dest)
	}
	if err := probe.Close(); err != nil {
		_ = os.Remove(probePath)
		return fail("export_dest %s: close probe failed: %v", dest, err)
	}

	// Rename — the scheduled exporter finalizes each handoff ZIP with an atomic
	// rename, so prove rename works here (it fails on some FUSE/SMB mounts).
	renamed := filepath.Join(dest, filepath.Base(probePath)+".final")
	if err := os.Rename(probePath, renamed); err != nil {
		_ = os.Remove(probePath)
		return fail("export_dest %s: atomic rename failed: %v — the scheduled handoff write "+
			"would fail here (check the mount's rename support)", dest, err)
	}

	// Remove.
	if err := os.Remove(renamed); err != nil {
		return fail("export_dest %s: remove probe %s failed: %v", dest, renamed, err)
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
	r.OperatorDetail = fmt.Sprintf("Signals can create, write, protect, rename and remove files in %s.", dest)
	r.Detail = fmt.Sprintf("%s writable (%s)%s — traverse/create/write/protect/rename/remove OK", dest, ident, mount)
	r.Duration = time.Since(start)
	return r
}
