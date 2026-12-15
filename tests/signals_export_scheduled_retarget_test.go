package tests

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/elevarq/signals/internal/collector"
	"github.com/elevarq/signals/internal/config"
	"github.com/elevarq/signals/internal/db"
	"github.com/elevarq/signals/internal/export"
)

// SE-AC-10 (#1041). Exercise the on-disk store, the same atomic collection
// handoff used by every engine and the signed scheduled ZIP on disk.
func TestScheduledExportRetarget(t *testing.T) {
	t.Setenv("SIGNALS_EXPORT_SIGNING_KEY", "")
	a := db.TargetIdentity{Host: "db", Port: 5432, DBName: "old", Username: "monitor"}
	for _, tc := range []struct {
		name   string
		engine string
		b      db.TargetIdentity
	}{
		{"database", "postgresql", db.TargetIdentity{Host: "db", Port: 5432, DBName: "new", Username: "monitor"}},
		{"host", "postgresql", db.TargetIdentity{Host: "other", Port: 5432, DBName: "old", Username: "monitor"}},
		{"port", "postgresql", db.TargetIdentity{Host: "db", Port: 5433, DBName: "old", Username: "monitor"}},
		{"user", "postgresql", db.TargetIdentity{Host: "db", Port: 5432, DBName: "old", Username: "other"}},
		{"engineOnly", "mysql", a},
		{"mysql", "mysql", db.TargetIdentity{Host: "mysql", Port: 3306, DBName: "new", Username: "monitor"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			open := func() *db.DB {
				store, err := db.Open(filepath.Join(dir, "signals.db"), false)
				if err != nil {
					t.Fatal(err)
				}
				if err := store.Migrate(); err != nil {
					t.Fatal(err)
				}
				return store
			}
			store := open()
			defer func() { _ = store.Close() }()
			upsert := func(src db.TargetIdentity) int64 {
				id, err := store.UpsertTarget("app", src.Host, src.Port, src.DBName, src.Username, "verify-full", "FILE", "/etc/app", true)
				if err != nil {
					t.Fatal(err)
				}
				return id
			}
			id := upsert(a)
			addSourceCycle(t, store, id, a, "postgresql", "A", 1, "old_only", "fast", "slow")
			if upsert(tc.b) != id {
				t.Fatal("retarget did not reuse target id")
			}
			if a != tc.b {
				assertNoDelivery(t, store)
				if current, err := store.GetLatestRunsPerCollector(id); err != nil || len(current) != 0 {
					t.Fatalf("old runs reactivated before new source was collected: runs=%d err=%v", len(current), err)
				}
			}
			addSourceCycle(t, store, id, tc.b, tc.engine, "B1", 2, "fast", "slow")
			addSourceCycle(t, store, id, tc.b, tc.engine, "B2", 3, "fast")
			for _, restart := range []bool{false, true} {
				if restart {
					if err := store.Close(); err != nil {
						t.Fatal(err)
					}
					store = open()
				}
				builder := export.NewBuilder(store, "inst")
				builder.SetSigningKeyDir(dir)
				files, err := export.NewScheduledExporter(builder, t.TempDir(), "inst", nil, nil).ExportLatest(t.Context())
				if err != nil || len(files) != 1 {
					t.Fatalf("restart=%v: files=%v err=%v", restart, files, err)
				}
				zr, err := zip.OpenReader(files[0])
				if err != nil {
					t.Fatal(err)
				}
				verifySignedManifest(t, &zr.Reader)
				assertSourceArchive(t, &zr.Reader, tc.b, tc.engine, "B2", []string{"B1-slow", "B2-fast"})
				if err := zr.Close(); err != nil {
					t.Fatal(err)
				}
			}
			_, historic, err := buildExportZIPWithOpts(t, store, export.Options{TargetID: id, SnapshotID: "A"})
			if err != nil {
				t.Fatal(err)
			}
			assertSourceArchive(t, historic, a, "postgresql", "A", []string{"A-fast", "A-old_only", "A-slow"})
			_, current, err := buildExportZIPWithOpts(t, store, export.Options{TargetID: id})
			if err != nil {
				t.Fatal(err)
			}
			snaps := readZipNDJSONField(t, current, "snapshots.ndjson", "id")
			if !slices.Equal(snaps, []string{"B1", "B2"}) {
				t.Fatalf("manual current scope snapshots=%v", snaps)
			}
		})
	}
}

