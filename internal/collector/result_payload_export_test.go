package collector_test

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/elevarq/signals/internal/collector"
	"github.com/elevarq/signals/internal/config"
	"github.com/elevarq/signals/internal/export"
)

// TC-SIG-808 (#1044). Exercise each real dispatch and mapping path, replacing
// only the network. The exporter consumes the resulting SQLite store.
func TestScheduledPayloadCap(t *testing.T) {
	for _, engine := range []string{config.EngineMySQL, config.EngineMariaDB, config.EngineSingleStore, config.EngineClickHouse} {
		for _, limit := range []int{8192, 0} {
			t.Run(fmt.Sprintf("%s/%d", engine, limit), func(t *testing.T) {
				store, at, over := collector.CollectPayloadBoundary(t, engine, limit)
				snaps, err := store.GetAllSnapshots("", "")
				if err != nil || len(snaps) != 1 {
					t.Fatalf("snapshots=%d err=%v", len(snaps), err)
				}
				runs, err := store.GetQueryRunsBySnapshotIDs([]string{snaps[0].ID})
				if err != nil {
					t.Fatal(err)
				}
				want := map[string]int{at: 8192, over: 8193}
				if limit != 0 {
					delete(want, over)
				}
				for _, r := range runs {
					res, err := store.GetQueryResultByRunID(r.ID)
					if err != nil {
						t.Fatal(err)
					}
					if n, ok := want[r.QueryID]; ok {
						if r.Status != "success" || res == nil || !res.Compressed || res.SizeBytes != n || len(res.Payload) >= n {
							t.Errorf("expected a compressible %d-byte success for %s", n, r.QueryID)
						}
					} else if r.Status != "skipped" || res != nil || (r.QueryID == over && r.Reason != "result_too_large") {
						t.Errorf("unexpected SQLite result for %s: %s/%s payload=%t", r.QueryID, r.Status, r.Reason, res != nil)
					}
				}
				se := export.NewScheduledExporter(export.NewBuilder(store, "cap"), t.TempDir(), "cap", nil, nil)
				paths, err := se.ExportLatest(t.Context())
				if err != nil || len(paths) != 1 {
					t.Fatalf("scheduled exports=%d err=%v", len(paths), err)
				}
				z, err := collector.ReadQualExport(paths[0])
				if err != nil {
					t.Fatal(err)
				}
				if len(z.PayloadByQuery) != len(want) {
					t.Errorf("got %d exported payloads, want %d", len(z.PayloadByQuery), len(want))
				}
				for id, n := range want {
					payload, err := json.Marshal(z.PayloadByQuery[id])
					if err != nil || len(payload) != n+1 {
						t.Errorf("expected complete payload for %s", id)
					}
				}
				if limit == 0 {
					return
				}
				zr, err := zip.OpenReader(paths[0])
				if err != nil {
					t.Fatal(err)
				}
				defer func() {
					if err := zr.Close(); err != nil {
						t.Error(err)
					}
				}()
				file, err := zr.Open("collector_status.json")
				if err != nil {
					t.Fatal(err)
				}
				defer func() {
					if err := file.Close(); err != nil {
						t.Error(err)
					}
				}()
				var statuses collector.CollectorStatusFile
				if err := json.NewDecoder(file).Decode(&statuses); err != nil {
					t.Fatal(err)
				}
				for _, s := range statuses.Collectors {
					if s.ID == over && s.Status == "skipped" && s.Reason == "result_too_large" {
						return
					}
				}
				t.Errorf("missing result_too_large skip for %s in collector_status.json", over)
			})
		}
	}
}
