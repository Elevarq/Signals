package db

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	_ "modernc.org/sqlite"
)

// PreflightWritable checks that the directory holding the SQLite database at
// path exists and is writable by the current process user, returning an
// actionable error if not (Elevarq/Signals#473).
//
// SQLite reports a non-writable data directory as CANTOPEN (14) surfaced deep
// in the WAL-enable step ("enable WAL: unable to open database file"), which
// misleads operators into blaming WAL instead of the volume permissions. This
// preflight runs before Open at the config-validate phase so a non-writable
// /data fails fast with the real cause and the fix, naming the current uid.
//
// The check probes actual writability by creating and removing a temp file in
// the directory (an os.Stat/mode inspection is unreliable under mounts, ACLs,
// and root-owned bind mounts). A missing directory is reported distinctly.
func PreflightWritable(path string) error {
	dir := filepath.Dir(path)

	info, err := os.Stat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("data directory %s does not exist (from database.path %q) — "+
				"mount a writable volume at it and grant the Signals runtime identity "+
				"(uid %d) access: share-group model `chgrp <share-gid> %s && chmod 2770 %s` "+
				"+ run Signals with that group (group_add), or chown it to uid %d; "+
				"K8s: persistence + securityContext.fsGroup", dir, path, os.Getuid(), dir, dir, os.Getuid())
		}
		return fmt.Errorf("data directory %s is not accessible (from database.path %q): %w", dir, path, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("data directory %s (from database.path %q) is not a directory", dir, path)
	}

	probe, err := os.CreateTemp(dir, ".signals-writecheck-*")
	if err != nil {
		// RID-R006 (#1036): name the ACTUAL runtime identity and lead with the
		// share-group remedy — never a literal uid, never a blanket chown.
		return fmt.Errorf("data directory %s is not writable by the Signals runtime identity "+
			"(uid %d, from database.path %q) — grant access via the share group "+
			"(`chgrp <share-gid> %s && chmod 2770 %s` + run Signals with group_add <share-gid>), "+
			"or chown it to uid %d, or use a named volume; K8s: persistence + "+
			"securityContext.fsGroup", dir, os.Getuid(), path, dir, dir, os.Getuid())
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return nil
}