func TestScheduledExportAmbiguousSource(t *testing.T) {
	store := openTestDB(t)
	id, err := store.UpsertTarget("app", "db", 5432, "one", "monitor", "verify-full", "FILE", "/etc/app", true)
	if err != nil {
		t.Fatal(err)
	}
	addSourceCycle(t, store, id, db.TargetIdentity{}, "postgresql", "legacy", 1, "fast")
	assertNoDelivery(t, store)
}

func addSourceCycle(t *testing.T, store *db.DB, id int64, src db.TargetIdentity, engine, snapID string, minute int, queries ...string) {
	t.Helper()
	at := fmt.Sprintf("2026-12-01T00:%02d:00Z", minute)
	snap := db.Snapshot{ID: snapID, TargetID: id, CollectedAt: at, Engine: engine, Payload: json.RawMessage(`{}`),
		SourceHost: src.Host, SourcePort: src.Port, SourceDB: src.DBName, SourceUser: src.Username}
	var runs []db.QueryRun
	var results []db.QueryResult
	for _, query := range queries {
		runID := snapID + "-" + query
		runs = append(runs, db.QueryRun{ID: runID, TargetID: id, SnapshotID: snapID, QueryID: query, CollectedAt: at, CreatedAt: at, Status: "success"})
		data, compressed, size, err := db.EncodeNDJSON([]map[string]any{{"observation": runID}})
		if err != nil {
			t.Fatal(err)
		}
		results = append(results, db.QueryResult{RunID: runID, Payload: data, Compressed: compressed, SizeBytes: size})
	}
	if err := store.InsertCollectionAtomic(snap, runs, results); err != nil {
		t.Fatal(err)
	}
}

func assertNoDelivery(t *testing.T, store *db.DB, reason ...string) {
	t.Helper()
	dest := t.TempDir()
	files, err := export.NewScheduledExporter(export.NewBuilder(store, "inst"), dest, "inst", nil, nil).ExportLatest(t.Context())
	if err == nil || len(files) != 0 {
		t.Errorf("ambiguous scheduled delivery returned files=%v err=%v", files, err)
	}
	if entries, err := os.ReadDir(dest); err != nil || len(entries) != 0 {
		t.Errorf("ambiguous delivery left files=%v err=%v", entries, err)
	}
	if len(reason) != 0 && (err == nil || !strings.Contains(err.Error(), reason[0])) {
		t.Fatalf("want %q, got %v", reason[0], err)
	}
}

func assertSourceArchive(t *testing.T, zr *zip.Reader, src db.TargetIdentity, engine, snapshot string, want []string) {
	t.Helper()
	meta := readZipFileJSON(t, zr, "metadata.json")
	snap := firstNDJSONRow(t, zr, "snapshots.ndjson")
	identity := map[string]any{"host": src.Host, "port": float64(src.Port), "dbname": src.DBName, "username": src.Username}
	if !reflect.DeepEqual(meta["target_identity"], identity) || !reflect.DeepEqual(snap["target_identity"], identity) || meta["snapshot_count"] != float64(1) || meta["engine"] != engine || snap["id"] != snapshot {
		t.Errorf("want %v %s %s, got metadata=%v snapshot=%v", identity, engine, snapshot, meta, snap)
	}
	runs := readZipNDJSONField(t, zr, "query_runs.ndjson", "id")
	slices.Sort(runs)
	if !slices.Equal(runs, want) {
		t.Errorf("run IDs=%v, want %v", runs, want)
	}
	snapshotIDs := readZipNDJSONField(t, zr, "query_runs.ndjson", "snapshot_id")
	if len(snapshotIDs) != len(want) {
		t.Fatalf("snapshot IDs=%v, want one per run", snapshotIDs)
	}
	for _, id := range snapshotIDs {
		if id != snapshot {
			t.Errorf("run grouped under %q, want %q", id, snapshot)
		}
	}
	dec := json.NewDecoder(bytes.NewReader(readZipFile(t, zr, "query_results.ndjson")))
	var observations []string
	for dec.More() {
		var res struct {
			RunID   string `json:"run_id"`
			Payload []struct{ Observation string }
		}
		if err := dec.Decode(&res); err != nil {
			t.Fatal(err)
		}
		if len(res.Payload) != 1 || res.Payload[0].Observation != res.RunID {
			t.Fatalf("unjoinable result: %+v", res)
		}
		observations = append(observations, res.RunID)
	}
	slices.Sort(observations)
	if !slices.Equal(observations, want) {
		t.Errorf("payloads=%v, want %v", observations, want)
	}
}

