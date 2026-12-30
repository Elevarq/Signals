// Copyright (c) 2026 Scantr LLC. All rights reserved.
// Elevarq is a trade name of Scantr LLC.
// This file is part of Elevarq Signals. Use is governed by the
// commercial license at LICENSE in the repository root.

// Scheduled auto-export (#350). Signals collects and stores on a schedule;
// this writes the latest snapshot out to a configured file location on each
// collection cycle, so the destination always holds a fresh export with no
// per-cycle operator action. What (if anything) consumes those files is out
// of scope — Signals has no knowledge of any downstream consumer.
package export

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/elevarq/signals/internal/db"
)

// snapshotSource is the narrow slice of *Builder the scheduled exporter
// needs: writing a scoped export to a writer, and enumerating the targets
// that have a stored snapshot. *Builder satisfies it; tests substitute a
// fake so ExportLatest is exercised without a database.
type snapshotSource interface {
	WriteToCtx(ctx context.Context, w io.Writer, opts Options) error
	LatestTargetIDs() ([]int64, error)
}

// ScheduledExporter writes the latest per-target snapshot export ZIPs to a
// directory — one file per database per invocation — using the shared
// long-lived Builder. It is safe to call from the collector's post-cycle
// hook.
type ScheduledExporter struct {
	builder snapshotSource
	// dest is the local destination directory in filesystem mode. In S3 mode
	// (s3 != nil) it is empty and exports are uploaded via the sink instead.
	dest     string
	stageDir string
	// wrapHandoff is nil outside tests. It lets a test stall the real
	// destination file independently of the local store and ZIP builder.
	wrapHandoff func(io.Writer) io.Writer
	// s3, when non-nil, routes each per-database export ZIP to an S3 prefix
	// with PutObject only (#472). It is the native Cloud delivery path; the
	// filesystem behaviour is unchanged when s3 is nil.
	s3         *s3Sink
	instanceID string
	now        func() time.Time
	logf       func(msg string, args ...any)
	// Retention bounds for the export directory (#385). Zero = unbounded
	// (the pre-#385 behaviour). Set via SetRetention. Ignored in S3 mode —
	// S3 retention is an object-lifecycle rule, not a prune (#472).
	retentionDays int
	maxFiles      int
	// s3DatePartition, when true (S3 mode only), uploads each export under a
	// date-partitioned sub-prefix `<prefix>/YYYY/MM/DD/<file>` (UTC) so a
	// downstream consumer can bound its LIST to recent partitions (#494).
	// Default false keeps the flat `<prefix>/<file>` layout.
	s3DatePartition bool

	// Delivery decoupling + bounding (#721 / F15, SE-R016). Delivery is
	// triggered from startup and the post-cycle hook via Deliver, which runs at
	// most one bounded ExportLatest at a time in the background so a hung/slow
	// sink cannot gate startup, stall the collection loop, or queue unbounded
	// work.
	deliverMu       sync.Mutex    // single-flight: held for the duration of an in-flight delivery
	deliveryTimeout time.Duration // finite per-delivery deadline; 0 => defaultDeliveryTimeout
	// afterDelivery, when set, is called with each background delivery's result
	// (written paths + aggregate error). It replaces the default outcome logging
	// (used by cmd/signals for info/warn logging, and by tests to observe the
	// bounded background delivery deterministically).
	afterDelivery func(paths []string, err error)
}

// defaultDeliveryTimeout bounds a single scheduled-export delivery when no
// explicit timeout is configured (#721 / SE-R016). Generous enough for a
// multi-target S3 upload, finite so a hung sink cannot block forever.
const defaultDeliveryTimeout = 2 * time.Minute

// SetDeliveryTimeout overrides the finite per-delivery deadline (#721). A
// non-positive value restores defaultDeliveryTimeout.
func (e *ScheduledExporter) SetDeliveryTimeout(d time.Duration) {
	e.deliveryTimeout = d
}

// SetStagingDir selects local scratch space for one private signed archive.
// The daemon uses the SQLite directory, which stays writable with a read-only
// root filesystem. An empty path selects the OS temporary directory.
func (e *ScheduledExporter) SetStagingDir(dir string) {
	e.stageDir = dir
}

// SetAfterDelivery registers a callback invoked with each background delivery's
// result (#721). cmd/signals uses it to log success/failure; tests use it to
// await and assert the bounded background delivery.
func (e *ScheduledExporter) SetAfterDelivery(fn func(paths []string, err error)) {
	e.afterDelivery = fn
}

