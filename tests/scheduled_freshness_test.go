package tests

import (
	"archive/zip"
	"testing"
	"time"

	"github.com/elevarq/signals/internal/export"
	"github.com/elevarq/signals/internal/pgqueries"
)

// TC-SIG-123, SE-R017. The signed automatic form of the default target
// scope must retain per-collector provenance across snapshot collapse.
func TestScheduledMixedCadenceFreshness(t *testing.T) {
	t.Setenv("SIGNALS_EXPORT_SIGNING_KEY", "")
	store := openTestDB(t)
	id, err := store.UpsertTarget("A", "postgres", 5432, "sample", "monitor", "verify-full", "FILE", "/fixture/pw", true)
	if err != nil {
		t.Fatal(err)
	}
	fast := pickByCadence(t, pgqueries.Cadence5m)
	slow := pickByCadence(t, pgqueries.CadenceDaily)
	never := pickByCadence(t, pgqueries.Cadence1h)
	defaulted := pickByCadence(t, 0)
	now := time.Now().UTC()
	recent := now.Add(-30 * time.Second).Format(time.RFC3339)
	old := now.Add(-72 * time.Hour).Format(time.RFC3339)
	seedRun(t, store, "old", id, slow, old, "success")
	seedRun(t, store, "implicit", id, defaulted, recent, "success")
	seedRun(t, store, "current", id, fast, recent, "success")
	// The manual-export fixtures otherwise have no captured source.
	if _, err := store.SQL().Exec("UPDATE snapshots SET source_host='postgres', source_port=5432, source_db='sample', source_user='monitor' WHERE target_id=?", id); err != nil {
		t.Fatal(err)
	}
	plain := collectorStatusByID(t, store, export.Options{TargetID: id})
	b := export.NewBuilder(store, "test")
	b.SetSigningKeyDir(t.TempDir())
	files, err := export.NewScheduledExporter(b, t.TempDir(), "test", nil, nil).ExportLatest(t.Context())
	if err != nil || len(files) != 1 {
		t.Fatalf("delivery: %v %v", files, err)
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
	verifySignedManifest(t, &zr.Reader)
	meta := readZipFileJSON(t, &zr.Reader, "metadata.json")
	if meta["run_scope"] != "latest-per-collector-collapsed" || meta["snapshot_count"] != float64(1) {
		t.Fatalf("wrong export: %v %v", meta["run_scope"], meta["snapshot_count"])
	}
	status := readZipFileJSON(t, &zr.Reader, "collector_status.json")
	scheduled := map[string]map[string]any{}
	for _, raw := range status["collectors"].([]any) {
		row := raw.(map[string]any)
		scheduled[row["id"].(string)] = row
	}
	for _, x := range []struct{ id, at, cad, fresh string }{
		{fast, recent, "5m", "fresh"}, {slow, old, "24h", "stale"}, {never, "", "1h", "never_run"},
		{defaulted, recent, "1h", "fresh"},
	} {
		for scope, table := range map[string]map[string]map[string]any{"manual": plain, "scheduled": scheduled} {
			row := table[x.id]
			if row["cadence"] != x.cad || row["freshness"] != x.fresh || (x.at != "" && row["collected_at"] != x.at) {
				t.Errorf("%s %q got time=%v cadence=%v freshness=%v, want %q %s %s", scope, x.id, row["collected_at"], row["cadence"], row["freshness"], x.at, x.cad, x.fresh)
			}
		}
	}
}
