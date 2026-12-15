package collector

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/elevarq/signals/internal/config"
	"github.com/elevarq/signals/internal/metrics"
)

// TC-MKR-06 (#1042). The driver is the only stub. Exercise profile gating,
// the actual query runner, durable outcomes and Prometheus together.
func TestCyclePermissionSkips(t *testing.T) {
	connect := func(ctx context.Context, tgt config.TargetConfig) (chConn, error) {
		conn, err := fakeCHConn()(ctx, tgt)
		run := conn.runner
		conn.runner = func(ctx context.Context, sql string) ([]map[string]any, error) {
			if strings.Contains(sql, "system.clusters") {
				return nil, errors.New("Code: 497. ACCESS_DENIED")
			}
			return run(ctx, sql)
		}
		return conn, err
	}
	tgt := config.TargetConfig{Name: "ch-restricted", Host: "ch", Port: 9000, User: "monitor", DBName: "default", Engine: config.EngineClickHouse, Enabled: true}
	checkPermissionSkips(t, tgt, "clickhouse_clusters_v1", "permission_denied", "clickhouse_identity_v1", WithClickHouseConnectorForTest(connect))
}

func checkPermissionSkips(t *testing.T, tgt config.TargetConfig, denied, reason, allowed string, opts ...CollectorOption) {
	t.Helper()
	registry := metrics.New("test")
	registry.SetLastSuccessfulCollection(tgt.Name, 1)
	opts = append(opts, WithMetrics(registry))
	c, store := newTestCollector(t, opts...)
	defer c.closePools()

	collect := func(c *Collector, include ...string) {
		t.Helper()
		tgt.Collectors = config.TargetCollectorConfig{Profile: config.ProfileCustom, Include: include}
		if err := c.collectTarget(t.Context(), tgt, true, true, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	lastSuccess := func() float64 {
		t.Helper()
		mf, err := registry.Gatherer().Gather()
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range mf {
			if f.GetName() == "signals_last_successful_collection_timestamp" {
				return f.Metric[0].GetGauge().GetValue()
			}
		}
		t.Fatal("missing last-success gauge")
		return 0
	}

	collect(c, denied)
	run := latestRunsByID(t, store)[denied]
	if run.Status != "skipped" || run.Reason != reason {
		t.Fatalf("expected optional skip for %s, got %s/%s", denied, run.Status, run.Reason)
	}
	outcome, found, err := store.GetCycleOutcome(tgt.Name)
	if err != nil || !found || outcome.Status != "failed" || outcome.Category != "no_successful_collectors" || outcome.ReasonCode != string(metrics.ReasonRoleInsufficient) || outcome.Message == "" {
		t.Errorf("all denied outcome = %+v (found %t, err %v)", outcome, found, err)
	}
	if ts := lastSuccess(); ts != 1 {
		t.Errorf("all denied advanced last success to %v", ts)
	}

	// A new collector reading the same store must recover as soon as useful
	// data is available, even though the optional denial persists.
	next := New(store, nil, time.Minute, 7, opts...)
	defer next.closePools()
	collect(next, denied, allowed)
	outcome, found, err = store.GetCycleOutcome(tgt.Name)
	if err != nil || !found || outcome.Status != "success" || outcome.Category != "" || outcome.ReasonCode != "" || outcome.Message != "" {
		t.Fatalf("mixed outcome = %+v (found %t, err %v)", outcome, found, err)
	}
	var n int
	if err := store.SQL().QueryRow(`SELECT COUNT(*) FROM query_runs r JOIN query_results q ON r.id=q.run_id
        WHERE r.status='success' AND r.query_id=? AND r.snapshot_id<>?`, allowed, run.SnapshotID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("expected new joinable success, got %d: %v", n, err)
	}
	if ts := lastSuccess(); ts <= 1 {
		t.Error("recovery did not advance last success")
	}

	registry.SetLastSuccessfulCollection(tgt.Name, 2)
	collect(next, "not_in_catalog")
	outcome, found, err = store.GetCycleOutcome(tgt.Name)
	if err != nil || !found || outcome.Status != "success" || lastSuccess() != 2 {
		t.Errorf("pre-filtered outcome=%+v found=%t err=%v last success=%v", outcome, found, err, lastSuccess())
	}
}
