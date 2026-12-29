// Replication-posture collector (#1133, B1-B5 of
// specifications/pg-replication-collector.md). Facts only — the
// pg_upgrade-vs-dump-vs-logical decision is downstream (epic #1128
// boundary). Read-only.

package postgres

import (
	"context"
	"fmt"
	"sort"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// CollectReplication collects the replication-posture area.
func CollectReplication(ctx context.Context, cfg Config) (*migrationsnapshot.ReplicationArea, error) {
	// Cluster/database-scoped area: schemas are not required here.
	if cfg.Host == "" || cfg.DBName == "" || cfg.User == "" {
		return nil, fmt.Errorf("%w: host, dbname and user are required", ErrInvalidConfig)
	}
	area := &migrationsnapshot.ReplicationArea{
		SchemaVersion: migrationsnapshot.ReplicationAreaSchemaVersion,
		Status:        migrationsnapshot.StatusCollected,
	}
	db, err := openDB(cfg)
	if err != nil {
		return area, err
	}
	defer func() { _ = db.Close() }()

	fail := func(what string, err error) (*migrationsnapshot.ReplicationArea, error) {
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = fmt.Sprintf("%s: %v", what, err)
		return area, nil
	}

	// B1 — the replication GUC family, verbatim.
	if err := db.QueryRowContext(ctx, `
select current_setting('wal_level'), current_setting('max_replication_slots'),
       current_setting('max_wal_senders'), current_setting('synchronous_standby_names')`).
		Scan(&area.WALLevel, &area.MaxReplicationSlots, &area.MaxWALSenders, &area.SyncStandbyNames); err != nil {
		return fail("replication GUCs", err)
	}

	// B2 — slots.
	rows, err := db.QueryContext(ctx,
		`select slot_name, coalesce(plugin, ''), slot_type, active from pg_replication_slots order by slot_name`)
	if err != nil {
		return fail("pg_replication_slots", err)
	}
	for rows.Next() {
		var s migrationsnapshot.ReplicationSlot
		if err := rows.Scan(&s.Name, &s.Plugin, &s.Type, &s.Active); err != nil {
			_ = rows.Close()
			return fail("pg_replication_slots scan", err)
		}
		area.Slots = append(area.Slots, s)
	}
	if err := rows.Close(); err != nil {
		return fail("pg_replication_slots close", err)
	}

	// B3 — publications and subscriptions.
	rows, err = db.QueryContext(ctx, `select pubname, puballtables from pg_publication order by pubname`)
	if err != nil {
		return fail("pg_publication", err)
	}
	for rows.Next() {
		var p migrationsnapshot.Publication
		if err := rows.Scan(&p.Name, &p.AllTables); err != nil {
			_ = rows.Close()
			return fail("pg_publication scan", err)
		}
		area.Publications = append(area.Publications, p)
	}
	if err := rows.Close(); err != nil {
		return fail("pg_publication close", err)
	}
	rows, err = db.QueryContext(ctx, `select subname, subenabled from pg_subscription order by subname`)
	if err != nil {
		return fail("pg_subscription", err)
	}
	for rows.Next() {
		var s migrationsnapshot.Subscription
		if err := rows.Scan(&s.Name, &s.Enabled); err != nil {
			_ = rows.Close()
			return fail("pg_subscription scan", err)
		}
		area.Subscriptions = append(area.Subscriptions, s)
	}
	if err := rows.Close(); err != nil {
		return fail("pg_subscription close", err)
	}

	// B4 — standby count (volatile point-in-time fact).
	if err := db.QueryRowContext(ctx,
		`select count(*) from pg_stat_replication`).Scan(&area.StandbyCount); err != nil {
		return fail("pg_stat_replication", err)
	}

	// B5 — size inputs: names and bytes only.
	if err := db.QueryRowContext(ctx,
		`select pg_database_size(current_database())`).Scan(&area.DatabaseSizeBytes); err != nil {
		return fail("pg_database_size", err)
	}
	rows, err = db.QueryContext(ctx, `
select c.relname, pg_total_relation_size(c.oid)
from pg_class c join pg_namespace n on n.oid = c.relnamespace
where c.relkind = 'r' and n.nspname not in ('pg_catalog', 'information_schema') and n.nspname not like 'pg_toast%'
order by pg_total_relation_size(c.oid) desc, c.relname
limit 10`)
	if err != nil {
		return fail("top relations", err)
	}
	for rows.Next() {
		var r migrationsnapshot.RelationSize
		if err := rows.Scan(&r.Name, &r.Bytes); err != nil {
			_ = rows.Close()
			return fail("top relations scan", err)
		}
		area.TopRelations = append(area.TopRelations, r)
	}
	if err := rows.Close(); err != nil {
		return fail("top relations close", err)
	}
	sort.Slice(area.TopRelations, func(i, j int) bool {
		if area.TopRelations[i].Bytes != area.TopRelations[j].Bytes {
			return area.TopRelations[i].Bytes > area.TopRelations[j].Bytes
		}
		return area.TopRelations[i].Name < area.TopRelations[j].Name
	})
	return area, nil
}
