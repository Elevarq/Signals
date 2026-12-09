// Copyright (c) 2026 Scantr LLC. All rights reserved.
// Elevarq is a trade name of Scantr LLC.
// This file is part of Elevarq Signals. Use is governed by the
// commercial license at LICENSE in the repository root.

package db

import (
	"path/filepath"
	"testing"
)

// Mandatory populated-store upgrade acceptance to v2.0.0-beta.4 (recovery
// requirement D). Every shipped release line is upgraded from a POPULATED store
// to the beta.4 embedded migration set and must preserve all operational data
// with no data loss, no duplicate migration, and no migration failure.
//
// Ledger shapes (verified against the release tags):
//   - v1.9.0 == v2.0.0-beta.2 == v2.0.0-beta.3  (main line): 001..006 +
//     007_cycle_outcome_last_error + 008_snapshot_source_identity +
//     009_snapshot_collection_policy.
//   - v2.0.0-beta.1 (== beta.4 embedded): 001..006 + 007_snapshot_engine +
//     008_cycle_outcome_last_error + 009_snapshot_source_identity +
//     010_snapshot_collection_policy.
// The three main-line migrations are byte-identical DDL to beta.4's renumbered
// 008/009/010 (migration_equivalents.go), so a main-line store is reconciled
// ledger-only, NOT re-ALTERed, while the genuinely-new 007_snapshot_engine is
// applied.

type ledgerEntry struct{ ledgerName, ddlFile string }

func base6Ledger() []ledgerEntry {
	return []ledgerEntry{
		{"001_initial.sql", "001_initial.sql"},
		{"002_target_metadata.sql", "002_target_metadata.sql"},
		{"003_query_results.sql", "003_query_results.sql"},
		{"004_query_run_status.sql", "004_query_run_status.sql"},
		{"005_target_cycle_outcomes.sql", "005_target_cycle_outcomes.sql"},
		{"006_circuit_state.sql", "006_circuit_state.sql"},
	}
}

// mainLineLedger is the v1.9.0 / beta.2 / beta.3 ledger: main's filenames for
// the three renumbered migrations, executing the byte-identical embedded DDL.
func mainLineLedger() []ledgerEntry {
	return append(base6Ledger(),
		ledgerEntry{"007_cycle_outcome_last_error.sql", "008_cycle_outcome_last_error.sql"},
		ledgerEntry{"008_snapshot_source_identity.sql", "009_snapshot_source_identity.sql"},
		ledgerEntry{"009_snapshot_collection_policy.sql", "010_snapshot_collection_policy.sql"},
	)
}

// beta1Ledger is the v2.0.0-beta.1 ledger — identical to the beta.4 embedded set.
func beta1Ledger() []ledgerEntry {
	return append(base6Ledger(),
		ledgerEntry{"007_snapshot_engine.sql", "007_snapshot_engine.sql"},
		ledgerEntry{"008_cycle_outcome_last_error.sql", "008_cycle_outcome_last_error.sql"},
		ledgerEntry{"009_snapshot_source_identity.sql", "009_snapshot_source_identity.sql"},
		ledgerEntry{"010_snapshot_collection_policy.sql", "010_snapshot_collection_policy.sql"},
	)
}

// seededState captures the operational data written to a pre-upgrade store so
// the test can assert byte-for-byte preservation after the upgrade.
type seededState struct {
	path       string
	instanceID string
	targetName string
	secretRef  string
	snapshotID string
	sourceHost string
	eventCount int
}

