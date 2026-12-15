//go:build clickhouse_live

package collector

// Live ClickHouse qualification (specifications/clickhouse-live-qualification.md).
//
// The PRODUCER-EVIDENCE leg: it verifies artifacts produced by the NORMAL
// cmd/signals daemon against a REAL pinned ClickHouse (a CI service container or the
// local Dev Image). Gated behind the `clickhouse_live` build tag AND the CH_QUAL_*
// environment that scripts/clickhouse-live-qual.sh sets after driving the real daemon
// + exporter. It never calls the collector directly.
//
// Run via:  bash scripts/clickhouse-live-qual.sh all

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/db"
)

func openClickHouseStore(t *testing.T, path string) *db.DB {
	t.Helper()
	store, err := db.Open(path, false)
	if err != nil {
		t.Fatalf("open store %s: %v", path, err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

// TestClickHouseLiveCadenceQualification (MLQ-R002/R003): over the cadence store
// written by the real daemon across cycles + a restart, every snapshot passes
// VerifyCadenceSnapshot (engine=clickhouse, every collector status='success' with
// reconciled evidence; replication a legitimate zero-row success), ids unique,
// restart appended.
func TestClickHouseLiveCadenceQualification(t *testing.T) {
	dbPath := os.Getenv("CH_QUAL_CADENCE_DB")
	if dbPath == "" {
		t.Skip("CH_QUAL_CADENCE_DB not set — run via scripts/clickhouse-live-qual.sh")
	}
	store := openClickHouseStore(t, dbPath)
	snaps, err := ReadQualSnapshots(store)
	if err != nil {
		t.Fatalf("ReadQualSnapshots: %v", err)
	}

	minSnaps := 3
	if v := os.Getenv("CH_QUAL_CADENCE_MIN"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			minSnaps = n
		}
	}
	if len(snaps) < minSnaps {
		t.Fatalf("expected >= %d scheduled snapshots, got %d", minSnaps, len(snaps))
	}

	seen := map[string]bool{}
	expected := ExpectedCollectorsFor("clickhouse")
	for _, s := range snaps {
		if seen[s.ID] {
			t.Errorf("duplicate snapshot id %s (overwrite!)", s.ID)
		}
		seen[s.ID] = true
		if err := VerifyCadenceSnapshot(s, expected, "clickhouse", "24."); err != nil {
			t.Errorf("snapshot %s failed cadence qualification: %v", s.ID, err)
		}
	}

	if v := os.Getenv("CH_QUAL_CADENCE_BEFORE"); v != "" {
		before, err := strconv.Atoi(v)
		if err == nil && len(snaps) <= before {
			t.Errorf("restart did not append: before=%d after=%d", before, len(snaps))
		}
	}
	if t.Failed() {
		return
	}
	t.Logf("cadence qualification OK: %d independent snapshots, all collectors status=success", len(snaps))
}

// TestClickHouseLiveExportReconciliation (MLQ-R004): one exact live snapshot, exported
// through the production exporter, reconciles collected==persisted==exported for
// every collector, carries truthful engine/version metadata, no foreign
// PostgreSQL collectors, held redaction, and a complete manifest.
func TestClickHouseLiveExportReconciliation(t *testing.T) {
	dbPath := os.Getenv("CH_QUAL_EXPORT_DB")
	zipPath := os.Getenv("CH_QUAL_EXPORT_ZIP")
	if dbPath == "" || zipPath == "" {
		t.Skip("CH_QUAL_EXPORT_DB/ZIP not set — run via scripts/clickhouse-live-qual.sh")
	}
	store := openClickHouseStore(t, dbPath)
	snaps, err := ReadQualSnapshots(store)
	if err != nil {
		t.Fatalf("ReadQualSnapshots: %v", err)
	}
	if len(snaps) == 0 {
		t.Fatal("export store has no snapshots")
	}

	target := snaps[0]
	if want := os.Getenv("CH_QUAL_EXPORT_SNAPSHOT"); want != "" {
		found := false
		for _, s := range snaps {
			if s.ID == want {
				target = s
				found = true
			}
		}
		if !found {
			t.Fatalf("pinned snapshot %s not found in export store", want)
		}
	}

	z, err := ReadQualExport(zipPath)
	if err != nil {
		t.Fatalf("ReadQualExport: %v", err)
	}
	expected := ExpectedCollectorsFor("clickhouse")
	if err := VerifyCadenceSnapshot(target, expected, "clickhouse", "24."); err != nil {
		t.Fatalf("exact snapshot %s failed status/evidence checks: %v", target.ID, err)
	}
	if err := VerifyExportReconciliation(target, z, expected, "24."); err != nil {
		t.Fatalf("export reconciliation for %s failed: %v", target.ID, err)
	}
	t.Logf("export reconciliation OK for snapshot %s: collected==persisted==exported, redaction held, manifest complete", target.ID)

	// Semantic qualification (specifications/semantic-collector-qualification.md):
	// a value assertion against the REAL production export is a required lifecycle
	// step — status + shape reconciliation are not sufficient (SCQ-INV-1).
	for _, c := range SemanticQualRegistry()["clickhouse"] {
		if v := c.EffectiveVerifier(); v != nil {
			if err := v(z); err != nil {
				t.Fatalf("semantic qualification failed for %s: %v", c.CollectorID, err)
			}
			t.Logf("semantic contract validated for %s (%s): emitted values are faithful", c.CollectorID, c.Level)
		}
	}
}

// TC-CHLQ-06: run the actual live verifier against a private copy of the
// producer store. Inject the same final-cycle failure observed during shutdown.
func TestClickHouseLiveCadenceRejectsFailedFinalCollector(t *testing.T) {
	path := os.Getenv("CH_QUAL_CADENCE_DB")
	if path == "" {
		t.Skip("run via scripts/clickhouse-live-qual.sh")
	}
	store := openClickHouseStore(t, path)
	scratch := filepath.Join(t.TempDir(), "negative.db")
	if _, err := store.SQL().Exec("VACUUM INTO ?", scratch); err != nil {
		t.Fatal(err)
	}
	negative := openClickHouseStore(t, scratch)
	if _, err := negative.SQL().Exec(`UPDATE query_runs SET status='failed', reason='execution_error'
        WHERE query_id='clickhouse_query_log_v1' AND snapshot_id=(
          SELECT id FROM snapshots ORDER BY collected_at DESC, id DESC LIMIT 1)`); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(os.Args[0], "-test.v", "-test.run=^TestClickHouseLiveCadenceQualification$")
	cmd.Env = append(os.Environ(), "CH_QUAL_CADENCE_DB="+scratch)
	output, err := cmd.CombinedOutput()
	log := string(output)
	if err == nil || !strings.Contains(log, `clickhouse_query_log_v1 status="failed"`) ||
		strings.Contains(log, "cadence qualification OK") {
		t.Fatalf("failed final collector must fail without a success message, got %v: %s", err, log)
	}
}
