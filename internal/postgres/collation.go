// Collation-locale collector (#1129, B1-B3 of
// specifications/pg-collation-collector.md). Facts only — the N->M
// upgrade evaluation is downstream (epic #1128 boundary). Read-only.

package postgres

import (
	"context"
	"fmt"
	"sort"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// CollectCollation collects the collation-locale area for the
// connected database.
func CollectCollation(ctx context.Context, cfg Config) (*migrationsnapshot.CollationArea, error) {
	// Database-scoped area: schemas are not required here.
	if cfg.Host == "" || cfg.DBName == "" || cfg.User == "" {
		return nil, fmt.Errorf("%w: host, dbname and user are required", ErrInvalidConfig)
	}
	area := &migrationsnapshot.CollationArea{
		SchemaVersion: migrationsnapshot.CollationAreaSchemaVersion,
		Status:        migrationsnapshot.StatusCollected,
	}
	db, err := openDB(cfg)
	if err != nil {
		return area, err
	}
	defer func() { _ = db.Close() }()

	// B1 — the locale posture, verbatim; absent catalog columns on
	// older majors are honestly absent (version-gated: the columns used
	// here exist since PG 15/17; the dev floor is PG 18).
	var provider string
	var icu, collver *string
	if err := db.QueryRowContext(ctx, `
select datcollate, datctype,
       case datlocprovider when 'c' then 'libc' when 'i' then 'icu' when 'b' then 'builtin' else datlocprovider::text end,
       datlocale, datcollversion
from pg_database where datname = current_database()`).
		Scan(&area.Posture.Collate, &area.Posture.Ctype, &provider, &icu, &collver); err != nil {
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = fmt.Sprintf("pg_database posture: %v", err)
		return area, nil
	}
	area.Posture.Provider = provider
	if provider == "icu" && icu != nil {
		area.Posture.ICULocale = *icu
	}
	if collver != nil {
		area.Posture.CollVersion = *collver
	}

	// B2 — versioned collations enumerated, unversioned counted.
	rows, err := db.QueryContext(ctx, `
select collname,
       case collprovider when 'c' then 'libc' when 'i' then 'icu' when 'b' then 'builtin' when 'd' then 'default' else collprovider::text end,
       collversion
from pg_collation order by collname`)
	if err != nil {
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = fmt.Sprintf("pg_collation: %v", err)
		return area, nil
	}
	for rows.Next() {
		var name, prov string
		var ver *string
		if err := rows.Scan(&name, &prov, &ver); err != nil {
			_ = rows.Close()
			area.Status = migrationsnapshot.StatusUnavailable
			area.StatusDetail = fmt.Sprintf("pg_collation scan: %v", err)
			area.Collations = nil
			return area, nil
		}
		if ver == nil {
			area.UnversionedCount++
			continue
		}
		area.Collations = append(area.Collations,
			migrationsnapshot.CollationFact{Name: name, Provider: prov, Version: *ver})
	}
	if err := rows.Close(); err != nil {
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = fmt.Sprintf("pg_collation close: %v", err)
		return area, nil
	}

	// B3 — collation-dependent indexes (non-default collations).
	rows, err = db.QueryContext(ctx, `
select distinct i.relname, c.collname, c.collversion
from pg_depend d
join pg_class i on i.oid = d.objid and i.relkind = 'i'
join pg_collation c on c.oid = d.refobjid
where d.refclassid = 'pg_collation'::regclass and c.collname <> 'default'
order by i.relname, c.collname`)
	if err != nil {
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = fmt.Sprintf("pg_depend: %v", err)
		return area, nil
	}
	for rows.Next() {
		var dep migrationsnapshot.CollationDepend
		var ver *string
		if err := rows.Scan(&dep.Index, &dep.Collation, &ver); err != nil {
			_ = rows.Close()
			area.Status = migrationsnapshot.StatusUnavailable
			area.StatusDetail = fmt.Sprintf("pg_depend scan: %v", err)
			area.DependentIndexes = nil
			return area, nil
		}
		if ver != nil {
			dep.Version = *ver
		}
		area.DependentIndexes = append(area.DependentIndexes, dep)
	}
	if err := rows.Close(); err != nil {
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = fmt.Sprintf("pg_depend close: %v", err)
		return area, nil
	}
	sort.Slice(area.DependentIndexes, func(i, j int) bool {
		if area.DependentIndexes[i].Index != area.DependentIndexes[j].Index {
			return area.DependentIndexes[i].Index < area.DependentIndexes[j].Index
		}
		return area.DependentIndexes[i].Collation < area.DependentIndexes[j].Collation
	})
	return area, nil
}