// Deliver triggers a scheduled-export delivery and returns immediately
// (SE-R016, #721). It is the ONLY path startup and the post-cycle hook use, so
// neither blocks on the sink:
//
//   - If no delivery is in flight, it starts one in a background goroutine under
//     a bounded context (parent + deliveryTimeout) and returns true.
//   - If a delivery is already in flight, the trigger is coalesced (dropped,
//     not queued) and it returns false — so a sink outage can never accumulate
//     an unbounded backlog of pending deliveries or goroutines.
//
// Each delivery reads the latest snapshot per target at run time, so coalescing
// preserves latest-per-target semantics (the running delivery publishes the
// newest state; the next cycle re-triggers). The background delivery's outcome
// goes to afterDelivery (or default logging). parent is the daemon context, so
// shutdown cancels an in-flight delivery.
func (e *ScheduledExporter) Deliver(parent context.Context) bool {
	if !e.deliverMu.TryLock() {
		e.logf("scheduled export: delivery already in flight, coalescing this trigger", "dest", e.destLabel())
		return false
	}
	timeout := e.deliveryTimeout
	if timeout <= 0 {
		timeout = defaultDeliveryTimeout
	}
	go func() {
		defer e.deliverMu.Unlock()
		ctx, cancel := context.WithTimeout(parent, timeout)
		defer cancel()
		// A filesystem syscall can outlive the deadline. Surface expiry now
		// and keep the single-flight slot until the worker actually exits.
		stop := context.AfterFunc(ctx, func() {
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				e.logf("scheduled export: delivery deadline exceeded", "dest", e.destLabel())
			}
		})
		defer stop()
		paths, err := e.ExportLatest(ctx)
		if e.afterDelivery != nil {
			e.afterDelivery(paths, err)
			return
		}
		if err != nil {
			e.logf("scheduled export failed; some databases may not have been written this delivery",
				"err", err.Error(), "dest", e.destLabel(), "written", len(paths))
		}
	}()
	return true
}

// destLabel returns a non-secret label for the delivery destination for logs.
func (e *ScheduledExporter) destLabel() string {
	if e.s3 != nil {
		return "s3"
	}
	return e.dest
}

// SetS3DatePartition enables date-partitioned S3 object keys
// (`<prefix>/YYYY/MM/DD/<file>`, UTC) for scheduled exports (#494). No-op in
// filesystem mode. Opt-in; the default flat layout is unchanged.
func (e *ScheduledExporter) SetS3DatePartition(on bool) {
	e.s3DatePartition = on
}

// NewScheduledExporter constructs a filesystem-mode exporter. `dest` is the
// destination directory; `instanceID` disambiguates files when several Signals
// instances write to one shared directory (#350). `now`/`logf` default to
// wall-clock / no-op when nil.
func NewScheduledExporter(b snapshotSource, dest, instanceID string, now func() time.Time, logf func(string, ...any)) *ScheduledExporter {
	if now == nil {
		now = time.Now
	}
	if logf == nil {
		logf = func(string, ...any) {}
	}
	// Match EnsureExportDir and filepath.Join when opening, listing, and
	// removing entries, including a symlink followed by a parent component.
	if dest != "" {
		dest = filepath.Clean(dest)
	}
	return &ScheduledExporter{builder: b, dest: dest, instanceID: instanceID, now: now, logf: logf}
}

// NewScheduledExporterS3 constructs an S3-mode exporter (#472): each per-target
// export ZIP is uploaded to the s3://bucket/prefix location via the sink
// (PutObject only) instead of being written to a local directory. The AWS
// client is injected by the caller (cmd/signals), which owns config/region
// resolution via the default credential chain (IRSA); no credentials pass
// through here. `now`/`logf` default to wall-clock / no-op when nil.
func NewScheduledExporterS3(b snapshotSource, client s3PutAPI, bucket, prefix, kmsKeyID, instanceID string, now func() time.Time, logf func(string, ...any)) *ScheduledExporter {
	if now == nil {
		now = time.Now
	}
	if logf == nil {
		logf = func(string, ...any) {}
	}
	return &ScheduledExporter{
		builder:    b,
		s3:         newS3Sink(client, bucket, prefix, kmsKeyID),
		instanceID: instanceID,
		now:        now,
		logf:       logf,
	}
}

