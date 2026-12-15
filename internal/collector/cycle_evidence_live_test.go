//go:build integration

package collector

import (
	"os"
	"testing"

	"github.com/elevarq/signals/internal/config"
	"github.com/jackc/pgx/v5"
)

// The CI pg_monitor role can read pg_settings but not pg_statistic_ext_data.
// Use actual PostgreSQL permission checks without altering its grants.
func TestIntegration_CyclePermissionSkips(t *testing.T) {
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
	checkPermissionSkips(t, tgt, "pg_statistic_ext_data_v1", "privilege_owner_only", "pg_settings_v1")
}