// Startup delivery runs before any collection. A bad credential can leave
// SQLite describing the old source indefinitely, including after a reload.
func TestScheduledExportBeforeFirstUpsert(t *testing.T) {
	for _, tc := range []struct{ name, oldEngine, nextDB string }{
		{"database", "postgresql", "new"},
		{"engineOnly", "mysql", "old"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := openTestDB(t)
			id, err := store.UpsertTarget("app", "db", 5432, "old", "monitor", "verify-full", "FILE", "/etc/app", true)
			if err != nil {
				t.Fatal(err)
			}
			src := db.TargetIdentity{Host: "db", Port: 5432, DBName: "old", Username: "monitor"}
			addSourceCycle(t, store, id, src, tc.oldEngine, "A", 1, "fast")
			if err := store.ReconcileEnabledTargets([]string{"app"}); err != nil {
				t.Fatal(err)
			}
			cfg := config.TargetConfig{Name: "app", Host: "db", Port: 5432, DBName: tc.nextDB, User: "monitor", SSLMode: "verify-full", PasswordFile: filepath.Join(t.TempDir(), "missing"), Enabled: true}
			coll := collector.New(store, []config.TargetConfig{cfg}, time.Hour, 3650)
			builder := export.NewBuilder(store, "inst")
			builder.SetScheduledTargets(coll.Targets)
			check := func(phase string, allow bool) {
				t.Helper()
				dest := t.TempDir()
				files, err := export.NewScheduledExporter(builder, dest, "inst", nil, nil).ExportLatest(t.Context())
				entries, readErr := os.ReadDir(dest)
				if readErr != nil {
					t.Fatal(readErr)
				}
				if allow {
					if err != nil || len(files) != 1 || len(entries) != 1 {
						t.Fatalf("%s: expected matching delivery, got %v err=%v", phase, files, err)
					}
				} else if err == nil || len(files) != 0 || len(entries) != 0 {
					t.Errorf("%s: stale scheduled export files=%v err=%v", phase, files, err)
				}
			}
			check("startup", false)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			coll.SetAfterCycle(func(context.Context) { cancel() })
			coll.Run(ctx)
			var failures int
			if err := store.SQL().QueryRow("SELECT COUNT(*) FROM events WHERE event_type='collect_error'").Scan(&failures); err != nil || failures != 1 {
				t.Fatalf("first collection did not fail: failures=%d err=%v", failures, err)
			}
			if got, err := store.GetTargetIdentity(id); err != nil || got != src {
				t.Fatalf("expected untouched previous target, got %+v err=%v", got, err)
			}
			check("failed first collection", false)
			restored := cfg
			restored.DBName, restored.Engine = src.DBName, tc.oldEngine
			if err := coll.Reload([]config.TargetConfig{restored}); err != nil {
				t.Fatal(err)
			}
			check("restored", true)
			if err := coll.Reload([]config.TargetConfig{cfg}); err != nil {
				t.Fatal(err)
			}
			check("reload", false)
		})
	}
}

func TestScheduledExportMixedPolicy(t *testing.T) {
	store := openTestDB(t)
	id := ctpTarget(t, store)
	src, err := store.GetTargetIdentity(id)
	if err != nil {
		t.Fatal(err)
	}
	addSourceCycle(t, store, id, src, "postgresql", "A", 1, "slow", "fast")
	addSourceCycle(t, store, id, src, "postgresql", "B", 2, "fast")
	if _, err := store.SQL().Exec("UPDATE snapshots SET collect_high_sensitivity=(id='A'), collect_unsafe_mode=(id='A')"); err != nil {
		t.Fatal(err)
	}
	files, err := export.NewScheduledExporter(export.NewBuilder(store, "inst"), t.TempDir(), "inst", nil, nil).ExportLatest(t.Context())
	if err != nil || len(files) != 1 {
		t.Fatalf("files=%v err=%v", files, err)
	}
	zr, err := zip.OpenReader(files[0])
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = zr.Close() }()
	verifySignedManifest(t, &zr.Reader)
	assertSourceArchive(t, &zr.Reader, src, "postgresql", "B", []string{"A-slow", "B-fast"})
	cp := ctpCollectionPolicy(t, readZipFileJSON(t, &zr.Reader, "metadata.json"))
	if cp["unsafe_mode"] != "mixed" || cp["high_sensitivity_collectors_enabled"] != "mixed" {
		t.Errorf("newest cycle hid mixed policy: %v", cp)
	}
}