// SetRetention bounds the export directory (#385): after each cycle the
// exporter prunes its OWN older ZIPs per target — keeping at most maxFiles
// (when > 0) and deleting any older than retentionDays (when > 0). Zero for
// both is unbounded (the pre-#385 behaviour). Only this instance's files
// (`<instance>-t<target>-*.zip`) are pruned, so several instances sharing one
// directory never delete each other's exports.
func (e *ScheduledExporter) SetRetention(retentionDays, maxFiles int) {
	e.retentionDays = retentionDays
	e.maxFiles = maxFiles
}

// pruneTarget deletes this instance's older export ZIPs for one target so the
// scheduled-export directory stays bounded (#385). It keeps the newest
// maxFiles and deletes any older than retentionDays; both bounds apply when
// set. Best-effort — a failed unlink is logged and never fails the export
// (the fresh ZIP for this cycle is already durably written). The per-target
// timestamped filename sorts lexicographically == chronologically, so the tail
// of the sorted list is the newest.
func (e *ScheduledExporter) pruneTarget(targetID int64) {
	if e.retentionDays <= 0 && e.maxFiles <= 0 {
		return // unbounded
	}
	// Directory names can contain glob characters. Read only the literal
	// destination and match the exact filename format used by the writer.
	entries, err := os.ReadDir(e.dest)
	if err != nil {
		e.logf("scheduled export: cannot list directory for pruning", "err", err)
		return
	}
	prefix := e.exportPrefix(targetID)
	var cutoff time.Time
	// A day count too large for a duration must never wrap the cutoff
	// into the future and erase the just-published export.
	ageLimit := e.retentionDays > 0 && e.retentionDays <= int(math.MaxInt64/(24*time.Hour))
	if ageLimit {
		cutoff = e.now().Add(-time.Duration(e.retentionDays) * 24 * time.Hour)
	} else if e.retentionDays > 0 {
		e.logf("scheduled export: retention age exceeds duration range, applying count limit only", "days", e.retentionDays)
	}
	// ReadDir sorts by name, so walk backwards from the newest archive.
	count := 0
	for i := len(entries) - 1; i >= 0; i-- {
		entry := entries[i]
		suffix, ok := strings.CutPrefix(entry.Name(), prefix)
		if !ok || !entry.Type().IsRegular() {
			continue
		}
		stamp, err := time.Parse(exportSuffixLayout, suffix)
		if err != nil || stamp.Format(exportSuffixLayout) != suffix {
			continue
		}
		// Info describes the link itself if a symlink replaced an archive.
		info, err := entry.Info()
		if err != nil {
			// A consumer may have retired it since ReadDir.
			if !os.IsNotExist(err) {
				e.logf("scheduled export: cannot inspect archive for pruning", "file", entry.Name(), "err", err)
			}
			continue
		}
		if !info.Mode().IsRegular() {
			continue
		}
		count++
		overCount := e.maxFiles > 0 && count > e.maxFiles
		expired := ageLimit && info.ModTime().Before(cutoff)
		if !overCount && !expired {
			continue
		}
		if err := os.Remove(filepath.Join(e.dest, entry.Name())); err != nil && !os.IsNotExist(err) {
			e.logf("scheduled export: prune failed", "file", entry.Name(), "err", err)
		}
	}
}

// instanceToken keeps the filename component filesystem-safe and flat.
var instanceToken = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// exportFilename builds a FLAT, per-instance, per-target, per-timestamp
// filename: `<instance>-t<targetID>-<RFC3339Nano-ish UTC>.zip`. Flat (no
// subdirectories) so a downstream flat directory watcher sees it; instance
// + target + nanosecond timestamp make it unique across instances, targets,
// and cycles, so a new export never overwrites a prior one and the several
// targets written in one cycle never collide.
func (e *ScheduledExporter) exportFilename(targetID int64) string {
	return e.exportFilenameAt(targetID, e.now().UTC())
}

// exportFilenameAt is exportFilename for an explicit instant, so the S3
// date-partition prefix (#494) is derived from the SAME timestamp embedded in
// the filename — the partition date can never disagree with the file's own ts.
func (e *ScheduledExporter) exportFilenameAt(targetID int64, t time.Time) string {
	return e.exportPrefix(targetID) + t.UTC().Format(exportSuffixLayout)
}

const exportSuffixLayout = "20060102T150405.000000000Z.zip"

