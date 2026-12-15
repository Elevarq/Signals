package collector

import (
	"context"
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/clickhouse"
	"github.com/elevarq/signals/internal/config"
	"github.com/elevarq/signals/internal/db"
	"github.com/elevarq/signals/internal/singlestore"
)

// CollectPayloadBoundary exposes the actual SQLite result to the external
// test package, which can import the exporter without an import cycle.
func CollectPayloadBoundary(t *testing.T, engine string, limit int) (*db.DB, string, string) {
	t.Helper()
	var atID, overID, overSQL string
	run := func(_ context.Context, sql string) ([]map[string]any, error) {
		// The uncompressed NDJSON includes the final newline.
		n := 8192 - len(`{"value":""}`) - 1
		if sql == overSQL {
			n++
		}
		return []map[string]any{{"value": strings.Repeat("x", n)}}, nil
	}
	var option CollectorOption
	if engine == config.EngineClickHouse {
		cat := clickhouse.Catalog()
		atID, overID, overSQL = cat[0].ID, cat[1].ID, cat[1].SQL
		option = WithClickHouseConnectorForTest(func(ctx context.Context, tgt config.TargetConfig) (chConn, error) {
			conn, err := fakeCHConn()(ctx, tgt)
			conn.runner = run
			return conn, err
		})
	} else {
		cat := singlestore.CatalogFor(engine)
		atID, overID, overSQL = cat[0].ID, cat[1].ID, cat[1].SQL
		connect := map[string]ssConnector{
			config.EngineMySQL: fakeMySQLConn(), config.EngineMariaDB: fakeMariaDBConn(), config.EngineSingleStore: fakeSSConn("8.5.22"),
		}[engine]
		option = WithSingleStoreConnectorForTest(func(ctx context.Context, tgt config.TargetConfig) (ssConn, error) {
			conn, err := connect(ctx, tgt)
			conn.runner = run
			return conn, err
		})
	}
	c, store := newTestCollector(t, option, WithMaxQueryResultBytes(limit))
	tgt := config.TargetConfig{Name: engine + "-cap", Host: "db.example", Port: config.DefaultPortForEngine(engine), DBName: "test", User: "monitor", Engine: engine, Enabled: true,
		Collectors: config.TargetCollectorConfig{Profile: config.ProfileCustom, Include: []string{atID, overID}}}
	if err := c.collectTarget(t.Context(), tgt, true, true, "", ""); err != nil {
		t.Fatal(err)
	}
	return store, atID, overID
}