// EnsureExportDir creates only missing path components. Existing customer
// directories (including a parent won by a concurrent mkdir) are left alone.
// Set each new component before descending so nested paths inherit its group.
func EnsureExportDir(dest string) error {
	dest = filepath.Clean(dest)
	if info, err := os.Stat(dest); err == nil {
		if !info.IsDir() {
			return fmt.Errorf("%s is not a directory", dest)
		}
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	parent := filepath.Dir(dest)
	if parent != dest {
		if err := EnsureExportDir(parent); err != nil {
			return err
		}
	}
	if err := os.Mkdir(dest, 0o700); err != nil {
		if os.IsExist(err) {
			if info, statErr := os.Stat(dest); statErr == nil && info.IsDir() {
				return nil
			}
		}
		return err
	}
	// Avoid following a symlink substituted on a shared mount.
	dir, err := os.OpenFile(dest, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY, 0)
	if err != nil {
		return err
	}
	defer dir.Close()
	const want = os.ModeSetgid | 0o770
	if err := dir.Chmod(want); err != nil {
		return err
	}
	info, err := dir.Stat()
	if err != nil {
		return err
	}
	if info.Mode()&(os.ModeSetgid|os.ModePerm) != want {
		return fmt.Errorf("%s does not support required setgid mode 2770", dest)
	}
	return nil
}

// PreflightExportDirWritable ensures the scheduled-export destination directory
// exists and is writable by the current process user, returning an actionable
// error if not (Elevarq/Signals#882).
//
// The scheduled exporter writes each per-database ZIP by creating a temp file
// in dest and renaming it into place (SE-R012). Over a root-owned bind mount
// the non-root Signals runtime identity (customer-selected, default uid 10001
// — RID-R001) cannot create that temp file, so the export fails at
// runtime with "create temp: ... permission denied" — fail-loud but LATE (the
// first delivery), with no startup signal. This mirrors the data-directory
// preflight (PreflightWritable) for the local export destination: it is called
// at the config-validate phase BEFORE the collector/exporter starts, so a
// non-writable export directory fails fast at boot with the real cause and the
// fix, naming the current uid. It applies only to a LOCAL directory
// destination — it is never called for an s3:// destination.
//
// Unlike PreflightWritable (which only probes an existing data directory), this
// first `mkdir -p`s dest: the export destination is a plain output directory
// Signals owns, and self-provisioning a missing path is the expected
// convenience (#882). It still probes ACTUAL writability by creating and
// removing a temp file (mode-bit inspection is unreliable under mounts/ACLs).
func PreflightExportDirWritable(dest string) error {
	if err := EnsureExportDir(dest); err != nil {
		return fmt.Errorf("export_dest directory %s could not be created by the Signals runtime "+
			"identity (uid %d): %w — grant access via the share group (`chgrp <share-gid> %s && "+
			"chmod 2770 %s` + run Signals with group_add <share-gid>), or chown it to uid %d, or "+
			"use a named volume; K8s: securityContext.fsGroup", dest, os.Getuid(), err, dest, dest, os.Getuid())
	}

	info, err := os.Stat(dest)
	if err != nil {
		return fmt.Errorf("export_dest directory %s is not accessible: %w", dest, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("export_dest %s is not a directory", dest)
	}

	probe, err := os.CreateTemp(dest, ".signals-export-writecheck-*")
	if err != nil {
		// RID-R006 (#1036): name the ACTUAL runtime identity; lead with the
		// share-group remedy (the #1014 shared-storage contract).
		return fmt.Errorf("export_dest directory %s is not writable by the Signals runtime "+
			"identity (uid %d) — grant access via the share group (`chgrp <share-gid> %s && "+
			"chmod 2770 %s` + run Signals with group_add <share-gid>), or chown it to uid %d, or "+
			"use a named volume; K8s: securityContext.fsGroup", dest, os.Getuid(), dest, dest, os.Getuid())
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return nil
}

// DB wraps a sql.DB with Elevarq Signals-specific operations.
type DB struct {
	sql *sql.DB

	// consistencyMu serialises exports against destructive retention
	// writes (R110). Exports take RLock for their whole read sequence;
	// retention DELETEs take Lock. Collection commits are not gated
	// here — they only add rows, so an export reading "old state"
	// before a commit remains internally consistent.
	consistencyMu sync.RWMutex

	// afterResultsDeleteHook, when non-nil, is invoked by the retention
	// delete helpers between the query_results delete and the
	// query_runs delete, INSIDE the transaction. It exists only for
	// failure-injection tests (#327 / FC-23): returning an error from
	// the hook proves the transaction rolls BOTH deletes back, so a
	// mid-prune failure can never orphan a success run. It is nil in
	// production.
	afterResultsDeleteHook func() error
}

// LockExports acquires the read lock that protects an export's full read
// sequence from concurrent retention DELETEs (R110). Returns the release
// func; callers must `defer release()`.
func (d *DB) LockExports() func() {
	d.consistencyMu.RLock()
	return d.consistencyMu.RUnlock
}

// LockRetention acquires the exclusive write lock for destructive
// retention writes (R110). Returns the release func; callers must
// `defer release()`.
func (d *DB) LockRetention() func() {
	d.consistencyMu.Lock()
	return d.consistencyMu.Unlock
}

// Open creates or opens the SQLite database at path.
func Open(path string, wal bool) (*DB, error) {
	dsn := path + "?_busy_timeout=5000&_foreign_keys=on"
	if wal {
		dsn += "&_journal_mode=WAL"
	}

	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %s: %w", path, err)
	}
	sqlDB.SetMaxOpenConns(1)

	// Enable WAL via pragma as well (some drivers need this). SQLite defers
	// opening the file until the first statement, so a non-writable data
	// directory surfaces here as CANTOPEN (14) — "unable to open database
	// file". WAL is only the operation in progress, not the cause; name the
	// real cause (path + directory writability) so operators don't chase the
	// wrong lead (Elevarq/Signals#473).
	if wal {
		if _, err := sqlDB.Exec("PRAGMA journal_mode=WAL"); err != nil {
			sqlDB.Close()
			if strings.Contains(err.Error(), "unable to open database file") {
				return nil, fmt.Errorf("cannot open database at %s (uid %d) — the data "+
					"directory %s is not writable; mount a writable volume (chart: "+
					"persistence + fsGroup; docker: grant the runtime identity access via the share "+
					"group or chown the mount to it): %w", path, os.Getuid(), filepath.Dir(path), err)
			}
			return nil, fmt.Errorf("enable WAL at %s: %w", path, err)
		}
	} else if !isMemoryDB(path) {
		// SQLite defers file creation to the first statement; without WAL
		// there is no PRAGMA above, so force the file into existence with a
		// trivial write pragma. Then the chmod below can set 0600 on it.
		// An in-memory DB has no file, so this is skipped for it.
		if _, err := sqlDB.Exec("PRAGMA user_version"); err != nil {
			sqlDB.Close()
			if strings.Contains(err.Error(), "unable to open database file") {
				return nil, fmt.Errorf("cannot open database at %s (uid %d) — the data "+
					"directory %s is not writable; mount a writable volume (chart: "+
					"persistence + fsGroup; docker: grant the runtime identity access via the share "+
					"group or chown the mount to it): %w", path, os.Getuid(), filepath.Dir(path), err)
			}
			return nil, fmt.Errorf("initialize database at %s: %w", path, err)
		}
	}

	// #864 (SAR-R001): the snapshot store holds moderately-sensitive
	// metadata (schema DDL, catalog stats, SQL text). SQLite creates the
	// db file and its WAL/SHM sidecars at the driver default (umask-derived,
	// typically 0644/0664), leaving them group/world readable on a shared
	// volume. Tighten to 0600. The main db file must be present now (the
	// pragma above opened it), so a chmod failure there is loud; the
	// sidecars may not exist yet (created on first WAL write), so a missing
	// sidecar is not an error. An in-memory DB has no on-disk file, so file
	// permissions do not apply and the whole block is skipped.
	if !isMemoryDB(path) {
		if err := os.Chmod(path, 0o600); err != nil {
			sqlDB.Close()
			return nil, fmt.Errorf("restrict permissions on database %s: %w", path, err)
		}
		for _, sidecar := range []string{path + "-wal", path + "-shm"} {
			if cerr := os.Chmod(sidecar, 0o600); cerr != nil && !os.IsNotExist(cerr) {
				sqlDB.Close()
				return nil, fmt.Errorf("restrict permissions on database sidecar %s: %w", sidecar, cerr)
			}
		}
	}

	return &DB{sql: sqlDB}, nil
}

// isMemoryDB reports whether path addresses an in-memory SQLite database,
// which has no on-disk file to force-create or chmod (SAR-R001 applies only
// to file-backed stores). Covers the bare ":memory:" form and the URI forms
// carrying mode=memory / ":memory:".
func isMemoryDB(path string) bool {
	return path == ":memory:" ||
		strings.Contains(path, "mode=memory") ||
		strings.Contains(path, ":memory:")
}

// Close closes the underlying database.
func (d *DB) Close() error {
	return d.sql.Close()
}

// SQL returns the underlying *sql.DB for advanced use.
func (d *DB) SQL() *sql.DB {
	return d.sql
}

// Migrate runs all embedded SQL migrations in order.
func (d *DB) Migrate() error {
	// Create migration tracking table.
	if _, err := d.sql.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		filename TEXT PRIMARY KEY,
		applied_at TEXT NOT NULL
	)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	// Forward-only / no-downgrade guard (Elevarq/Signals#502,
	// specifications/store-schema-version.md). Before applying any migration
	// or using the store, refuse to run if the ledger records a migration
	// this binary does not ship — that means a NEWER binary already migrated
	// this store forward, and operating it with this (older) binary would be
	// silent undefined behavior against a schema we do not fully understand
	// (INV-SCHEMA-01). The check is a read-only inspection of the ledger; on
	// refusal nothing is applied, mutated, recreated, or discarded
	// (R-SCHEMA-04 / INV-SCHEMA-02). A legacy/unversioned or empty-ledger
	// store yields no unknown rows and is adopted by the forward path below
	// (R-SCHEMA-05).
	if err := d.checkNotNewer(); err != nil {
		return err
	}

	entries, err := fs.ReadDir(migrationsFS, migrationsDir)
	if err != nil {
		return fmt.Errorf("read migrations dir: %w", err)
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	// Snapshot the ledger once so the forward-apply loop can consult
	// cross-branch equivalents (R-SCHEMA-08) as well as exact matches.
	ledger, err := d.ledgerSet()
	if err != nil {
		return err
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		name := entry.Name()

		if _, done := ledger[name]; done {
			continue
		}

		// R-SCHEMA-08 reconcile: a prior release line already applied this
		// migration's DDL under a different ordinal (e.g. the production
		// 007_cycle_outcome_last_error.sql == embedded 008). The columns
		// already exist, so re-running the DDL would fail with a duplicate
		// column. Record the embedded filename ledger-only (no DDL) so the
		// ledger converges to this binary's identity without mutating schema.
		if priorEquivalentApplied(name, ledger) {
			slog.Info("reconciling cross-branch migration (ledger-only, DDL already applied under an equivalent)", "file", name)
			if err := d.recordMigrationReconciled(name); err != nil {
				return err
			}
			ledger[name] = struct{}{}
			continue
		}

		data, err := fs.ReadFile(migrationsFS, migrationsDir+"/"+name)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}

		slog.Info("applying migration", "file", name)
		if err := d.applyMigration(name, string(data)); err != nil {
			return err
		}
		ledger[name] = struct{}{}
	}

	return nil
}

// ledgerSet reads the schema_migrations ledger into a set of recorded
// filenames. The ledger table is ensured to exist by the caller (Migrate).
func (d *DB) ledgerSet() (map[string]struct{}, error) {
	rows, err := d.sql.Query("SELECT filename FROM schema_migrations")
	if err != nil {
		return nil, fmt.Errorf("read schema_migrations ledger: %w", err)
	}
	defer rows.Close()

	set := map[string]struct{}{}
	for rows.Next() {
		var filename string
		if err := rows.Scan(&filename); err != nil {
			return nil, fmt.Errorf("scan schema_migrations ledger: %w", err)
		}
		set[filename] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate schema_migrations ledger: %w", err)
	}
	return set, nil
}

// recordMigrationReconciled records an embedded migration as applied WITHOUT
// running its DDL — used only when a cross-branch equivalent already applied the
// same change (R-SCHEMA-08). The insert is transactional and idempotent
// (INSERT OR IGNORE on the filename primary key) so an interrupted/re-run
// upgrade cannot half-record or duplicate it. It never touches the equivalent's
// historical ledger row (non-destructive, INV-SCHEMA-02/06).
func (d *DB) recordMigrationReconciled(filename string) error {
	if _, err := d.sql.Exec(
		"INSERT OR IGNORE INTO schema_migrations (filename, applied_at) VALUES (?, ?)",
		filename, time.Now().UTC().Format(time.RFC3339),
	); err != nil {
		return fmt.Errorf("reconcile migration %s: %w", filename, err)
	}
	return nil
}

// applyMigration runs a single migration file inside a transaction.
// Both the DDL statements and the schema_migrations insert are committed atomically.
func (d *DB) applyMigration(filename, sql string) error {
	tx, err := d.sql.Begin()
	if err != nil {
		return fmt.Errorf("begin migration %s: %w", filename, err)
	}
	defer tx.Rollback()

	if _, err := tx.Exec(sql); err != nil {
		return fmt.Errorf("apply migration %s: %w", filename, err)
	}

	if _, err := tx.Exec(
		"INSERT INTO schema_migrations (filename, applied_at) VALUES (?, ?)",
		filename, time.Now().UTC().Format(time.RFC3339),
	); err != nil {
		return fmt.Errorf("record migration %s: %w", filename, err)
	}

	return tx.Commit()
}

// ApplyMigrationSQL exposes applyMigration for testing.
func (d *DB) ApplyMigrationSQL(filename, sql string) error {
	return d.applyMigration(filename, sql)
}

// --- Meta CRUD ---

func (d *DB) GetMeta(key string) (string, error) {
	var val string
	err := d.sql.QueryRow("SELECT value FROM meta WHERE key = ?", key).Scan(&val)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return val, err
}

func (d *DB) SetMeta(key, value string) error {
	_, err := d.sql.Exec(
		"INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
		key, value,
	)
	return err
}

// EnsureInstanceID returns the instance ID, generating one if it doesn't exist.
func (d *DB) EnsureInstanceID() (string, error) {
	id, err := d.GetMeta("instance_id")
	if err != nil {
		return "", err
	}
	if id != "" {
		return id, nil
	}

	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate instance id: %w", err)
	}
	id = hex.EncodeToString(b)
	if err := d.SetMeta("instance_id", id); err != nil {
		return "", err
	}
	slog.Info("generated instance ID", "id", id)
	return id, nil
}