func (e *ScheduledExporter) exportPrefix(targetID int64) string {
	inst := instanceToken.ReplaceAllString(strings.TrimSpace(e.instanceID), "_")
	if inst == "" {
		inst = "signals"
	}
	return fmt.Sprintf("%s-t%d-", inst, targetID)
}

// ExportLatest writes the latest snapshot for EACH target as its own export
// ZIP into the destination directory (#350) — one file per database. A
// combined multi-target export is read by a downstream consumer (the
// Analyzer inbox sweeper) as a single database, so each target is exported
// separately with Options{TargetID}. Publication is atomic, so a consumer
// watching the directory never observes a
// partially-written ZIP. Returns the paths written. On a per-target failure
// it returns the files already written plus the error, leaving no partial
// final file; the caller (the collector hook) logs and continues — a failed
// export must never disrupt collection.
func (e *ScheduledExporter) ExportLatest(ctx context.Context) ([]string, error) {
	if e.s3 == nil && e.dest == "" {
		return nil, fmt.Errorf("scheduled export: destination not configured")
	}
	// Filesystem mode ensures the directory exists; S3 has no directories.
	if e.s3 == nil {
		if err := db.EnsureExportDir(e.dest); err != nil {
			return nil, fmt.Errorf("scheduled export: mkdir %s: %w", e.dest, err)
		}
	}
	ids, err := e.builder.LatestTargetIDs()
	if err != nil {
		return nil, fmt.Errorf("scheduled export: list targets: %w", err)
	}
	// SE-R015 (#721): one target's delivery failure MUST NOT abort the other,
	// independent targets. Record per-target errors and continue; return every
	// file written plus the aggregate error. (Also stop promptly if the bounded
	// delivery context is cancelled — a hung sink deadline or shutdown.)
	written := make([]string, 0, len(ids))
	var errs []error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			errs = append(errs, fmt.Errorf("scheduled export: cancelled before target %d: %w", id, err))
			break
		}
		final, err := e.exportOne(ctx, id)
		if err != nil {
			errs = append(errs, fmt.Errorf("scheduled export: target %d: %w", id, err))
			continue
		}
		written = append(written, final)
		// #385 — bound the local dir; best-effort, never fails the export. In
		// S3 mode retention is an object-lifecycle rule (#472), so prune is a
		// no-op: the sink only PutObjects, never lists or deletes.
		if e.s3 == nil {
			e.pruneTarget(id)
		}
	}
	return written, errors.Join(errs...)
}

// exportOne writes one target's latest-snapshot export ZIP atomically
// and returns the final path. It leaves no partial
// final file on error.
func (e *ScheduledExporter) exportOne(ctx context.Context, targetID int64) (string, error) {
	// Capture one instant so the filename ts and any date-partition prefix
	// come from the same moment (#494).
	ts := e.now().UTC()
	name := e.exportFilenameAt(targetID, ts)
	// SE-R017 (#865): auto-delivery MUST emit a single-snapshot-per-DB
	// artifact. CollapseToLatestSnapshot keeps the full latest-per-collector
	// run set (no coverage lost) but groups it under the one newest snapshot,
	// so query_runs.ndjson carries a single snapshot_id and the Analyzer
	// analyzes it instead of classifying it as a legacy multi-snapshot
	// history_only export (which registered the DB but skipped stages 4..8).
	opts := Options{TargetID: targetID, CollapseToLatestSnapshot: true}
	// S3 mode (#472): buffer the target's export and upload it with a single
	// PutObject. A completed PutObject is atomic — a consumer never sees a
	// partial object — so no temp-file + rename is needed.
	if e.s3 != nil {
		var buf bytes.Buffer
		if err := e.builder.WriteToCtx(ctx, &buf, opts); err != nil {
			return "", fmt.Errorf("write: %w", err)
		}
		// #494: opt-in date-partitioned key `<prefix>/YYYY/MM/DD/<file>`.
		// The object name stays unique (the filename already carries a
		// nanosecond UTC timestamp), so partitioning never risks an
		// overwrite; it only changes where the immutable object lands.
		objectName := name
		if e.s3DatePartition {
			objectName = ts.Format("2006/01/02") + "/" + name
		}
		return e.s3.put(ctx, objectName, buf.Bytes())
	}
	final := filepath.Join(e.dest, name)
	// A killed process cannot clean up a named transfer. Prefer a file
	// without a directory entry. Retain atomic rename on filesystems
	// without this capability (including NFS). Never sweep shared files.
	f, link, err := anonymousHandoff(e.dest)
	if err == nil && f == nil {
		f, err = os.CreateTemp(e.dest, "."+name+"-*.tmp")
	}
	if err != nil {
		return "", fmt.Errorf("create temp: %w", err)
	}
	var transfer os.FileInfo
	if link == nil {
		err = retryTransfer(ctx, func() error {
			var statErr error
			transfer, statErr = f.Stat()
			return statErr
		})
		if err != nil {
			return "", errors.Join(fmt.Errorf("cannot identify transfer for cleanup %s: %w", f.Name(), err), f.Close())
		}
	}
	var dest io.Writer = f
	if e.wrapHandoff != nil {
		dest = e.wrapHandoff(dest)
	}
	werr := e.writeDirectory(ctx, dest, opts)
	// SAR-R002. Set the cross-UID handoff mode only on the completed
	// descriptor, before a consumer can move the published archive.
	if werr == nil {
		werr = db.ProtectExportFile(f)
	}
	if link != nil {
		// Linking needs the descriptor open. Flush outstanding writes
		// first so delayed errors prevent publication.
		if werr == nil {
			werr = f.Sync()
		}
		if werr == nil {
			werr = ctx.Err()
		}
		if werr == nil {
			werr = link(final)
		}
		if err := errors.Join(werr, f.Close()); err != nil {
			return "", fmt.Errorf("publish handoff: %w", err)
		}
		return final, nil
	}
	tmp := f.Name()
	if err := errors.Join(werr, f.Close(), ctx.Err()); err != nil {
		return "", errors.Join(fmt.Errorf("write handoff: %w", err), removeTransfer(ctx, tmp, transfer))
	}
	if err := os.Rename(tmp, final); err != nil {
		return "", errors.Join(fmt.Errorf("rename: %w", err), removeTransfer(ctx, tmp, transfer))
	}
	return final, nil
}