// seedPopulatedStore builds a populated store at the given release ledger and
// returns it plus the expected post-upgrade state. The store is left OPEN.
func seedPopulatedStore(t *testing.T, name string, ledger []ledgerEntry) (*DB, seededState) {
	t.Helper()
	path := filepath.Join(t.TempDir(), name+".db")
	store, err := Open(path, false)
	if err != nil {
		t.Fatalf("[%s] Open: %v", name, err)
	}
	if _, err := store.SQL().Exec(`CREATE TABLE schema_migrations (
		filename TEXT PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		t.Fatalf("[%s] seed ledger table: %v", name, err)
	}
	for _, e := range ledger {
		ddl, err := migrationsFS.ReadFile(migrationsDir + "/" + e.ddlFile)
		if err != nil {
			t.Fatalf("[%s] read DDL %s: %v", name, e.ddlFile, err)
		}
		if err := store.ApplyMigrationSQL(e.ledgerName, string(ddl)); err != nil {
			t.Fatalf("[%s] apply %s: %v", name, e.ledgerName, err)
		}
	}

	ts := "2026-12-01T00:00:00Z"
	st := seededState{
		path: path, targetName: "prod-db-" + name, secretRef: "arn:aws:secretsmanager:jkl/" + name,
		snapshotID: "01SNAP" + name, sourceHost: "db." + name + ".internal", eventCount: 1,
	}
	// Registered target with a credential REFERENCE (no secret value stored).
	if _, err := store.SQL().Exec(
		`INSERT INTO targets (name, dsn_hash, enabled, created_at, updated_at, host, port, dbname, username, sslmode, secret_type, secret_ref)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		st.targetName, "dsnhash", 1, ts, ts, st.sourceHost, 5432, "appdb", "signals_ro", "verify-full", "SECRET_STORE", st.secretRef,
	); err != nil {
		t.Fatalf("[%s] seed target: %v", name, err)
	}
	var targetID int64
	if err := store.SQL().QueryRow("SELECT id FROM targets WHERE name = ?", st.targetName).Scan(&targetID); err != nil {
		t.Fatalf("[%s] read target id: %v", name, err)
	}
	// Collection history: a snapshot with captured source identity (#716).
	if _, err := store.SQL().Exec(
		`INSERT INTO snapshots (id, target_id, collected_at, pg_version, payload, size_bytes, source_host, source_port, source_db, source_user)
		 VALUES (?,?,?,?,?,?,?,?,?,?)`,
		st.snapshotID, targetID, ts, "16.2", `{"collectors":1}`, 16, st.sourceHost, 5432, "appdb", "signals_ro",
	); err != nil {
		t.Fatalf("[%s] seed snapshot: %v", name, err)
	}
	// Audit event.
	if _, err := store.SQL().Exec(
		`INSERT INTO events (timestamp, event_type, detail) VALUES (?,?,?)`,
		ts, "collection_completed", "findings=7",
	); err != nil {
		t.Fatalf("[%s] seed event: %v", name, err)
	}
	// Instance identity must survive the upgrade.
	id, err := store.EnsureInstanceID()
	if err != nil {
		t.Fatalf("[%s] EnsureInstanceID: %v", name, err)
	}
	st.instanceID = id
	return store, st
}

