//go:build integration

package tests

import (
	"archive/zip"
	"context"
	"encoding/json"
	"flag"
	"strings"
	"testing"
	"time"

	"github.com/elevarq/signals/internal/collector"
	"github.com/elevarq/signals/internal/config"
	"github.com/elevarq/signals/internal/export"
)

// TC-VSP-03. Supply a signals.yaml with three disposable monitoring
// targets. Pass file paths for secrets. Never put a DSN on the command line.
var legacyConfig = flag.String("best-effort-config", "", "PostgreSQL 13, MySQL 5.7 and MariaDB 10.5 fixture config")

func TestIntegration_BestEffortVersions(t *testing.T) {
	if *legacyConfig == "" {
		t.Skip("requires -best-effort-config")
	}
	cfg, err := config.Load(*legacyConfig)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"postgresql": "PostgreSQL 13.", "mysql": "5.7.", "mariadb": "10.5."}
	for _, target := range cfg.Targets {
		engine := target.EffectiveEngine()
		prefix, ok := want[engine]
		if !ok {
			t.Fatalf("unexpected or repeated engine %q", engine)
		}
		delete(want, engine)
		t.Run(engine, func(t *testing.T) {
			store := openTestDB(t)
			c := collector.New(store, []config.TargetConfig{target}, time.Hour, 7, collector.WithHighSensitivityCollectors(true))
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			c.SetAfterCycle(func(context.Context) { cancel() })
			c.Run(ctx)
			snaps, err := store.GetLatestSnapshotsPerTarget()
			if err != nil || len(snaps) != 1 {
				t.Fatalf("snapshots=%d err=%v", len(snaps), err)
			}
			snap := snaps[0]
			if snap.Engine != engine || !strings.HasPrefix(snap.PGVersion, prefix) {
				t.Fatalf("snapshot has engine %q version %q", snap.Engine, snap.PGVersion)
			}
			runs, err := store.GetQueryRunsBySnapshotIDs([]string{snap.ID})
			if err != nil {
				t.Fatal(err)
			}
			success, skipped := 0, 0
			meaningful, expectedSkip := false, false
			for _, r := range runs {
				switch r.Status {
				case "success":
					success++
				case "skipped":
					skipped++
				default:
					t.Errorf("unexpected outcome %s %s %s", r.QueryID, r.Status, r.Reason)
				}
				if r.Status == "skipped" && ((r.QueryID == "pg_stat_wal_v1" && r.Reason == "version_unsupported") ||
					(r.QueryID == "mysql_data_locks_v1" && r.Reason == "object_missing")) {
					expectedSkip = true
				}
				if r.Status == "success" && r.RowCount > 0 {
					data, err := store.GetQueryResultByRunID(r.ID)
					if err != nil || data == nil || len(data.Payload) == 0 {
						t.Fatalf("missing result %s err=%v", r.QueryID, err)
					}
					meaningful = true
				}
			}
			if engine != config.EngineMariaDB && !expectedSkip {
				t.Error("missing version-specific collector skip")
			}
			if !meaningful {
				t.Error("no successful collector with a persisted result")
			}
			writer := export.NewScheduledExporter(export.NewBuilder(store, "local"), t.TempDir(), "local", nil, nil)
			paths, err := writer.ExportLatest(t.Context())
			if err != nil || len(paths) != 1 {
				t.Fatalf("exports=%d err=%v", len(paths), err)
			}
			z, err := zip.OpenReader(paths[0])
			if err != nil {
				t.Fatal(err)
			}
			files := readZIPEntries(t, &z.Reader)
			if err := z.Close(); err != nil {
				t.Fatal(err)
			}
			var meta map[string]any
			if err := json.Unmarshal(files["metadata.json"], &meta); err != nil {
				t.Fatal(err)
			}
			server := snap.PGVersion
			if engine == config.EnginePostgreSQL {
				server = strings.Fields(server)[1]
			} else if meta["engine_version"] != server {
				t.Error("missing or incorrect non-PostgreSQL engine_version")
			}
			if meta["engine"] != engine || meta["server_version"] != server || meta["collection_status"] != "ok" || len(files["query_results.ndjson"]) == 0 {
				t.Error("export lost source version or successful payloads")
			}
			t.Logf("engine=%s version=%s success=%d skipped=%d", engine, server, success, skipped)
		})
	}
	if len(want) != 0 {
		t.Fatalf("missing fixtures for %v", want)
	}
}