// removeTransfer retries only this worker's failed named transfer. A
// disconnected share may reject both Close and Remove until reconnect.
// Stay on the delivery worker, never scan the exchange or queue cleanup.
func removeTransfer(ctx context.Context, path string, original os.FileInfo) error {
	return retryTransfer(ctx, func() error {
		current, err := os.Lstat(path)
		if err == nil {
			if !os.SameFile(original, current) {
				return fmt.Errorf("transfer replaced, refusing to remove %s: %w", path, os.ErrPermission)
			}
			err = os.Remove(path)
		}
		if os.IsNotExist(err) {
			return nil
		}
		return err
	})
}

// Bound retries even when the caller has no deadline. The single delivery
// worker remains occupied until any blocked kernel operation returns.
func retryTransfer(ctx context.Context, operation func() error) error {
	for delay := time.Second; ; delay *= 2 {
		err := operation()
		if err == nil || errors.Is(err, os.ErrPermission) || delay > 32*time.Second {
			return err
		}
		select {
		case <-ctx.Done():
			return errors.Join(err, ctx.Err())
		case <-time.After(delay):
		}
	}
}

// writeDirectory isolates R110's consistent store reads from the handoff
// filesystem (#1045). Stage one target at a time, streaming both legs. No
// destination write can hold up retention, even if it blocks in the kernel.
func (e *ScheduledExporter) writeDirectory(ctx context.Context, dest io.Writer, opts Options) (err error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	stage, err := os.CreateTemp(e.stageDir, ".signals-stage-*")
	if err != nil {
		return fmt.Errorf("create local export stage: %w", err)
	}
	defer func() { err = errors.Join(err, stage.Close()) }()
	// CreateTemp uses 0600. Unlink before writing any data so even an
	// abrupt process exit reclaims the private archive on descriptor close.
	if err := os.Remove(stage.Name()); err != nil {
		return fmt.Errorf("unlink local export stage: %w", err)
	}
	if err := e.builder.WriteToCtx(ctx, deliveryWriter{ctx, stage}, opts); err != nil {
		return fmt.Errorf("build local export: %w", err)
	}
	// WriteToCtx finalized the ZIP and released the export lock.
	if _, err := stage.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("rewind local export: %w", err)
	}
	if _, err := io.Copy(deliveryWriter{ctx, dest}, stage); err != nil {
		return fmt.Errorf("copy staged export: %w", err)
	}
	return ctx.Err()
}

type deliveryWriter struct {
	ctx context.Context
	w   io.Writer
}

func (w deliveryWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.w.Write(p)
}