// SE-AC-11. The older success remains in the default scope, but must
// never become the only successful payload in a newly identified cycle.
func TestScheduledExportRequiresCurrentSuccess(t *testing.T) {
	for _, status := range []string{"skipped", "failed", "no-runs", "legacy-error"} {
		t.Run(status, func(t *testing.T) {
			store := openTestDB(t)
			id, err := store.UpsertTarget("app", "db", 5432, "one", "monitor", "verify-full", "FILE", "/etc/app", true)
			if err != nil {
				t.Fatal(err)
			}
			src := db.TargetIdentity{Host: "db", Port: 5432, DBName: "one", Username: "monitor"}
			addSourceCycle(t, store, id, src, "postgresql", "old", 1, "slow")
			at := "2026-12-01T00:02:00Z"
			snap := db.Snapshot{ID: "denied", TargetID: id, CollectedAt: at, Engine: "postgresql", Payload: json.RawMessage(`{}`), SourceHost: src.Host, SourcePort: src.Port, SourceDB: src.DBName, SourceUser: src.Username}
			runs := []db.QueryRun{{ID: "denied-fast", TargetID: id, SnapshotID: snap.ID, QueryID: "fast", CollectedAt: at, CreatedAt: at, Status: status, Reason: "permission_denied"}}
			switch status {
			case "no-runs":
				runs = nil
			case "legacy-error":
				runs[0].Status = ""
				runs[0].Error = "denied"
			}
			if err := store.InsertCollectionAtomic(snap, runs, nil); err != nil {
				t.Fatal(err)
			}
			if status == "legacy-error" {
				// InsertCollectionAtomic normalizes a blank status. Restore
				// the original pre-migration representation for this test.
				if _, err := store.SQL().Exec("UPDATE query_runs SET status = '' WHERE id = ?", "denied-fast"); err != nil {
					t.Fatal(err)
				}
			}
			assertNoDelivery(t, store, "latest snapshot has no successful run")
			_, history, err := buildExportZIPWithOpts(t, store, export.Options{TargetID: id, SnapshotID: "old"})
			if err != nil {
				t.Fatal(err)
			}
			assertSourceArchive(t, history, src, "postgresql", "old", []string{"old-slow"})
			addSourceCycle(t, store, id, src, "postgresql", "current", 3, "fast")
			if status == "legacy-error" {
				if _, err := store.SQL().Exec("UPDATE query_runs SET status = '' WHERE id = ?", "current-fast"); err != nil {
					t.Fatal(err)
				}
			}
			files, err := export.NewScheduledExporter(export.NewBuilder(store, "inst"), t.TempDir(), "inst", nil, nil).ExportLatest(t.Context())
			if err != nil || len(files) != 1 {
				t.Fatalf("recovery failed: %v %v", files, err)
			}
			zr, err := zip.OpenReader(files[0])
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := zr.Close(); err != nil {
					t.Error(err)
				}
			}()
			assertSourceArchive(t, &zr.Reader, src, "postgresql", "current", []string{"current-fast", "old-slow"})
			ids := readZipNDJSONField(t, &zr.Reader, "query_runs.ndjson", "id")
			times := readZipNDJSONField(t, &zr.Reader, "query_runs.ndjson", "collected_at")
			want := map[string]string{"old-slow": "2026-12-01T00:01:00Z", "current-fast": "2026-12-01T00:03:00Z"}
			for i, run := range ids {
				if i >= len(times) || times[i] != want[run] {
					t.Fatalf("lost original run timestamps: %v %v", ids, times)
				}
			}
		})
	}
}
