package tests

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/clickhouse"
	"github.com/elevarq/signals/internal/collector"
	"github.com/elevarq/signals/internal/db"
	"github.com/elevarq/signals/internal/export"
)

// Deterministic serialization proof for a ClickHouse engine snapshot: persist via
// InsertCollectionAtomic + export through the PRODUCTION exporter, then reconcile
// with the shared verifier. Proves the engine-keyed reporting seam (M3) + the
// CatalogFor registry hold for engine=clickhouse — metadata engine/version, no
// foreign PostgreSQL collector, collected==persisted==exported. This is
// serialization coverage. The live fixture separately verifies real collections.
func TestClickHouseExportSerializationReconciles(t *testing.T) {
	if err := qualifyClickHouseFixture(t, ""); err != nil {
		t.Fatalf("clickhouse export reconciliation failed: %v", err)
	}
}

func TestClickHouseDefaultQualificationRejectsUnredactedSQL(t *testing.T) {
	for _, id := range []string{"clickhouse_query_log_v1", "clickhouse_query_thread_log_v1"} {
		t.Run(id, func(t *testing.T) {
			err := qualifyClickHouseFixture(t, id)
			if err == nil || !strings.Contains(err.Error(), "redaction breach") {
				t.Fatalf("unredacted query should fail default qualification: %v", err)
			}
			if strings.Contains(err.Error(), "sentinel") {
				t.Error("verification error disclosed query content")
			}
		})
	}
}

func qualifyClickHouseFixture(t *testing.T, unredactedCollector string) error {
	t.Helper()
	store := openTestDB(t)
	targetID, err := store.UpsertTarget("clickhouse-dev", "127.0.0.1", 9000, "app", "signals_ro", "disable", "none", "", true)
	if err != nil {
		t.Fatalf("UpsertTarget: %v", err)
	}

	cat := clickhouse.Catalog()
	if len(cat) == 0 {
		t.Fatal("CatalogFor(clickhouse) is empty")
	}
	snapID := "01TESTSNAPSHOTCLICKHOUSE01"
	snap := db.Snapshot{
		ID: snapID, TargetID: targetID, CollectedAt: "2026-10-24T00:00:00Z",
		PGVersion: "24.8.14.39", Engine: "clickhouse",
		Payload: json.RawMessage(`{"engine":"clickhouse"}`), SizeBytes: 18,
	}
	var runs []db.QueryRun
	var results []db.QueryResult
	for i, c := range cat {
		runID := snapID + "-" + c.ID
		rows := make([]map[string]any, 0, i)
		for r := 0; r < i; r++ {
			row := map[string]any{"k": r}
			for _, col := range c.SensitiveColumns {
				row[col] = nil // redacted, as the producer persists it
			}
			if c.ID == "clickhouse_query_log_v1" {
				row["normalized_query_hash"] = 1234
			}
			if c.ID == unredactedCollector {
				row["query"] = "SELECT 'sentinel'"
			}
			rows = append(rows, row)
		}
		payload, compressed, size, err := db.EncodeNDJSON(rows)
		if err != nil {
			t.Fatalf("EncodeNDJSON %s: %v", c.ID, err)
		}
		runs = append(runs, db.QueryRun{
			ID: runID, TargetID: targetID, SnapshotID: snapID,
			QueryID: c.ID, CollectedAt: "2026-10-24T00:00:00Z", PGVersion: "24.8.14.39",
			RowCount: i, CreatedAt: "2026-10-24T00:00:00Z", Status: "success",
		})
		results = append(results, db.QueryResult{RunID: runID, Payload: payload, Compressed: compressed, SizeBytes: size})
		if err := store.UpsertQueryCatalog(db.QueryCatalogRow{QueryID: c.ID, Category: c.Category, ResultKind: "rowset", RetentionClass: "medium", RegisteredAt: "2026-10-24T00:00:00Z"}); err != nil {
			t.Fatalf("UpsertQueryCatalog %s: %v", c.ID, err)
		}
	}
	// A foreign PostgreSQL catalog row the engine filter must exclude.
	if err := store.UpsertQueryCatalog(db.QueryCatalogRow{QueryID: "pg_settings_v1", Category: "config", ResultKind: "rowset", RetentionClass: "medium", RegisteredAt: "2026-10-24T00:00:00Z"}); err != nil {
		t.Fatalf("UpsertQueryCatalog pg: %v", err)
	}
	if err := store.InsertCollectionAtomic(snap, runs, results); err != nil {
		t.Fatalf("InsertCollectionAtomic: %v", err)
	}

	var buf bytes.Buffer
	if err := export.NewBuilder(store, "inst").WriteTo(&buf, export.Options{SnapshotID: snapID}); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	zipPath := filepath.Join(t.TempDir(), "snapshot.zip")
	if err := os.WriteFile(zipPath, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("write zip: %v", err)
	}

	snaps, err := collector.ReadQualSnapshots(store)
	if err != nil {
		t.Fatalf("ReadQualSnapshots: %v", err)
	}
	var qs collector.QualSnapshot
	for _, s := range snaps {
		if s.ID == snapID {
			qs = s
		}
	}
	z, err := collector.ReadQualExport(zipPath)
	if err != nil {
		t.Fatalf("ReadQualExport: %v", err)
	}
	expected := make([]string, 0, len(cat))
	for _, c := range cat {
		expected = append(expected, c.ID)
	}
	for _, id := range z.QueryCatalogIDs {
		if id == "pg_settings_v1" {
			t.Error("foreign PostgreSQL row leaked into the clickhouse export query_catalog.json")
		}
	}
	return collector.VerifyExportReconciliation(qs, z, expected, "24.")
}
