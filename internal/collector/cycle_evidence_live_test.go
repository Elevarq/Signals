//go:build integration

package collector

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/elevarq/signals/internal/config"
	"github.com/jackc/pgx/v5"
)

// The CI pg_monitor role can read pg_settings but not pg_statistic_ext_data.
// Use actual PostgreSQL permission checks without altering its grants.
func TestIntegration_CyclePermissionSkips(t *testing.T) {
	checkPermissionSkips(t, integrationMonitorTarget(t), "pg_statistic_ext_data_v1", "privilege_owner_only", "pg_settings_v1")
}

func integrationMonitorTarget(t *testing.T) config.TargetConfig {
	t.Helper()
	dsn := os.Getenv("SIGNALS_TEST_PG_DSN")
	if dsn == "" {
		t.Skip("requires SIGNALS_TEST_PG_DSN with the CI monitoring role")
	}
	pc, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal("invalid test DSN")
	}
	const passVar = "SIGNALS_SKIP_TEST_PASSWORD"
	t.Setenv(passVar, pc.Password)
	tgt := config.TargetConfig{Name: "pg-restricted", Host: pc.Host, Port: int(pc.Port), User: pc.User, DBName: pc.Database,
		Engine: config.EnginePostgreSQL, Enabled: true, SSLMode: "verify-full", PasswordEnv: passVar}
	if pc.TLSConfig == nil {
		tgt.SSLMode = "disable"
	}
	return tgt
}

// Restart against a recent mixed snapshot. R091 must defer the full baseline
// without losing it or forcing it on the other target. Move persisted times
// between real ticks to exercise the default 60s floor without a long sleep.
func TestIntegration_CyclePermissionSkips_DeferredBaseline(t *testing.T) {
	recent := integrationMonitorTarget(t)
	recent.Collectors = config.TargetCollectorConfig{Profile: config.ProfileCustom, Include: []string{"pg_version_v1", "pg_statistic_ext_data_v1"}}
	fresh := recent
	fresh.Name = "pg-fresh"
	fresh.Collectors.Include = []string{"pg_version_v1"}
	store := tempStore(t)
	prior := New(store, nil, time.Hour, 7)
	if err := prior.collectTarget(t.Context(), recent, true, false, "", ""); err != nil {
		t.Fatal(err)
	}
	prior.closePools()

	c := New(store, []config.TargetConfig{recent, fresh}, 200*time.Millisecond, 7)
	defer c.closePools()
	ctx, stop := context.WithTimeout(t.Context(), 15*time.Second)
	defer stop()
	check := func(name string, snapshots, successes int) {
		t.Helper()
		var gotSnapshots, gotSuccesses int
		err := store.SQL().QueryRow(`SELECT COUNT(DISTINCT s.id), COUNT(DISTINCT q.run_id)
			FROM targets t JOIN snapshots s ON s.target_id=t.id
			LEFT JOIN query_runs r ON r.snapshot_id=s.id AND r.query_id='pg_version_v1' AND r.status='success'
			LEFT JOIN query_results q ON q.run_id=r.id WHERE t.name=?`, name).Scan(&gotSnapshots, &gotSuccesses)
		if err != nil || gotSnapshots != snapshots || gotSuccesses != successes {
			t.Fatalf("%s snapshots=%d version results=%d, want %d and %d: %v", name, gotSnapshots, gotSuccesses, snapshots, successes, err)
		}
	}
	check(recent.Name, 1, 1)
	ticks := 0
	c.SetAfterCycle(func(context.Context) {
		if ctx.Err() != nil {
			return
		}
		ticks++
		check(fresh.Name, 1, 1) // baseline at startup, then no work due
		switch ticks {
		case 1:
			check(recent.Name, 1, 1) // R091 suppressed startup
			if err := c.PauseTarget(recent.Name, "maintenance", "operator"); err != nil {
				t.Fatal(err)
			}
		case 2:
			check(recent.Name, 1, 1) // R097 still applies after R091 expires
			c.ResumeTarget(recent.Name, "operator")
		case 3:
			check(recent.Name, 2, 2) // deferred baseline, despite six-hour cadence
		case 4:
			check(recent.Name, 2, 2) // no standalone retry of the optional denied query
			outcome, found, err := store.GetCycleOutcome(recent.Name)
			if err != nil || !found || outcome.Status != "success" || outcome.Category != "" {
				t.Fatalf("after baseline got %+v, found=%t, err=%v", outcome, found, err)
			}
			stop()
			return
		}
		past := time.Now().UTC().Add(-61 * time.Second).Format(time.RFC3339)
		for _, stmt := range []string{"UPDATE snapshots SET collected_at=?", "UPDATE query_runs SET collected_at=?"} {
			if _, err := store.SQL().Exec(stmt, past); err != nil {
				t.Fatal(err)
			}
		}
	})
	c.Run(ctx)
	if ticks != 4 {
		t.Fatalf("expected four cycles, got %d", ticks)
	}
}