// assertPreservedAndMigrated runs the beta.4 Migrate on an open populated store
// and verifies success, schema convergence, and full data preservation.
func assertPreservedAndMigrated(t *testing.T, name string, store *DB, st seededState) {
	t.Helper()

	if err := store.Migrate(); err != nil {
		t.Fatalf("[%s] beta.4 Migrate must succeed (no SchemaNewerError, no duplicate column), got: %v", name, err)
	}

	// Schema converged: the genuinely-new engine column exists exactly once
	// (columnExists fails the test on a duplicate ADD COLUMN), and the
	// reconciled columns are present without duplication.
	if !columnExists(t, store, "snapshots", "engine") {
		t.Errorf("[%s] snapshots.engine missing after upgrade (007_snapshot_engine not applied)", name)
	}
	if !columnExists(t, store, "snapshots", "source_host") {
		t.Errorf("[%s] snapshots.source_host missing/duplicated after upgrade", name)
	}
	if !columnExists(t, store, "target_cycle_outcomes", "reason_code") {
		t.Errorf("[%s] target_cycle_outcomes.reason_code missing/duplicated after upgrade", name)
	}

	// Ledger converged to the full embedded (beta.4) set.
	have := map[string]bool{}
	for _, f := range ledgerFilenames(t, store) {
		have[f] = true
	}
	for _, want := range MigrationFilenames() {
		if !have[want] {
			t.Errorf("[%s] ledger missing embedded migration %q after upgrade", name, want)
		}
	}

	// Data preserved byte-for-byte.
	if id, _ := store.GetMeta("instance_id"); id != st.instanceID {
		t.Errorf("[%s] instance id changed: got %q want %q", name, id, st.instanceID)
	}
	var secretRef string
	if err := store.SQL().QueryRow("SELECT secret_ref FROM targets WHERE name = ?", st.targetName).Scan(&secretRef); err != nil {
		t.Errorf("[%s] registered target lost after upgrade: %v", name, err)
	} else if secretRef != st.secretRef {
		t.Errorf("[%s] target credential reference changed: got %q want %q", name, secretRef, st.secretRef)
	}
	var sourceHost string
	if err := store.SQL().QueryRow("SELECT source_host FROM snapshots WHERE id = ?", st.snapshotID).Scan(&sourceHost); err != nil {
		t.Errorf("[%s] collection history (snapshot) lost after upgrade: %v", name, err)
	} else if sourceHost != st.sourceHost {
		t.Errorf("[%s] snapshot source identity changed: got %q want %q", name, sourceHost, st.sourceHost)
	}
	var eventCount int
	if err := store.SQL().QueryRow("SELECT COUNT(*) FROM events").Scan(&eventCount); err != nil || eventCount < st.eventCount {
		t.Errorf("[%s] audit history lost: count=%d want>=%d err=%v", name, eventCount, st.eventCount, err)
	}

	// Idempotency: a second Migrate is a no-op (interrupted-upgrade re-entry).
	before := ledgerFilenames(t, store)
	if err := store.Migrate(); err != nil {
		t.Fatalf("[%s] second Migrate (idempotent) failed: %v", name, err)
	}
	after := ledgerFilenames(t, store)
	if len(before) != len(after) {
		t.Errorf("[%s] ledger changed on idempotent re-run: %d -> %d", name, len(before), len(after))
	}

	// Restart safety: reopen the on-disk store and Migrate again — clean, data intact.
	if err := store.Close(); err != nil {
		t.Fatalf("[%s] close: %v", name, err)
	}
	reopened, err := Open(st.path, false)
	if err != nil {
		t.Fatalf("[%s] reopen after restart: %v", name, err)
	}
	defer func() { _ = reopened.Close() }()
	if err := reopened.Migrate(); err != nil {
		t.Fatalf("[%s] Migrate after restart must be clean: %v", name, err)
	}
	if id, _ := reopened.GetMeta("instance_id"); id != st.instanceID {
		t.Errorf("[%s] instance id not stable across restart: got %q want %q", name, id, st.instanceID)
	}
}

// TestUpgradeAcceptance_AllReleaseLines covers 1.9.0/beta.1/beta.2/beta.3 -> beta.4.
func TestUpgradeAcceptance_AllReleaseLines(t *testing.T) {
	cases := []struct {
		name   string
		ledger []ledgerEntry
	}{
		{"v1_9_0", mainLineLedger()},
		{"v2_0_0_beta_1", beta1Ledger()},
		{"v2_0_0_beta_2", mainLineLedger()},
		{"v2_0_0_beta_3", mainLineLedger()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store, st := seedPopulatedStore(t, tc.name, tc.ledger)
			assertPreservedAndMigrated(t, tc.name, store, st)
		})
	}
}

// TestUpgradeAcceptance_CleanBeta4 covers a clean beta.4 install: an empty store
// migrates to the full embedded set and is immediately usable.
func TestUpgradeAcceptance_CleanBeta4(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "clean.db"), false)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = store.Close() }()
	if err := store.Migrate(); err != nil {
		t.Fatalf("clean beta.4 Migrate failed: %v", err)
	}
	have := map[string]bool{}
	for _, f := range ledgerFilenames(t, store) {
		have[f] = true
	}
	for _, want := range MigrationFilenames() {
		if !have[want] {
			t.Errorf("clean install ledger missing %q", want)
		}
	}
	if !columnExists(t, store, "snapshots", "engine") {
		t.Error("clean install missing snapshots.engine")
	}
	if _, err := store.EnsureInstanceID(); err != nil {
		t.Errorf("clean store not usable: %v", err)
	}
	// Idempotent on a clean store too.
	if err := store.Migrate(); err != nil {
		t.Fatalf("clean re-Migrate not idempotent: %v", err)
	}
}