// --- Events ---

func (d *DB) InsertEvent(eventType, detail string) error {
	_, err := d.sql.Exec(
		"INSERT INTO events (timestamp, event_type, detail) VALUES (?, ?, ?)",
		time.Now().UTC().Format(time.RFC3339), eventType, detail,
	)
	return err
}

// InsertTargetEvent inserts an event scoped to a specific target.
func (d *DB) InsertTargetEvent(targetID int64, eventType, detail string) error {
	_, err := d.sql.Exec(
		"INSERT INTO events (timestamp, event_type, detail, target_id) VALUES (?, ?, ?, ?)",
		time.Now().UTC().Format(time.RFC3339), eventType, detail, targetID,
	)
	return err
}

// --- Targets ---

type Target struct {
	ID         int64
	Name       string
	Host       string
	Port       int
	DBName     string
	Username   string
	SSLMode    string
	SecretType string
	SecretRef  string
	Enabled    bool
	CreatedAt  string
	UpdatedAt  string
}

func (d *DB) UpsertTarget(name string, host string, port int, dbname string, username string, sslmode string, secretType string, secretRef string, enabled bool) (int64, error) {
	now := time.Now().UTC().Format(time.RFC3339)
	if _, err := d.sql.Exec(`
		INSERT INTO targets (name, dsn_hash, host, port, dbname, username, sslmode, secret_type, secret_ref, enabled, created_at, updated_at)
		VALUES (?, '', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(name) DO UPDATE SET
			host=excluded.host, port=excluded.port, dbname=excluded.dbname, username=excluded.username,
			sslmode=excluded.sslmode, secret_type=excluded.secret_type, secret_ref=excluded.secret_ref,
			enabled=excluded.enabled, updated_at=excluded.updated_at`,
		name, host, port, dbname, username, sslmode, secretType, secretRef, enabled, now, now,
	); err != nil {
		return 0, err
	}

	// R089: always SELECT the canonical id by name. SQLite's
	// `last_insert_rowid()` (Go's `Result.LastInsertId()`) is
	// unreliable for INSERT...ON CONFLICT...DO UPDATE: when the
	// DO UPDATE branch fires, SQLite reserves an AUTOINCREMENT id
	// for the INSERT branch, "wastes" it, but still returns it
	// from last_insert_rowid(). Trusting that wasted id and using
	// it as the snapshot's `target_id` is the v0.3.x bug that
	// produced 1,337 orphaned target_ids in a 17-hour daemon run.
	//
	// The SELECT below always returns the real `targets.id` — the
	// only reliable identity for the upserted row.
	var id int64
	if err := d.sql.QueryRow("SELECT id FROM targets WHERE name = ?", name).Scan(&id); err != nil {
		return 0, err
	}
	return id, nil
}

// ReconcileEnabledTargets sets `targets.enabled` to match the given set
// of currently-enabled target names (R109). Rows named in the list are
// enabled (1); every other existing row is soft-disabled (0). Snapshots
// are never deleted — disabled targets' history remains reachable via
// the `--all` export selector. Idempotent; only rows whose state
// actually changes are touched (so `updated_at` is not churned).
//
// Called on startup and on every reload so the lazy per-collection
// UpsertTarget (which runs only for enabled targets) cannot leave a
// disabled or removed target stuck at enabled=1.
func (d *DB) ReconcileEnabledTargets(enabledNames []string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	if len(enabledNames) == 0 {
		// No enabled targets in config — soft-disable everything.
		_, err := d.sql.Exec("UPDATE targets SET enabled = 0, updated_at = ? WHERE enabled = 1", now)
		return err
	}
	placeholders := strings.Repeat("?,", len(enabledNames))
	placeholders = placeholders[:len(placeholders)-1]
	args := make([]any, 0, len(enabledNames)+1)
	args = append(args, now)
	for _, n := range enabledNames {
		args = append(args, n)
	}
	// Soft-disable rows not in the enabled set.
	if _, err := d.sql.Exec(
		"UPDATE targets SET enabled = 0, updated_at = ? WHERE enabled = 1 AND name NOT IN ("+placeholders+")",
		args...,
	); err != nil {
		return err
	}
	// Re-enable rows in the set that were previously disabled.
	if _, err := d.sql.Exec(
		"UPDATE targets SET enabled = 1, updated_at = ? WHERE enabled = 0 AND name IN ("+placeholders+")",
		args...,
	); err != nil {
		return err
	}
	return nil
}

