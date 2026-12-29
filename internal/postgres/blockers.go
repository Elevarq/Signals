// Upgrade-blocker facts collector (#1132, B1-B7 of
// specifications/pg-blockers-collector.md). Counts and names only —
// never large-object contents or row data (INV-PBC-01). Read-only.

package postgres

import (
	"context"
	"fmt"
	"sort"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// CollectUpgradeBlockers collects the upgrade-blockers area.
func CollectUpgradeBlockers(ctx context.Context, cfg Config) (*migrationsnapshot.BlockerArea, error) {
	// Database/cluster-scoped area: schemas are not required here.
	if cfg.Host == "" || cfg.DBName == "" || cfg.User == "" {
		return nil, fmt.Errorf("%w: host, dbname and user are required", ErrInvalidConfig)
	}
	area := &migrationsnapshot.BlockerArea{
		SchemaVersion: migrationsnapshot.BlockerAreaSchemaVersion,
		Status:        migrationsnapshot.StatusCollected,
	}
	db, err := openDB(cfg)
	if err != nil {
		return area, err
	}
	defer func() { _ = db.Close() }()

	fail := func(what string, err error) (*migrationsnapshot.BlockerArea, error) {
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = fmt.Sprintf("%s: %v", what, err)
		return area, nil
	}

	// B1 — prepared transactions.
	rows, err := db.QueryContext(ctx, `select gid, owner, database from pg_prepared_xacts order by gid`)
	if err != nil {
		return fail("pg_prepared_xacts", err)
	}
	for rows.Next() {
		var p migrationsnapshot.PreparedXact
		if err := rows.Scan(&p.GID, &p.Owner, &p.Database); err != nil {
			_ = rows.Close()
			return fail("pg_prepared_xacts scan", err)
		}
		area.Prepared = append(area.Prepared, p)
	}
	if err := rows.Close(); err != nil {
		return fail("pg_prepared_xacts close", err)
	}
	area.PreparedCount = len(area.Prepared)

	// B2 — tablespaces with locations.
	rows, err = db.QueryContext(ctx,
		`select spcname, coalesce(pg_tablespace_location(oid), '') from pg_tablespace order by spcname`)
	if err != nil {
		return fail("pg_tablespace", err)
	}
	for rows.Next() {
		var ts migrationsnapshot.Tablespace
		if err := rows.Scan(&ts.Name, &ts.Location); err != nil {
			_ = rows.Close()
			return fail("pg_tablespace scan", err)
		}
		area.Tablespaces = append(area.Tablespaces, ts)
	}
	if err := rows.Close(); err != nil {
		return fail("pg_tablespace close", err)
	}
	sort.Slice(area.Tablespaces, func(i, j int) bool { return area.Tablespaces[i].Name < area.Tablespaces[j].Name })

	// B3 — reg*-typed user columns.
	rows, err = db.QueryContext(ctx, `
select c.relname, a.attname, t.typname
from pg_attribute a
join pg_class c on c.oid = a.attrelid and c.relkind = 'r'
join pg_namespace n on n.oid = c.relnamespace
join pg_type t on t.oid = a.atttypid
where t.typname like 'reg%' and t.typnamespace = 'pg_catalog'::regnamespace
  and a.attnum > 0 and not a.attisdropped
  and n.nspname not in ('pg_catalog', 'information_schema') and n.nspname not like 'pg_toast%'
order by c.relname, a.attname`)
	if err != nil {
		return fail("reg columns", err)
	}
	for rows.Next() {
		var rc migrationsnapshot.RegColumn
		if err := rows.Scan(&rc.Table, &rc.Column, &rc.Type); err != nil {
			_ = rows.Close()
			return fail("reg columns scan", err)
		}
		area.RegColumns = append(area.RegColumns, rc)
	}
	if err := rows.Close(); err != nil {
		return fail("reg columns close", err)
	}

	// B4 — large objects counted, never read.
	if err := db.QueryRowContext(ctx,
		`select count(*) from pg_largeobject_metadata`).Scan(&area.LargeObjectCount); err != nil {
		return fail("pg_largeobject_metadata", err)
	}

	// B5 — the public-schema ACL verbatim.
	var acl *string
	if err := db.QueryRowContext(ctx,
		`select nspacl::text from pg_namespace where nspname = 'public'`).Scan(&acl); err != nil {
		return fail("public schema acl", err)
	}
	if acl != nil {
		area.PublicSchemaACL = *acl
	}

	// B6 — event triggers.
	rows, err = db.QueryContext(ctx, `
select evtname, evtevent, evtfoid::regprocedure::text from pg_event_trigger order by evtname`)
	if err != nil {
		return fail("pg_event_trigger", err)
	}
	for rows.Next() {
		var ev migrationsnapshot.EventTrigger
		if err := rows.Scan(&ev.Name, &ev.Event, &ev.Function); err != nil {
			_ = rows.Close()
			return fail("pg_event_trigger scan", err)
		}
		area.EventTriggers = append(area.EventTriggers, ev)
	}
	if err := rows.Close(); err != nil {
		return fail("pg_event_trigger close", err)
	}

	// B7 — matviews with populated state.
	rows, err = db.QueryContext(ctx, `
select c.relname, c.relispopulated
from pg_class c join pg_namespace n on n.oid = c.relnamespace
where c.relkind = 'm' and n.nspname not in ('pg_catalog', 'information_schema')
order by c.relname`)
	if err != nil {
		return fail("matviews", err)
	}
	for rows.Next() {
		var mv migrationsnapshot.MatView
		if err := rows.Scan(&mv.Name, &mv.Populated); err != nil {
			_ = rows.Close()
			return fail("matviews scan", err)
		}
		area.MatViews = append(area.MatViews, mv)
	}
	if err := rows.Close(); err != nil {
		return fail("matviews close", err)
	}
	return area, nil
}
