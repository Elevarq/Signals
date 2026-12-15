package tests

import (
	"encoding/json"
	"testing"

	"github.com/elevarq/signals/internal/db"
	"github.com/elevarq/signals/internal/export"
)

// SE-R017 / SE-AC-9 (#865): the scheduled/on-collect per-target export must
// emit a SINGLE-snapshot artifact — exactly one distinct snapshot_id in
// query_runs.ndjson and snapshot_count==1 — while preserving the full
// latest-per-collector coverage, so the Analyzer inbox analyzes it instead of
// classifying it `history_only` (RDP-R055: distinct snapshot_id count > 1 ->
// multi-snapshot -> stages 4..8 skipped).

// seedMixedCadenceOneTarget models one target whose collectors run on
// different cadences: collector X ran in both an older and a newer cycle
// (newest in snap-N); collector Y last ran only in the OLDER cycle (snap-O)
// because its cadence had not fired since. The R084 latest-per-collector
// scope therefore draws from TWO snapshots — the exact multi-snapshot shape
// #865 is about.
func seedMixedCadenceOneTarget(t *testing.T, store *db.DB) {
	t.Helper()
	id, err := store.UpsertTarget("localdb", "host-a", 5432, "postgres", "elevarq", "disable", "NONE", "", true)
	if err != nil {
		t.Fatalf("UpsertTarget: %v", err)
	}
	if id != 1 {
		t.Fatalf("first UpsertTarget returned id=%d, want 1", id)
	}

	snapOld := db.Snapshot{ID: "snap-O", TargetID: 1,
		SourceHost: "host-a", SourcePort: 5432, SourceDB: "postgres", SourceUser: "elevarq",
		CollectedAt: "2026-04-25T10:00:00Z", PGVersion: "PostgreSQL 19.0", Payload: json.RawMessage(`{}`)}
	snapNew := db.Snapshot{ID: "snap-N", TargetID: 1,
		SourceHost: "host-a", SourcePort: 5432, SourceDB: "postgres", SourceUser: "elevarq",
		CollectedAt: "2026-04-25T12:00:00Z", PGVersion: "PostgreSQL 19.0", Payload: json.RawMessage(`{}`)}

	mkRun := func(snap db.Snapshot, queryID string) (db.QueryRun, db.QueryResult) {
		run := db.QueryRun{
			ID:          "run-" + snap.ID + "-" + queryID,
			TargetID:    1,
			SnapshotID:  snap.ID,
			QueryID:     queryID,
			CollectedAt: snap.CollectedAt,
			PGVersion:   snap.PGVersion,
			CreatedAt:   snap.CollectedAt,
			Status:      "success",
		}
		res := db.QueryResult{
			RunID:     run.ID,
			Payload:   []byte("{\"k\":\"v\"}\n"),
			SizeBytes: 10,
		}
		return run, res
	}

	// Older cycle: collectors X and Y both ran.
	rX0, resX0 := mkRun(snapOld, "pg_settings_v1")
	rY0, resY0 := mkRun(snapOld, "pg_stat_statements_v1")
	if err := store.InsertCollectionAtomic(snapOld, []db.QueryRun{rX0, rY0}, []db.QueryResult{resX0, resY0}); err != nil {
		t.Fatalf("insert old cycle: %v", err)
	}

	// Newer cycle: only collector X ran again (Y's cadence did not fire), so
	// Y's latest run still belongs to the OLDER snapshot.
	rX1, resX1 := mkRun(snapNew, "pg_settings_v1")
	if err := store.InsertCollectionAtomic(snapNew, []db.QueryRun{rX1}, []db.QueryResult{resX1}); err != nil {
		t.Fatalf("insert new cycle: %v", err)
	}
}

func distinctCount(ss []string) int {
	seen := map[string]bool{}
	for _, s := range ss {
		seen[s] = true
	}
	return len(seen)
}

// TestExportCollapse_DefaultScopeIsMultiSnapshot is the pre-condition: the
// bare default scope spans both snapshots (the bug #865 reports).
func TestExportCollapse_DefaultScopeIsMultiSnapshot(t *testing.T) {
	store := openTestDB(t)
	seedMixedCadenceOneTarget(t, store)

	_, zr, err := buildExportZIPWithOpts(t, store, export.Options{TargetID: 1})
	if err != nil {
		t.Fatalf("WriteTo default: %v", err)
	}
	sids := readZipNDJSONField(t, zr, "query_runs.ndjson", "snapshot_id")
	if got := distinctCount(sids); got <= 1 {
		t.Fatalf("precondition: default scope should span >1 snapshot_id, got %d (%v)", got, sids)
	}
}

// TestExportCollapse_SingleSnapshotArtifact is the fix: CollapseToLatestSnapshot
// yields exactly one distinct snapshot_id, snapshot_count==1, ingest_mode
// analyze, and still carries BOTH collectors' latest run (no coverage loss).
func TestExportCollapse_SingleSnapshotArtifact(t *testing.T) {
	store := openTestDB(t)
	seedMixedCadenceOneTarget(t, store)

	_, zr, err := buildExportZIPWithOpts(t, store, export.Options{TargetID: 1, CollapseToLatestSnapshot: true})
	if err != nil {
		t.Fatalf("WriteTo collapse: %v", err)
	}

	// SE-R017: exactly one distinct snapshot_id in query_runs.ndjson (the
	// Analyzer's authoritative multi-snapshot signal, RDP-R055).
	sids := readZipNDJSONField(t, zr, "query_runs.ndjson", "snapshot_id")
	if got := distinctCount(sids); got != 1 {
		t.Fatalf("collapsed export query_runs.ndjson distinct snapshot_id = %d, want 1 (%v)", got, sids)
	}
	// The single id is the NEWEST snapshot.
	if sids[0] != "snap-N" {
		t.Errorf("collapsed snapshot_id = %q, want the newest snap-N", sids[0])
	}

	// snapshots.ndjson carries exactly the one newest snapshot.
	snapIDs := readZipNDJSONField(t, zr, "snapshots.ndjson", "id")
	if len(snapIDs) != 1 || snapIDs[0] != "snap-N" {
		t.Errorf("collapsed snapshots.ndjson = %v, want [snap-N]", snapIDs)
	}

	// metadata.json: snapshot_count==1, ingest_mode analyze.
	meta := readZipFileJSON(t, zr, "metadata.json")
	if got := int(meta["snapshot_count"].(float64)); got != 1 {
		t.Errorf("metadata.snapshot_count = %d, want 1", got)
	}
	if got := meta["ingest_mode"]; got != "analyze" {
		t.Errorf("metadata.ingest_mode = %v, want analyze", got)
	}

	// No coverage lost: both collectors' latest runs are present.
	queryIDs := readZipNDJSONField(t, zr, "query_runs.ndjson", "query_id")
	haveX, haveY := false, false
	for _, q := range queryIDs {
		switch q {
		case "pg_settings_v1":
			haveX = true
		case "pg_stat_statements_v1":
			haveY = true
		}
	}
	if !haveX || !haveY {
		t.Errorf("collapsed export dropped a collector: pg_settings_v1=%v pg_stat_statements_v1=%v (query_ids=%v)", haveX, haveY, queryIDs)
	}
	// Exactly two runs (one per collector) — collector X's NEWEST run only.
	if len(queryIDs) != 2 {
		t.Errorf("collapsed export run count = %d, want 2 (latest run per collector)", len(queryIDs))
	}
}
