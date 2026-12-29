// Extension-inventory collector (#1130, B1-B3 of
// specifications/pg-extension-collector.md). Facts only — target
// availability is downstream (epic #1128 boundary). Read-only.

package postgres

import (
	"context"
	"fmt"
	"sort"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// CollectExtensions collects the extension-inventory area.
func CollectExtensions(ctx context.Context, cfg Config) (*migrationsnapshot.ExtensionArea, error) {
	// Database-scoped area: schemas are not required here.
	if cfg.Host == "" || cfg.DBName == "" || cfg.User == "" {
		return nil, fmt.Errorf("%w: host, dbname and user are required", ErrInvalidConfig)
	}
	area := &migrationsnapshot.ExtensionArea{
		SchemaVersion: migrationsnapshot.ExtensionAreaSchemaVersion,
		Status:        migrationsnapshot.StatusCollected,
	}
	db, err := openDB(cfg)
	if err != nil {
		return area, err
	}
	defer func() { _ = db.Close() }()

	// B1 + B2 — installed extensions with the available pair.
	rows, err := db.QueryContext(ctx, `
select e.extname, e.extversion, n.nspname, e.extrelocatable, a.default_version
from pg_extension e
join pg_namespace n on n.oid = e.extnamespace
left join pg_available_extensions a on a.name = e.extname
order by e.extname`)
	if err != nil {
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = fmt.Sprintf("pg_extension: %v", err)
		return area, nil
	}
	for rows.Next() {
		var e migrationsnapshot.ExtensionFact
		var avail *string
		if err := rows.Scan(&e.Name, &e.Version, &e.Schema, &e.Relocatable, &avail); err != nil {
			_ = rows.Close()
			area.Status = migrationsnapshot.StatusUnavailable
			area.StatusDetail = fmt.Sprintf("pg_extension scan: %v", err)
			area.Extensions = nil
			return area, nil
		}
		if avail != nil {
			e.Available = *avail
		}
		area.Extensions = append(area.Extensions, e)
	}
	if err := rows.Close(); err != nil {
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = fmt.Sprintf("pg_extension close: %v", err)
		return area, nil
	}

	// B3 — requires-edges between extensions.
	rows, err = db.QueryContext(ctx, `
select e.extname, r.extname
from pg_depend d
join pg_extension e on e.oid = d.objid and d.classid = 'pg_extension'::regclass
join pg_extension r on r.oid = d.refobjid and d.refclassid = 'pg_extension'::regclass
where d.deptype = 'n'
order by e.extname, r.extname`)
	if err != nil {
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = fmt.Sprintf("pg_depend: %v", err)
		return area, nil
	}
	for rows.Next() {
		var dep migrationsnapshot.ExtensionDep
		if err := rows.Scan(&dep.Extension, &dep.Requires); err != nil {
			_ = rows.Close()
			area.Status = migrationsnapshot.StatusUnavailable
			area.StatusDetail = fmt.Sprintf("pg_depend scan: %v", err)
			area.Requires = nil
			return area, nil
		}
		area.Requires = append(area.Requires, dep)
	}
	if err := rows.Close(); err != nil {
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = fmt.Sprintf("pg_depend close: %v", err)
		return area, nil
	}
	sort.Slice(area.Requires, func(i, j int) bool {
		if area.Requires[i].Extension != area.Requires[j].Extension {
			return area.Requires[i].Extension < area.Requires[j].Extension
		}
		return area.Requires[i].Requires < area.Requires[j].Requires
	})
	return area, nil
}
