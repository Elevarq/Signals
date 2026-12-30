package collector

import (
	"context"
	"testing"
	"time"

	"github.com/elevarq/signals/internal/clickhouse"
	"github.com/elevarq/signals/internal/config"
	"github.com/elevarq/signals/internal/db"
	"github.com/elevarq/signals/internal/pgqueries"
	"github.com/elevarq/signals/internal/singlestore"
)

// CollectDiagnostics supplies returned rows at the DB boundary. PostgreSQL has
// no injectable session, so exercise its post-query steps on the same rows.
func CollectDiagnostics(t *testing.T, engine string, enabled, digest bool, inputs map[string][]map[string]any) *db.DB {
	t.Helper()
	opts := []CollectorOption{WithHighSensitivityCollectors(enabled), WithStructuralQueryText(digest)}
	if engine == config.EnginePostgreSQL {
		c, store := newTestCollector(t, opts...)
		target, err := store.UpsertTarget("test", "db.example", 5432, "test", "monitor", "require", "env", "TEST", true)
		if err != nil {
			t.Fatal(err)
		}
		at := time.Now().UTC().Format(time.RFC3339)
		snap := db.Snapshot{ID: "test", TargetID: target, PGVersion: "16", Engine: engine, CollectedAt: at}
		var runs []db.QueryRun
		var results []db.QueryResult
		var data SnapshotData
		for id, rows := range inputs {
			q := pgqueries.ByID(id)
			if q == nil {
				t.Fatal(id)
			}
			if err := store.UpsertQueryCatalog(db.QueryCatalogRow{QueryID: id, RetentionClass: "short"}); err != nil {
				t.Fatal(err)
			}
			redactStatementSecretsIfNeeded(q.ID, rows)
			redactHighSensitivityColumnsIfNeeded(*q, rows, c.highSensitivityEnabled)
			body, compressed, size, err := db.EncodeNDJSON(rows)
			if err != nil {
				t.Fatal(err)
			}
			populateSnapshotField(&data, id, rows)
			runs = append(runs, db.QueryRun{ID: id, QueryID: id, SnapshotID: snap.ID, TargetID: target, Status: "success", RowCount: len(rows), CollectedAt: at, CreatedAt: at})
			results = append(results, db.QueryResult{RunID: id, Payload: body, Compressed: compressed, SizeBytes: size})
		}
		snap.Payload, err = MarshalPayload(&data)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.InsertCollectionAtomic(snap, runs, results); err != nil {
			t.Fatal(err)
		}
		return store
	}

	ids := map[string]string{}
	run := func(_ context.Context, sql string) ([]map[string]any, error) { return inputs[ids[sql]], nil }
	if engine == config.EngineClickHouse {
		for _, item := range clickhouse.Catalog() {
			ids[item.SQL] = item.ID
		}
		opts = append(opts, WithClickHouseConnectorForTest(func(ctx context.Context, tgt config.TargetConfig) (chConn, error) {
			conn, err := fakeCHConn()(ctx, tgt)
			conn.runner = run
			return conn, err
		}))
	} else {
		for _, item := range singlestore.CatalogFor(engine) {
			ids[item.SQL] = item.ID
		}
		connect := map[string]ssConnector{config.EngineMySQL: fakeMySQLConn(), config.EngineMariaDB: fakeMariaDBConn(), config.EngineSingleStore: fakeSSConn("8.5.22")}[engine]
		opts = append(opts, WithSingleStoreConnectorForTest(func(ctx context.Context, tgt config.TargetConfig) (ssConn, error) {
			conn, err := connect(ctx, tgt)
			conn.runner = run
			return conn, err
		}))
	}
	c, store := newTestCollector(t, opts...)
	tgt := config.TargetConfig{Name: "test", Host: "db.example", Port: config.DefaultPortForEngine(engine), DBName: "test", User: "monitor", Engine: engine, Enabled: true}
	if err := c.collectTarget(t.Context(), tgt, true, true, "", ""); err != nil {
		t.Fatal(err)
	}
	return store
}
