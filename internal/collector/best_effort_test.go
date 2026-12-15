package collector

import (
	"context"
	"errors"
	"strings"
	"testing"

	chdriver "github.com/ClickHouse/clickhouse-go/v2"
	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/elevarq/signals/internal/config"
)

// TC-VSP-03. Replace only the driver. Persist actual collector outcomes and
// require the rest of the catalog to run after each missing object.
func TestBestEffortCatalogErrors(t *testing.T) {
	table := &mysql.MySQLError{Number: 1146, Message: "missing table"}
	field := &mysql.MySQLError{Number: 1054, Message: "missing column"}
	chTable := &chdriver.Exception{Code: 60, Message: "unknown table"}
	for _, tc := range []struct {
		engine, version string
		err             error
		skip            bool
	}{
		{"mysql", "5.7.44", table, true},
		{"mysql", "5.7.44", &mysql.MySQLError{Number: 1109}, true},
		{"mysql", "5.7.44", errors.New(table.Error()), false},
		{"mysql", "5.7.44", &mysql.MySQLError{Number: 1064}, false},
		{"mysql", "8.0.46", table, false},
		{"mysql", "8.4.4", table, false},
		{"mysql", "9.7.4", table, false},
		{"mysql", "26.10.0", table, false},
		{"mysql", "27.1.0", table, true},
		{"mariadb", "10.4.1-MariaDB", field, true},
		{"mariadb", "10.6.28-MariaDB", field, false},
		{"mariadb", "10.11.3-MariaDB", field, false},
		{"mariadb", "11.4.1-MariaDB", field, false},
		{"mariadb", "11.8.1-MariaDB", field, false},
		{"mariadb", "12.3.1-MariaDB", field, false},
		{"mariadb", "13.0.1-MariaDB", field, true},
		{"mariadb", "13.1.1-MariaDB", field, false},
		{"singlestore", "8.5.1", table, true},
		{"singlestore", "9.1.1", table, false},
		{"clickhouse", "23.8.1", chTable, true},
		{"clickhouse", "23.8.1", &chdriver.Exception{Code: 16}, true},
		{"clickhouse", "23.8.1", &chdriver.Exception{Code: 47}, true},
		{"clickhouse", "24.8.1", chTable, false},
		{"clickhouse", "23.8.1", context.DeadlineExceeded, false},
	} {
		t.Run(tc.engine+"/"+tc.version, func(t *testing.T) {
			first := true
			run := func(context.Context, string) ([]map[string]any, error) {
				if first {
					first = false
					return nil, tc.err
				}
				return []map[string]any{{"ok": true}}, nil
			}
			scalar := func(_ context.Context, q string) (string, error) {
				if strings.Contains(q, "memsql_version") && tc.engine != "singlestore" {
					return "", context.Canceled
				}
				if strings.Contains(q, "version_comment") {
					return tc.engine, nil
				}
				return tc.version, nil
			}
			closeConn := func() error { return nil }
			c, store := newTestCollector(t,
				WithSingleStoreConnectorForTest(func(context.Context, config.TargetConfig) (ssConn, error) {
					return ssConn{runner: run, scalar: scalar, close: closeConn}, nil
				}),
				WithClickHouseConnectorForTest(func(context.Context, config.TargetConfig) (chConn, error) {
					return chConn{runner: run, scalar: scalar, close: closeConn}, nil
				}))
			target := config.TargetConfig{Name: "fixture", Engine: tc.engine, Host: "db", Port: 3306, User: "monitor", Enabled: true}
			if err := c.collectTarget(t.Context(), target, true, false, "", ""); err != nil {
				t.Fatal(err)
			}
			snaps, err := store.GetLatestSnapshotsPerTarget()
			if err != nil || len(snaps) != 1 || snaps[0].PGVersion != tc.version {
				t.Fatalf("snapshot identity or version lost: %v", err)
			}
			runs, err := store.GetQueryRunsBySnapshotIDs([]string{snaps[0].ID})
			if err != nil || len(runs) < 2 {
				t.Fatalf("missing runs: %v", err)
			}
			success, failed, skipped := ssOutcomeCounts(runs)
			if success != len(runs)-1 || (tc.skip && skipped != 1) || (!tc.skip && failed != 1) {
				t.Fatalf("success=%d failed=%d skipped=%d, want skip=%v", success, failed, skipped, tc.skip)
			}
			if tc.skip {
				for _, s := range BuildStatusFromRuns(runs) {
					if s.Status == "skipped" && (s.Attempted || s.Reason != "object_missing" || s.Detail == "") {
						t.Errorf("missing runtime evidence: %+v", s)
					}
				}
			}
		})
	}
}

// The qualified PG19 line uses the PG18 override catalog but still
// requires normal error reporting on missing objects.
func TestBestEffortPostgresErrors(t *testing.T) {
	for _, code := range []string{"42P01", "42703", "42883"} {
		err := &pgconn.PgError{Code: code}
		for _, major := range []int{13, 14, 15, 16, 17, 18, 19, 20} {
			if got := bestEffortPGObjectMissing(major, err); got != (major == 13 || major == 20) {
				t.Errorf("major=%d code=%s missing=%v", major, code, got)
			}
		}
	}
	for _, err := range []error{errors.New("SQLSTATE 42P01"), context.DeadlineExceeded, &pgconn.PgError{Code: "42501"}, &pgconn.PgError{Code: "42601"}} {
		if bestEffortPGObjectMissing(13, err) {
			t.Errorf("misclassified %v", err)
		}
	}
}