func (d *DB) GetTargets() ([]Target, error) {
	rows, err := d.sql.Query(`SELECT id, name, host, port, dbname, username, sslmode, secret_type, secret_ref, enabled, created_at, updated_at
		FROM targets ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var targets []Target
	for rows.Next() {
		var t Target
		if err := rows.Scan(&t.ID, &t.Name, &t.Host, &t.Port, &t.DBName, &t.Username, &t.SSLMode, &t.SecretType, &t.SecretRef, &t.Enabled, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, err
		}
		targets = append(targets, t)
	}
	return targets, rows.Err()
}

// --- Cycle outcomes (SIGNALS-R126) ---

// CycleOutcome is the durable record of a target's most recent
// collection-cycle outcome. It carries metadata only — target name,
// status, a bounded failure category, an operator-facing reason code,
// a REDACTED failure message, and a timestamp — never a credential,
// DSN, host, or secret (INV-SIGNALS-07). It exists so an export can
// distinguish "last collection failed: <category>" from "no collection
// has run yet" (SIGNALS-R125), closing the FC-05 false-clean gap, and
// so `/status` can surface the real (redacted) last error per target
// (SIGNALS-R128, #681).
type CycleOutcome struct {
	TargetName string
	Status     string // "success" | "partial" | "failed"
	Category   string // bounded metric failure category; empty on success/partial
	ReasonCode string // FailureReasonCode (operator taxonomy); empty on success/partial
	Message    string // REDACTED real error text; empty on success/partial
	UpdatedAt  string // RFC3339
}

// RecordCycleOutcome upserts the most-recent cycle outcome for a target
// (SIGNALS-R126 / SIGNALS-R128). A failed cycle records status="failed",
// a bounded metric category, an operator-facing reasonCode, and the
// REDACTED real error message; a successful/partial cycle records that
// status and clears category/reasonCode/message, so the row always
// reflects the LAST outcome and a later success clears an earlier
// failure marker.
//
// category MUST be one of the bounded, secret-free metric categories
// (connect_error, safety_check, version_unsupported, timeout_setup,
// persistence, internal) or empty. reasonCode MUST be a
// metrics.FailureReasonCode wire string or empty. message MUST already
// be REDACTED by the caller (collector.RedactDSN) — this method never
// redacts; callers never pass a raw, un-redacted DSN-bearing string
// (INV-SIGNALS-07).
func (d *DB) RecordCycleOutcome(targetName, status, category, reasonCode, message string) error {
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := d.sql.Exec(`
		INSERT INTO target_cycle_outcomes (target_name, status, category, reason_code, message, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(target_name) DO UPDATE SET
			status=excluded.status, category=excluded.category,
			reason_code=excluded.reason_code, message=excluded.message,
			updated_at=excluded.updated_at`,
		targetName, status, category, reasonCode, message, now,
	)
	return err
}

// GetCycleOutcomes returns the most-recent cycle outcome for every
// target that has run at least one cycle, ordered by target name for
// deterministic output (SIGNALS-R126).
func (d *DB) GetCycleOutcomes() ([]CycleOutcome, error) {
	rows, err := d.sql.Query(
		"SELECT target_name, status, category, reason_code, message, updated_at FROM target_cycle_outcomes ORDER BY target_name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var outcomes []CycleOutcome
	for rows.Next() {
		var o CycleOutcome
		if err := rows.Scan(&o.TargetName, &o.Status, &o.Category, &o.ReasonCode, &o.Message, &o.UpdatedAt); err != nil {
			return nil, err
		}
		outcomes = append(outcomes, o)
	}
	return outcomes, rows.Err()
}

// GetCycleOutcome returns the most-recent cycle outcome for a single
// target by name (SIGNALS-R128). The bool is false when no cycle has
// ever run for that target. Used by `/status` to surface a per-target
// last_error without scanning every target's row.
func (d *DB) GetCycleOutcome(targetName string) (CycleOutcome, bool, error) {
	var o CycleOutcome
	err := d.sql.QueryRow(
		"SELECT target_name, status, category, reason_code, message, updated_at FROM target_cycle_outcomes WHERE target_name = ?",
		targetName,
	).Scan(&o.TargetName, &o.Status, &o.Category, &o.ReasonCode, &o.Message, &o.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return CycleOutcome{}, false, nil
	}
	if err != nil {
		return CycleOutcome{}, false, err
	}
	return o, true, nil
}

// --- Circuit state (#455) ---

// CircuitState is the persisted, rehydratable state of one target's
// circuit breaker (only open/paused circuits are stored; closed is the
// absence of a row).
type CircuitState struct {
	TargetName string
	State      string // "open" | "paused"
	Since      string // RFC3339 transition timestamp
	Reason     string // operator pause reason (paused only)
	Actor      string // operator pause actor (paused only)
}

// UpsertCircuitState records a target's non-closed circuit state so it
// survives a daemon restart (#455).
func (d *DB) UpsertCircuitState(targetName, state, since, reason, actor, updatedAt string) error {
	_, err := d.sql.Exec(
		`INSERT INTO circuit_state (target_name, state, since, reason, actor, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?)
		 ON CONFLICT(target_name) DO UPDATE SET
		   state=excluded.state, since=excluded.since,
		   reason=excluded.reason, actor=excluded.actor,
		   updated_at=excluded.updated_at`,
		targetName, state, since, reason, actor, updatedAt)
	return err
}

// DeleteCircuitState removes a target's persisted circuit state, used on
// the transition back to closed (#455).
func (d *DB) DeleteCircuitState(targetName string) error {
	_, err := d.sql.Exec("DELETE FROM circuit_state WHERE target_name = ?", targetName)
	return err
}

// GetCircuitStates returns every persisted (open/paused) circuit state,
// consulted once at startup to rehydrate the circuit manager (#455).
func (d *DB) GetCircuitStates() ([]CircuitState, error) {
	rows, err := d.sql.Query(
		"SELECT target_name, state, since, reason, actor FROM circuit_state ORDER BY target_name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var states []CircuitState
	for rows.Next() {
		var s CircuitState
		if err := rows.Scan(&s.TargetName, &s.State, &s.Since, &s.Reason, &s.Actor); err != nil {
			return nil, err
		}
		states = append(states, s)
	}
	return states, rows.Err()
}

// --- Snapshots ---

type Snapshot struct {
	ID          string
	TargetID    int64
	CollectedAt string
	PGVersion   string
	// Engine is the engine identity that produced this snapshot
	// (engine-identity.md, EID-R003). Empty normalizes to "postgresql"
	// on write via snapshotEngine, so the column is never empty and
	// legacy rows (migration 007 default) read as "postgresql"
	// (INV-EID-01).
	Engine    string
	Payload   json.RawMessage
	SizeBytes int
	// Source identity captured at collection time (#716 / F10, R094.1).
	// Immutable per snapshot — unlike the mutable `targets` row keyed by
	// TargetID — so historical evidence keeps its collection-time identity
	// even after the target name is retargeted. Empty on pre-#716 snapshots
	// (the exporter then falls back to the current targets row).
	SourceHost string
	SourcePort int
	SourceDB   string
	SourceUser string
	// Collection-time policy provenance captured at insert (#729 / A3, CTP).
	// Tri-state: a non-nil value is the unsafe-role / high-sensitivity policy
	// in effect WHEN THIS SNAPSHOT WAS COLLECTED; nil means UNKNOWN (a pre-#729
	// snapshot that predates the column — never invented). Immutable per
	// snapshot, so an export can describe included history honestly instead of
	// stamping the current exporter's policy onto older evidence.
	CollectUnsafeMode      *bool
	CollectHighSensitivity *bool
	// Extensions is the immutable collection-time observed extension inventory
	// (name → version) of the server this snapshot was collected from — the
	// `SELECT extname, extversion FROM pg_extension` discovery probe (#915,
	// MKR-R010). Nil/empty on an engine with no extension concept, none
	// installed, or a legacy snapshot predating the column (persisted as the
	// empty string, read back as nil — never invented). The exporter surfaces it
	// as metadata.json's `extensions` object.
	Extensions map[string]string
}

// snapshotColumns is the canonical SELECT column order consumed by
// scanSnapshot. Any snapshot query that feeds scanSnapshot MUST select exactly
// these columns in this order.
const snapshotColumns = "id, target_id, collected_at, pg_version, engine, payload, size_bytes, source_host, source_port, source_db, source_user, collect_unsafe_mode, collect_high_sensitivity, extensions"

// rowScanner abstracts *sql.Row and *sql.Rows for snapshot scanning.
type rowScanner interface {
	Scan(dest ...any) error
}

// nbPtr maps a nullable SQL bool to the tri-state *bool used for
// collection-time policy provenance: NULL -> nil (unknown), else &value.
func nbPtr(nb sql.NullBool) *bool {
	if !nb.Valid {
		return nil
	}
	v := nb.Bool
	return &v
}

// scanSnapshot reads one snapshot row in snapshotColumns order, mapping the
// nullable collection-policy columns to tri-state *bool (nil = unknown, #729).
func scanSnapshot(sc rowScanner) (Snapshot, error) {
	var s Snapshot
	var payload []byte
	var cu, ch sql.NullBool
	var extensions string
	if err := sc.Scan(&s.ID, &s.TargetID, &s.CollectedAt, &s.PGVersion, &s.Engine, &payload, &s.SizeBytes,
		&s.SourceHost, &s.SourcePort, &s.SourceDB, &s.SourceUser, &cu, &ch, &extensions); err != nil {
		return Snapshot{}, err
	}
	s.Payload = json.RawMessage(payload)
	s.CollectUnsafeMode = nbPtr(cu)
	s.CollectHighSensitivity = nbPtr(ch)
	s.Extensions = decodeExtensions(extensions)
	return s, nil
}

// encodeExtensions serializes the observed extension inventory to the column's
// TEXT form: the empty string for an absent/empty observation (so legacy rows
// and extension-less engines store nothing), else a canonical JSON object
// (#915, MKR-R010).
func encodeExtensions(m map[string]string) string {
	if len(m) == 0 {
		return ""
	}
	b, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return string(b)
}

// decodeExtensions reverses encodeExtensions: the empty string (legacy/absent)
// reads back as nil — never an invented empty-but-present map — so callers can
// distinguish "no observation recorded" honestly.
func decodeExtensions(s string) map[string]string {
	if s == "" {
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		return nil
	}
	return m
}

// boolToNull maps a tri-state *bool to a nullable SQL bool for insertion.
func boolToNull(b *bool) sql.NullBool {
	if b == nil {
		return sql.NullBool{}
	}
	return sql.NullBool{Bool: *b, Valid: true}
}

// snapshotEngine normalizes an empty engine to the PostgreSQL default
// (INV-EID-01) so an empty identity is never persisted or surfaced.
func snapshotEngine(e string) string {
	if e == "" {
		return "postgresql"
	}
	return e
}

func (d *DB) InsertSnapshot(s Snapshot) error {
	_, err := d.sql.Exec(
		"INSERT INTO snapshots (id, target_id, collected_at, pg_version, engine, payload, size_bytes, source_host, source_port, source_db, source_user, collect_unsafe_mode, collect_high_sensitivity, extensions) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		s.ID, s.TargetID, s.CollectedAt, s.PGVersion, snapshotEngine(s.Engine), string(s.Payload), s.SizeBytes, s.SourceHost, s.SourcePort, s.SourceDB, s.SourceUser, boolToNull(s.CollectUnsafeMode), boolToNull(s.CollectHighSensitivity), encodeExtensions(s.Extensions),
	)
	return err
}

// canonicalSinceBound normalizes an RFC3339 lower-bound (inclusive `>=`) to the
// canonical UTC second-resolution text that `collected_at` is stored in, so
// lexical SQLite comparison equals instant comparison (#720 / F09 / MTE-R010).
// Timezone offsets collapse to `Z`; a sub-second instant rounds UP to the next
// whole second — the smallest stored second that is still `>=` the requested
// instant — so a stored second strictly before the bound is not wrongly
// included. Empty or unparseable input is returned unchanged (the API rejects
// invalid RFC3339 before the store is reached; this is defensive).
func canonicalSinceBound(s string) string {
	if s == "" {
		return s
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	u := t.UTC()
	if u.Nanosecond() > 0 {
		u = u.Truncate(time.Second).Add(time.Second)
	}
	return u.Format(time.RFC3339)
}

// canonicalUntilBound normalizes an RFC3339 upper-bound (inclusive `<=`) to the
// canonical UTC second-resolution text. Offsets collapse to `Z`; a sub-second
// instant truncates DOWN to the whole second — the largest stored second still
// `<=` the requested instant — so an exactly-equal whole-second stored
// timestamp is included even when `until` carries fractional seconds. Empty or
// unparseable input is returned unchanged.
func canonicalUntilBound(s string) string {
	if s == "" {
		return s
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	return t.UTC().Truncate(time.Second).Format(time.RFC3339)
}

func (d *DB) GetSnapshotsByTarget(targetID int64, since, until string) ([]Snapshot, error) {
	since, until = canonicalSinceBound(since), canonicalUntilBound(until)
	query := "SELECT " + snapshotColumns + " FROM snapshots WHERE target_id = ?"
	args := []any{targetID}
	if since != "" {
		query += " AND collected_at >= ?"
		args = append(args, since)
	}
	if until != "" {
		query += " AND collected_at <= ?"
		args = append(args, until)
	}
	query += " ORDER BY collected_at"

	rows, err := d.sql.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var snaps []Snapshot
	for rows.Next() {
		s, err := scanSnapshot(rows)
		if err != nil {
			return nil, err
		}
		snaps = append(snaps, s)
	}
	return snaps, rows.Err()
}

func (d *DB) GetAllSnapshots(since, until string) ([]Snapshot, error) {
	since, until = canonicalSinceBound(since), canonicalUntilBound(until)
	query := "SELECT " + snapshotColumns + " FROM snapshots WHERE 1=1"
	var args []any
	if since != "" {
		query += " AND collected_at >= ?"
		args = append(args, since)
	}
	if until != "" {
		query += " AND collected_at <= ?"
		args = append(args, until)
	}
	query += " ORDER BY collected_at"

	rows, err := d.sql.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var snaps []Snapshot
	for rows.Next() {
		s, err := scanSnapshot(rows)
		if err != nil {
			return nil, err
		}
		snaps = append(snaps, s)
	}
	return snaps, rows.Err()
}

func (d *DB) CountSnapshots() (int, error) {
	var count int
	err := d.sql.QueryRow("SELECT COUNT(*) FROM snapshots").Scan(&count)
	return count, err
}

// SizeBytes returns the on-disk size of the SQLite store in bytes,
// computed from the page count and page size (#443). This counts the
// live database file; the WAL is checkpointed on VACUUM so after a
// retention/VACUUM pass this reflects reclaimed space.
func (d *DB) SizeBytes() (int64, error) {
	var pageCount, pageSize int64
	if err := d.sql.QueryRow("PRAGMA page_count").Scan(&pageCount); err != nil {
		return 0, fmt.Errorf("page_count: %w", err)
	}
	if err := d.sql.QueryRow("PRAGMA page_size").Scan(&pageSize); err != nil {
		return 0, fmt.Errorf("page_size: %w", err)
	}
	return pageCount * pageSize, nil
}

// Vacuum runs VACUUM to reclaim space freed by retention DELETEs (#443).
// SQLite never shrinks the file on its own, so without this the store
// grows monotonically even under active retention. VACUUM rewrites the
// database file and cannot run inside a transaction; callers invoke it
// after the retention prune, outside the per-DELETE transactions. A
// SQLITE_BUSY (another writer holds the file) is returned to the caller,
// which logs and retries on the next retention pass rather than failing
// the collection cycle.
func (d *DB) Vacuum() error {
	if _, err := d.sql.Exec("VACUUM"); err != nil {
		return fmt.Errorf("vacuum: %w", err)
	}
	return nil
}

// GetSnapshotByID returns the snapshot with the given id, or nil if
// no row matches. Used by the export builder for the --snapshot-id
// selector (R085); a nil return is the producer-side signal for
// FC-08 (translated to HTTP 404 by the API layer / non-zero
// `signalsctl` exit).
func (d *DB) GetSnapshotByID(id string) (*Snapshot, error) {
	s, err := scanSnapshot(d.sql.QueryRow(
		"SELECT "+snapshotColumns+" FROM snapshots WHERE id = ?",
		id,
	))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// GetLatestSnapshotsPerTarget returns one row per distinct target —
// the row with the largest `collected_at` for that target_id. Used
// by the R084 default export scope when no target filter is set.
// Result is ordered by target_id ascending so the export's
// snapshots.ndjson output is deterministic across calls.
//
// R090: the explicit `JOIN targets` filters out orphan
// `snapshots.target_id` values that don't reference an existing
// row in the targets table. This is defense-in-depth against
// pre-R089 stores that accumulated drift; orphans remain
// accessible via the `--all` selector for forensic exports.
func (d *DB) GetLatestSnapshotsPerTarget() ([]Snapshot, error) {
	const q = `
		SELECT s.id, s.target_id, s.collected_at, s.pg_version, s.engine, s.payload, s.size_bytes, s.source_host, s.source_port, s.source_db, s.source_user, s.collect_unsafe_mode, s.collect_high_sensitivity, s.extensions
		FROM snapshots s
		JOIN targets t ON t.id = s.target_id AND t.enabled = 1
		JOIN (
			SELECT target_id, MAX(collected_at) AS max_at
			FROM snapshots
			GROUP BY target_id
		) latest ON latest.target_id = s.target_id AND latest.max_at = s.collected_at
		ORDER BY s.target_id ASC, s.id ASC`
	rows, err := d.sql.Query(q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	// In the rare case two cycles for the same target landed at the
	// same `collected_at`, the JOIN above returns multiple rows for
	// that target. The id-tiebreak in ORDER BY keeps the result
	// deterministic; the caller (export builder) treats the first
	// row per target_id as canonical.
	var snaps []Snapshot
	seen := map[int64]bool{}
	for rows.Next() {
		s, err := scanSnapshot(rows)
		if err != nil {
			return nil, err
		}
		if seen[s.TargetID] {
			continue
		}
		seen[s.TargetID] = true
		snaps = append(snaps, s)
	}
	return snaps, rows.Err()
}

// GetLatestSnapshotForTarget returns the snapshot with the largest
// `collected_at` for the given target_id, or nil if the target has
// no completed snapshot yet. Used by the R084 default scope when
// `--target-id` narrows the export to a single target.
//
// R090: the explicit `JOIN targets` ensures that requesting
// `--target-id` for an id that does not exist in the targets table
// (i.e., an orphan id from a pre-R089 store) returns no rows. The
// operator can fall back to `--all --target-id=<orphan>` to recover
// forensic visibility into corrupt history.
func (d *DB) GetLatestSnapshotForTarget(targetID int64) (*Snapshot, error) {
	s, err := scanSnapshot(d.sql.QueryRow(
		`SELECT s.id, s.target_id, s.collected_at, s.pg_version, s.engine, s.payload, s.size_bytes, s.source_host, s.source_port, s.source_db, s.source_user, s.collect_unsafe_mode, s.collect_high_sensitivity, s.extensions
		 FROM snapshots s
		 JOIN targets t ON t.id = s.target_id AND t.enabled = 1
		 WHERE s.target_id = ?
		 ORDER BY s.collected_at DESC, s.id DESC LIMIT 1`,
		targetID,
	))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// GetLatestSnapshotTimeByTargetName returns the most recent
// `collected_at` for the target whose configured name matches.
// Returns (zeroTime, false, nil) when the target exists but has no
// completed snapshot yet (R091's first-cycle case) or when the
// target name is unknown.
//
// The query JOINs `targets` so orphaned `snapshots.target_id`
// values from a pre-R089 store are filtered out (R090
// defense-in-depth carried into this code path). Snapshots that
// reference a non-existent target row are not "completed
// snapshots" for the purposes of R091's interval check.
//
// Used by the collector (R091) to decide whether to skip a target
// because its min_snapshot_interval has not elapsed.
func (d *DB) GetLatestSnapshotTimeByTargetName(name string) (time.Time, bool, error) {
	var collectedAt string
	err := d.sql.QueryRow(
		`SELECT s.collected_at
		 FROM snapshots s
		 JOIN targets t ON t.id = s.target_id
		 WHERE t.name = ?
		 ORDER BY s.collected_at DESC, s.id DESC
		 LIMIT 1`,
		name,
	).Scan(&collectedAt)
	if err == sql.ErrNoRows {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	t, perr := time.Parse(time.RFC3339, collectedAt)
	if perr != nil {
		return time.Time{}, false, fmt.Errorf("parse collected_at %q: %w", collectedAt, perr)
	}
	return t, true, nil
}

// GetQueryRunsBySnapshotIDs returns every query_run whose
// snapshot_id is in the given set. Used by the export builder once
// the snapshot scope has been resolved (R084/R085). The empty input
// returns nil so the caller can write a zero-length
// query_runs.ndjson without an extra branch.
func (d *DB) GetQueryRunsBySnapshotIDs(ids []string) ([]QueryRun, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	placeholders := strings.Repeat("?,", len(ids))
	placeholders = placeholders[:len(placeholders)-1] // drop trailing comma
	q := `SELECT id, target_id, snapshot_id, query_id, collected_at, pg_version, duration_ms, row_count, error, created_at, status, reason
	      FROM query_runs WHERE snapshot_id IN (` + placeholders + `) ORDER BY collected_at, id`
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := d.sql.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var runs []QueryRun
	for rows.Next() {
		var r QueryRun
		if err := rows.Scan(
			&r.ID, &r.TargetID, &r.SnapshotID, &r.QueryID,
			&r.CollectedAt, &r.PGVersion, &r.DurationMS, &r.RowCount,
			&r.Error, &r.CreatedAt, &r.Status, &r.Reason,
		); err != nil {
			return nil, err
		}
		runs = append(runs, r)
	}
	return runs, rows.Err()
}

// GetLatestRunsPerCollector returns the most recent run of each
// collector — the `query_runs` row with the largest `collected_at`
// per distinct `(target_id, query_id)` — for every active target.
// This is the R084 default export scope: it guarantees the export
// carries the latest run of every collector regardless of cadence,
// instead of only the collectors that were due in the single most
// recent snapshot. Passing targetID > 0 narrows the result to one
// target (the `--target-id` default scope).
//
// R090: the explicit `JOIN targets` filters out runs whose target_id
// does not reference an existing row in `targets`, matching the orphan
// defence the legacy snapshot-scope helpers carry.
func (d *DB) GetLatestRunsPerCollector(targetID int64) ([]QueryRun, error) {
	// R094.1 / #1041: a target ID survives a name reuse. Anchor each
	// enabled target to the newest snapshot's captured source and engine
	// BEFORE ranking runs. A changed connection without a matching latest
	// snapshot has no current data. Legacy snapshots with no captured
	// source can only match each other (manual export compatibility).
	// Materialize just the source keys once per target, never the payloads.
	// SQLite CROSS JOIN fixes the loop order. Start with those sources,
	// then probe runs by snapshot ID, avoiding a scan of every target
	// per scheduled ZIP or every run of one target per snapshot.
	const q = `
		WITH current_source AS MATERIALIZED (
			SELECT n.target_id, n.source_host, n.source_port, n.source_db, n.source_user,
			       COALESCE(NULLIF(n.engine, ''), 'postgresql') AS engine
			FROM targets t
			JOIN snapshots n ON n.id = (
				SELECT id FROM snapshots WHERE target_id = t.id
				ORDER BY collected_at DESC, id DESC LIMIT 1
			)
			WHERE t.enabled = 1 AND (? <= 0 OR t.id = ?)
			  AND ( (n.source_host, n.source_port, n.source_db, n.source_user)
			        = (t.host, t.port, t.dbname, t.username)
			     OR (n.source_host, n.source_port, n.source_db, n.source_user)
			        = ('', 0, '', '') )
		), ranked AS (
			SELECT r.id, ROW_NUMBER() OVER (
				PARTITION BY r.target_id, r.query_id
				ORDER BY r.collected_at DESC, r.id DESC
			) AS rn
			FROM current_source c
			CROSS JOIN snapshots s ON s.target_id = c.target_id
			 AND (s.source_host, s.source_port, s.source_db, s.source_user)
			   = (c.source_host, c.source_port, c.source_db, c.source_user)
			 AND COALESCE(NULLIF(s.engine, ''), 'postgresql') = c.engine
			CROSS JOIN query_runs r INDEXED BY idx_query_runs_snapshot
			  ON r.snapshot_id = s.id AND r.target_id = s.target_id
		)
		SELECT r.id, r.target_id, r.snapshot_id, r.query_id, r.collected_at,
		       r.pg_version, r.duration_ms, r.row_count, r.error, r.created_at,
		       r.status, r.reason
		FROM ranked CROSS JOIN query_runs r ON r.id = ranked.id
		WHERE ranked.rn = 1
		ORDER BY r.target_id, r.query_id, r.id`
	return d.scanQueryRuns(q, targetID, targetID)
}

// GetSnapshotsByIDs returns the snapshot rows for the given IDs,
// ordered by (target_id, id) for deterministic export output. Used by
// the R084 default scope to materialise the snapshots that the
// latest-per-collector runs belong to. Unknown IDs are silently
// omitted (the caller derived the IDs from existing runs, so a missing
// row would indicate out-of-band deletion, handled upstream).
func (d *DB) GetSnapshotsByIDs(ids []string) ([]Snapshot, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	placeholders := strings.Repeat("?,", len(ids))
	placeholders = placeholders[:len(placeholders)-1]
	q := `SELECT ` + snapshotColumns + `
	      FROM snapshots WHERE id IN (` + placeholders + `)
	      ORDER BY target_id ASC, id ASC`
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := d.sql.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var snaps []Snapshot
	for rows.Next() {
		s, err := scanSnapshot(rows)
		if err != nil {
			return nil, err
		}
		snaps = append(snaps, s)
	}
	return snaps, rows.Err()
}

func (d *DB) DeleteSnapshotsOlderThan(before string) (int64, error) {
	res, err := d.sql.Exec("DELETE FROM snapshots WHERE collected_at < ?", before)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DeleteEventsOlderThan prunes audit `events` rows whose timestamp is strictly
// before `before` (an RFC3339 cutoff), returning the number deleted (#726 /
// F19). Events are the audit log (collection succeeded/failed, pause/resume,
// reloads) and are DISTINCT from diagnostic snapshot/run retention — without
// this the table grew unbounded over the daemon's lifetime. The DELETE uses the
// `idx_events_time` index on `timestamp`; a single statement is atomic in
// SQLite, so recent incident evidence inside the window is preserved.
func (d *DB) DeleteEventsOlderThan(before string) (int64, error) {
	res, err := d.sql.Exec("DELETE FROM events WHERE timestamp < ?", before)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// --- Query Catalog ---

type QueryCatalogRow struct {
	QueryID        string
	Category       string
	ResultKind     string
	RetentionClass string
	RegisteredAt   string
}

func (d *DB) UpsertQueryCatalog(row QueryCatalogRow) error {
	_, err := d.sql.Exec(`
		INSERT INTO query_catalog (query_id, category, result_kind, retention_class, registered_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(query_id) DO UPDATE SET
			category=excluded.category, result_kind=excluded.result_kind,
			retention_class=excluded.retention_class`,
		row.QueryID, row.Category, row.ResultKind, row.RetentionClass, row.RegisteredAt,
	)
	return err
}

func (d *DB) GetQueryCatalog() ([]QueryCatalogRow, error) {
	rows, err := d.sql.Query("SELECT query_id, category, result_kind, retention_class, registered_at FROM query_catalog ORDER BY query_id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []QueryCatalogRow
	for rows.Next() {
		var r QueryCatalogRow
		if err := rows.Scan(&r.QueryID, &r.Category, &r.ResultKind, &r.RetentionClass, &r.RegisteredAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// --- Query Runs + Results ---

type QueryRun struct {
	ID          string
	TargetID    int64
	SnapshotID  string
	QueryID     string
	CollectedAt string
	PGVersion   string
	DurationMS  int
	RowCount    int
	Error       string
	CreatedAt   string
	// Status is one of "success", "failed", "skipped". Skipped runs have
	// Error empty and Reason populated (e.g. "config_disabled").
	Status string
	Reason string
}

type QueryResult struct {
	RunID      string
	Payload    []byte
	Compressed bool
	SizeBytes  int
}

func (d *DB) InsertQueryRunBatch(runs []QueryRun, results []QueryResult) error {
	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := insertRunsAndResults(tx, runs, results); err != nil {
		return err
	}
	return tx.Commit()
}

// InsertCollectionAtomic persists one collection cycle's snapshot, query
// runs, and query results inside a single transaction (R077). If any step
// fails the entire cycle is rolled back so partial state — e.g. a snapshot
// without its query runs, or runs without their result payloads — never
// becomes observable to readers or exports.
func (d *DB) InsertCollectionAtomic(snapshot Snapshot, runs []QueryRun, results []QueryResult) error {
	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(
		"INSERT INTO snapshots (id, target_id, collected_at, pg_version, engine, payload, size_bytes, source_host, source_port, source_db, source_user, collect_unsafe_mode, collect_high_sensitivity, extensions) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		snapshot.ID, snapshot.TargetID, snapshot.CollectedAt, snapshot.PGVersion, snapshotEngine(snapshot.Engine), string(snapshot.Payload), snapshot.SizeBytes,
		snapshot.SourceHost, snapshot.SourcePort, snapshot.SourceDB, snapshot.SourceUser,
		boolToNull(snapshot.CollectUnsafeMode), boolToNull(snapshot.CollectHighSensitivity), encodeExtensions(snapshot.Extensions),
	); err != nil {
		return fmt.Errorf("insert snapshot: %w", err)
	}

	if err := insertRunsAndResults(tx, runs, results); err != nil {
		return err
	}

	return tx.Commit()
}

// insertRunsAndResults shares the prepared-statement loop between the
// legacy batch insert and the atomic full-cycle insert.
func insertRunsAndResults(tx *sql.Tx, runs []QueryRun, results []QueryResult) error {
	if len(runs) == 0 && len(results) == 0 {
		return nil
	}

	runStmt, err := tx.Prepare(`INSERT INTO query_runs
		(id, target_id, snapshot_id, query_id, collected_at, pg_version, duration_ms, row_count, error, created_at, status, reason)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer runStmt.Close()

	resStmt, err := tx.Prepare(`INSERT INTO query_results (run_id, payload, compressed, size_bytes) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer resStmt.Close()

	for _, r := range runs {
		status := r.Status
		if status == "" {
			if r.Error != "" {
				status = "failed"
			} else {
				status = "success"
			}
		}
		if _, err := runStmt.Exec(r.ID, r.TargetID, r.SnapshotID, r.QueryID, r.CollectedAt, r.PGVersion, r.DurationMS, r.RowCount, r.Error, r.CreatedAt, status, r.Reason); err != nil {
			return fmt.Errorf("insert run %s: %w", r.ID, err)
		}
	}

	for _, res := range results {
		comp := 0
		if res.Compressed {
			comp = 1
		}
		if _, err := resStmt.Exec(res.RunID, res.Payload, comp, res.SizeBytes); err != nil {
			return fmt.Errorf("insert result %s: %w", res.RunID, err)
		}
	}

	return nil
}

func (d *DB) GetAllQueryRuns(since, until string) ([]QueryRun, error) {
	since, until = canonicalSinceBound(since), canonicalUntilBound(until)
	query := "SELECT id, target_id, snapshot_id, query_id, collected_at, pg_version, duration_ms, row_count, error, created_at, status, reason FROM query_runs WHERE 1=1"
	var args []any
	if since != "" {
		query += " AND collected_at >= ?"
		args = append(args, since)
	}
	if until != "" {
		query += " AND collected_at <= ?"
		args = append(args, until)
	}
	query += " ORDER BY collected_at"
	return d.scanQueryRuns(query, args...)
}

// GetQueryRunsByTarget returns query runs filtered by target ID and
// optional time range (MTE-R001).
func (d *DB) GetQueryRunsByTarget(targetID int64, since, until string) ([]QueryRun, error) {
	since, until = canonicalSinceBound(since), canonicalUntilBound(until)
	query := "SELECT id, target_id, snapshot_id, query_id, collected_at, pg_version, duration_ms, row_count, error, created_at, status, reason FROM query_runs WHERE target_id = ?"
	args := []any{targetID}
	if since != "" {
		query += " AND collected_at >= ?"
		args = append(args, since)
	}
	if until != "" {
		query += " AND collected_at <= ?"
		args = append(args, until)
	}
	query += " ORDER BY collected_at"
	return d.scanQueryRuns(query, args...)
}

// GetTargetName returns the name for a target ID, or empty string.
func (d *DB) GetTargetName(targetID int64) (string, error) {
	var name string
	err := d.sql.QueryRow("SELECT name FROM targets WHERE id = ?", targetID).Scan(&name)
	if err != nil {
		return "", err
	}
	return name, nil
}

// TargetIdentity carries connection identity for a target row in an
// export-safe form: no secret reference, no sslmode, no auth material.
// Returned by GetTargetIdentity for R094 metadata.json embedding.
type TargetIdentity struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	DBName   string `json:"dbname"`
	Username string `json:"username"`
}

// GetTargetIdentity returns the host/port/dbname/username for a target
// ID. Returns sql.ErrNoRows when the target_id does not resolve (the
// R090 orphan case) — callers distinguish via errors.Is. Deliberately
// excludes secret_type, secret_ref, and sslmode — those are auth
// material, not connection identity (INV-SIGNALS-07, R094).
//
// Value return (not pointer) matches the sibling style of
// GetTargetName(int64) (string, error). The struct is small and
// immutable from the reader's perspective.
func (d *DB) GetTargetIdentity(targetID int64) (TargetIdentity, error) {
	var t TargetIdentity
	err := d.sql.QueryRow(
		"SELECT host, port, dbname, username FROM targets WHERE id = ?",
		targetID,
	).Scan(&t.Host, &t.Port, &t.DBName, &t.Username)
	if err != nil {
		return TargetIdentity{}, err
	}
	return t, nil
}

func (d *DB) scanQueryRuns(query string, args ...any) ([]QueryRun, error) {
	rows, err := d.sql.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []QueryRun
	for rows.Next() {
		var r QueryRun
		if err := rows.Scan(&r.ID, &r.TargetID, &r.SnapshotID, &r.QueryID, &r.CollectedAt, &r.PGVersion, &r.DurationMS, &r.RowCount, &r.Error, &r.CreatedAt, &r.Status, &r.Reason); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (d *DB) GetQueryResultByRunID(runID string) (*QueryResult, error) {
	row := d.sql.QueryRow("SELECT run_id, payload, compressed, size_bytes FROM query_results WHERE run_id = ?", runID)
	var res QueryResult
	var comp int
	err := row.Scan(&res.RunID, &res.Payload, &comp, &res.SizeBytes)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	res.Compressed = comp == 1
	return &res, nil
}

// DeleteQueryRunsOlderThan (legacy flat cutoff) prunes every
// query_run collected before `before`, together with its query_results
// payload.
//
// The two deletes run inside ONE SQLite transaction so they commit
// together or not at all (INV-SNAP-STATUS-PAYLOAD, FC-23, #327).
// query_results has an FK to query_runs (migration 003) WITHOUT
// ON DELETE CASCADE, so the payload must be deleted first; wrapping
// both in a transaction guarantees that a failure, crash, or lock
// error after the payload delete rolls the payload delete back too —
// a success run can never be left without its joinable payload (the
// #312 orphaned-success failure reached from the retention path).
func (d *DB) DeleteQueryRunsOlderThan(before string) (int64, error) {
	tx, err := d.sql.Begin()
	if err != nil {
		return 0, fmt.Errorf("begin retention delete: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op once committed; on the error path the deferred rollback is the safety net.

	// Delete results first (FK dependency).
	if _, err := tx.Exec(`DELETE FROM query_results WHERE run_id IN
		(SELECT id FROM query_runs WHERE collected_at < ?)`, before); err != nil {
		return 0, err
	}
	if d.afterResultsDeleteHook != nil {
		if err := d.afterResultsDeleteHook(); err != nil {
			return 0, err
		}
	}
	res, err := tx.Exec("DELETE FROM query_runs WHERE collected_at < ?", before)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit retention delete: %w", err)
	}
	return n, nil
}

// DeleteQueryRunsOlderThanByClass (R099) prunes query_runs whose
// owning collector's retention_class matches `class` (`short` /
// `medium` / `long`) and that are older than `before`. The
// retention_class is looked up via the `query_catalog` table.
//
// Snapshot rows are NOT touched here — they're pruned separately
// by DeleteSnapshotsOlderThan with the max-class cutoff so a
// snapshot stays alive as long as ANY class is still interested in
// its data.
func (d *DB) DeleteQueryRunsOlderThanByClass(class, before string) (int64, error) {
	// Both deletes run inside ONE SQLite transaction so the payload
	// delete and the run delete commit together or roll back together
	// (INV-SNAP-STATUS-PAYLOAD, FC-23, #327). See DeleteQueryRunsOlderThan
	// for the atomicity rationale — this is the per-class production path
	// and carries the same guarantee.
	tx, err := d.sql.Begin()
	if err != nil {
		return 0, fmt.Errorf("begin retention delete: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op once committed; on the error path the deferred rollback is the safety net.

	if _, err := tx.Exec(`
		DELETE FROM query_results
		WHERE run_id IN (
			SELECT qr.id
			FROM query_runs qr
			JOIN query_catalog qc ON qr.query_id = qc.query_id
			WHERE qc.retention_class = ? AND qr.collected_at < ?
		)`, class, before); err != nil {
		return 0, err
	}
	if d.afterResultsDeleteHook != nil {
		if err := d.afterResultsDeleteHook(); err != nil {
			return 0, err
		}
	}
	res, err := tx.Exec(`
		DELETE FROM query_runs
		WHERE query_id IN (SELECT query_id FROM query_catalog WHERE retention_class = ?)
		  AND collected_at < ?`, class, before)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit retention delete: %w", err)
	}
	return n, nil
}

// GetLastRunTimes returns the most recent successful collected_at per
// query_id for a target. Only status='success' rows advance cadence.
//
// Skipped runs (config_disabled / version_unsupported / extension_missing)
// and failed runs MUST NOT count: cadence is meant to throttle re-attempts
// of *successful* collection. A skipped or failed run that bumped the
// timestamp would defer the next legitimate attempt by a full cadence
// window, masking transient failures and gating misconfigurations
// behind invisible delays. post-0.3.1 H-003.
//
// Legacy fallback: pre-status-column rows where status is empty are
// counted only when error is empty too — preserves cadence behaviour
// against databases that never ran the post-0.2 migration.
func (d *DB) GetLastRunTimes(targetID int64) (map[string]time.Time, error) {
	rows, err := d.sql.Query(
		`SELECT query_id, MAX(collected_at) FROM query_runs
		 WHERE target_id = ?
		   AND (status = 'success' OR (status = '' AND error = ''))
		 GROUP BY query_id`, targetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]time.Time)
	for rows.Next() {
		var qid, ts string
		if err := rows.Scan(&qid, &ts); err != nil {
			return nil, err
		}
		t, err := time.Parse(time.RFC3339, ts)
		if err != nil {
			continue
		}
		out[qid] = t
	}
	return out, rows.Err()
}

// GetTargetLastCollected returns the most recent collected_at timestamp for the given target,
// checking both snapshots and query_runs tables. Returns empty string if none found.
func (d *DB) GetTargetLastCollected(targetID int64) string {
	var ts string
	// Check snapshots first.
	_ = d.sql.QueryRow(
		"SELECT collected_at FROM snapshots WHERE target_id = ? ORDER BY collected_at DESC LIMIT 1",
		targetID,
	).Scan(&ts)
	// Check query_runs for a potentially newer timestamp.
	var qrTS string
	_ = d.sql.QueryRow(
		"SELECT collected_at FROM query_runs WHERE target_id = ? ORDER BY collected_at DESC LIMIT 1",
		targetID,
	).Scan(&qrTS)
	if qrTS > ts {
		ts = qrTS
	}
	return ts
}
