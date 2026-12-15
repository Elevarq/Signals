package tests

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/elevarq/signals/internal/config"
	"github.com/elevarq/signals/internal/db"
	"github.com/elevarq/signals/internal/export"
)

// TC-CCF-13. Drive the actual loader, SQLite, signed ZIP delivery and pruning.
func TestCustomerExportRetention(t *testing.T) {
	t.Setenv("SIGNALS_EXPORT_MAX_FILES", "")
	t.Setenv("SIGNALS_EXPORT_SIGNING_KEY", "")
	kit := filepath.Join(repoRoot(t), "deploy", "standalone")
	for _, name := range []string{"docker-compose.yml", ".env.example"} {
		b, err := os.ReadFile(filepath.Join(kit, name))
		if err != nil || strings.Contains(string(b), "SIGNALS_EXPORT_MAX_FILES") {
			t.Errorf("%s must leave the limit to config.yaml: %v", name, err)
		}
	}
	path := filepath.Join(kit, "config.yaml")
	sample, err := config.Load(path)
	if err != nil || sample.Signals.ExportMaxFiles != 168 {
		t.Fatalf("sample limit=%d err=%v", sample.Signals.ExportMaxFiles, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := config.CustomerInstallPlan(data); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	custom := strings.Replace(string(data), "export_max_files: 168", "export_max_files: 2", 1)
	custom = strings.Replace(custom, sample.Signals.ExportDest, dir, 1)
	path = filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(custom), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	store := openTestDB(t)
	now := time.Now()
	for _, target := range cfg.Targets {
		id, err := store.UpsertTarget(target.Name, target.Host, target.Port, target.DBName, target.User, target.SSLMode, "NONE", "", true)
		if err != nil {
			t.Fatal(err)
		}
		ts := now.UTC().Format(time.RFC3339)
		snap := db.Snapshot{ID: target.Name, TargetID: id, CollectedAt: ts, Payload: json.RawMessage(`{}`), Engine: target.Engine,
			SourceHost: target.Host, SourcePort: target.Port, SourceDB: target.DBName, SourceUser: target.User}
		run := db.QueryRun{ID: "run-" + target.Name, TargetID: id, SnapshotID: snap.ID, QueryID: "identity", CollectedAt: ts, CreatedAt: ts, Status: "success"}
		if err := store.InsertCollectionAtomic(snap, []db.QueryRun{run}, []db.QueryResult{{RunID: run.ID, Payload: []byte("{\"ok\":true}\n")}}); err != nil {
			t.Fatal(err)
		}
	}
	se := export.NewScheduledExporter(export.NewBuilder(store, "local"), cfg.Signals.ExportDest, "local", func() time.Time { return now }, nil)
	se.SetRetention(cfg.Signals.ExportRetentionDays, cfg.Signals.ExportMaxFiles)
	foreign := []string{"other-t1-20261201T000000.000000000Z.zip", "local-t99-20261201T000000.000000000Z.zip", "customer.zip", "notes.txt"}
	for _, name := range foreign {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("original"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var delivered []string
	for range 3 {
		now = now.Add(time.Minute)
		files, err := se.ExportLatest(t.Context())
		if err != nil || len(files) != 3 {
			t.Fatalf("files=%v err=%v", files, err)
		}
		delivered = append(delivered, files...)
	}
	for _, name := range delivered[:3] {
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Fatalf("old export %s survived: %v", name, err)
		}
	}
	for _, name := range delivered[3:] {
		zr, err := zip.OpenReader(name)
		if err != nil {
			t.Fatal(err)
		}
		entries := readZIPEntries(t, &zr.Reader)
		if len(entries[export.ManifestSigName]) == 0 || len(entries["query_results.ndjson"]) == 0 {
			t.Fatalf("missing signed evidence in %s", name)
		}
		if err := zr.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range foreign {
		if data, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(data) != "original" {
			t.Errorf("changed unrelated file %s: %v", name, err)
		}
	}
}
