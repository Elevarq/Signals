package collector_test

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/elevarq/signals/internal/api"
	"github.com/elevarq/signals/internal/collector"
	"github.com/elevarq/signals/internal/config"
	"github.com/elevarq/signals/internal/db"
	"github.com/elevarq/signals/internal/export"
)

// TC-SIG-075-C. All values here are synthetic, including the account statement.
func TestDiagnosticCredentials(t *testing.T) {
	cases := map[string]map[string][]string{
		config.EnginePostgreSQL: {
			"pg_stat_statements_v1":    {"query"},
			"blocking_locks_v1":        {"blocked_query", "blocking_query"},
			"long_running_txns_v1":     {"query_snippet"},
			"idle_in_txn_offenders_v1": {"query_snippet"},
			"wraparound_blockers_v1":   {"query_snippet"},
		},
		config.EngineMySQL: {
			"mysql_processlist_v1":         {"INFO"},
			"mysql_innodb_transactions_v1": {"trx_query"},
			"mysql_data_locks_v1":          {"LOCK_DATA"},
			"mysql_statement_digests_v1":   {"DIGEST_TEXT"},
		},
		config.EngineMariaDB: {
			"mariadb_processlist_v1":         {"INFO"},
			"mariadb_innodb_transactions_v1": {"trx_query"},
			"mariadb_innodb_locks_v1":        {"lock_data"},
			"mariadb_statement_digests_v1":   {"DIGEST_TEXT"},
		},
		config.EngineSingleStore: {
			"singlestore_pipelines_v1":   {"CONFIG_JSON"},
			"singlestore_plancache_v1":   {"QUERY_TEXT"},
			"singlestore_processlist_v1": {"INFO"},
		},
		config.EngineClickHouse: {
			"clickhouse_query_log_v1":        {"query"},
			"clickhouse_query_thread_log_v1": {"query"},
		},
	}
	defaults := config.DefaultConfig().Signals
	if !defaults.HighSensitivityCollectorsEnabled || defaults.CollectNormalizedQueryText {
		t.Fatal("unexpected defaults")
	}
	for engine, columns := range cases {
		for _, enabled := range []bool{defaults.HighSensitivityCollectorsEnabled, false} {
			for _, digest := range []bool{defaults.CollectNormalizedQueryText, true} {
				if digest && engine != config.EngineMySQL && engine != config.EngineMariaDB {
					continue
				}
				t.Run(fmt.Sprintf("%s/enabled=%t/digest=%t", engine, enabled, digest), func(t *testing.T) {
					testDiagnosticRows(t, engine, columns, enabled, digest)
				})
			}
		}
	}
}

func testDiagnosticRows(t *testing.T, engine string, columns map[string][]string, enabled, digest bool) {
	const marker = "SYNTHETIC_SECRET"
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	defer slog.SetDefault(old)
	inputs := map[string][]map[string]any{}
	expected := map[string]map[string]any{}
	for id, cols := range columns {
		first, second := map[string]any{"STATE": "Running"}, map[string]any{"STATE": "Running"}
		expected[id] = map[string]any{}
		for _, col := range cols {
			first[col] = `ALTER USER r IDENTIFIED BY 'a\'` + marker + "'"
			second[col] = "SELECT ordinary_" + col
			keep := enabled || id == "pg_stat_statements_v1"
			switch strings.ToUpper(col) {
			case "QUERY", "QUERY_SNIPPET", "BLOCKING_QUERY", "BLOCKED_QUERY":
				if engine == config.EnginePostgreSQL {
					first[col] = `ALTER ROLE r PASSWORD 'a\''` + marker + "'"
				}
			case "CONFIG_JSON":
				first[col] = `{"connection":"kafka://user:` + marker + `@host"}`
				keep = false
			case "LOCK_DATA":
				first[col], second[col] = "key1", "key2"
			case "DIGEST_TEXT":
				keep = digest
			}
			expected[id][col] = nil
			if keep {
				expected[id][col] = second[col]
			}
		}
		inputs[id] = []map[string]any{first, second}
	}
	store := collector.CollectDiagnostics(t, engine, enabled, digest, inputs)
	snaps, err := store.GetAllSnapshots("", "")
	if err != nil || len(snaps) != 1 {
		t.Fatalf("snapshots=%d err=%v", len(snaps), err)
	}
	if bytes.Contains(snaps[0].Payload, []byte(marker)) {
		t.Error("marker in legacy snapshot")
	}
	runs, err := store.GetQueryRunsBySnapshotIDs([]string{snaps[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, r := range runs {
		want, ok := expected[r.QueryID]
		if !ok {
			continue
		}
		res, err := store.GetQueryResultByRunID(r.ID)
		if err != nil || res == nil {
			t.Fatalf("missing %s (%s/%s) err=%v", r.QueryID, r.Status, r.Reason, err)
		}
		rows, err := db.DecodeNDJSON(res.Payload, res.Compressed)
		if err != nil || len(rows) != 2 || rows[0]["STATE"] != "Running" {
			t.Fatalf("missing rows or metadata for %s err=%v", r.QueryID, err)
		}
		seen++
		for col, value := range want {
			got, present := rows[0][col]
			if !present || strings.Contains(fmt.Sprint(got), marker) || rows[1][col] != value || (value == nil && got != nil) {
				t.Errorf("%s.%s credential or retention mismatch", r.QueryID, col)
			}
			if value != nil && !strings.EqualFold(col, "lock_data") && !strings.Contains(fmt.Sprint(got), "<redacted>") {
				t.Errorf("%s.%s did not retain masked SQL", r.QueryID, col)
			}
		}
	}
	if seen != len(expected) {
		t.Fatalf("checked %d/%d collectors", seen, len(expected))
	}

	builder := export.NewBuilder(store, "diagnostic-test")
	builder.SetExportPerCollectorFiles(true)
	handler := api.NewServer("", time.Second, time.Second, "fixtureToken", &api.Deps{DB: store, Exporter: builder, Collector: collector.New(store, nil, time.Hour, 1)}).Handler()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/export?all=true", nil)
	req.Header.Set("Authorization", "Bearer fixtureToken")
	handler.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("export returned %d", rec.Code)
	}
	z, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range z.File {
		if file.FileInfo().IsDir() {
			continue
		}
		body, err := fs.ReadFile(z, file.Name)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(body, []byte(marker)) {
			t.Errorf("marker in API ZIP member %s", file.Name)
		}
	}
	payload, err := fs.ReadFile(z, "query_results.ndjson")
	if err != nil || !bytes.Contains(payload, []byte("Running")) {
		t.Fatalf("missing ZIP metadata err=%v", err)
	}
	for id, cols := range expected {
		for col, value := range cols {
			if value != nil && !bytes.Contains(payload, []byte(value.(string))) {
				t.Errorf("missing %s.%s in export", id, col)
			}
		}
	}
	if strings.Contains(logs.String(), marker) || !strings.Contains(logs.String(), "export_completed") {
		t.Error("marker in logs or missing export audit")
	}
}
