// Config-surface collector (#1131, B1-B4 of
// specifications/pg-config-collector.md). Facts only — the N->M
// parameter evaluation is downstream (epic #1128 boundary). Read-only.

package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"sort"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// fileAttr is one pg_file_settings attribution row.
type fileAttr struct {
	File    string
	Line    int
	Applied bool
}

// readFileSettings is the file-attribution seam (fault-injectable in
// AC-PCS-05): sourcefile/line/applied per setting name.
var readFileSettings = func(ctx context.Context, db *sql.DB) (map[string]fileAttr, error) {
	rows, err := db.QueryContext(ctx,
		`select name, sourcefile, sourceline, applied from pg_file_settings where sourcefile is not null`)
	if err != nil {
		return nil, fmt.Errorf("pg_file_settings: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]fileAttr{}
	for rows.Next() {
		var name, file string
		var line int
		var applied bool
		if err := rows.Scan(&name, &file, &line, &applied); err != nil {
			return nil, fmt.Errorf("pg_file_settings scan: %w", err)
		}
		out[name] = fileAttr{File: file, Line: line, Applied: applied}
	}
	return out, nil
}

// CollectConfigSurface collects the config-surface area.
func CollectConfigSurface(ctx context.Context, cfg Config) (*migrationsnapshot.ConfigSurfaceArea, error) {
	// Cluster/database-scoped area: schemas are not required here.
	if cfg.Host == "" || cfg.DBName == "" || cfg.User == "" {
		return nil, fmt.Errorf("%w: host, dbname and user are required", ErrInvalidConfig)
	}
	area := &migrationsnapshot.ConfigSurfaceArea{
		SchemaVersion: migrationsnapshot.ConfigSurfaceAreaSchemaVersion,
		Status:        migrationsnapshot.StatusCollected,
	}
	db, err := openDB(cfg)
	if err != nil {
		return area, err
	}
	defer func() { _ = db.Close() }()

	// B2 — file attribution first (a denial is a named gap; B1/B3/B4
	// stand without it).
	attrs, err := readFileSettings(ctx, db)
	if err != nil {
		area.StatusDetail = "file attribution unavailable: " + err.Error()
		attrs = nil
	}

	// B1 — non-default settings verbatim; B4 — preload always.
	rows, err := db.QueryContext(ctx, `
select name, setting, coalesce(unit, ''), source, coalesce(boot_val, ''), pending_restart
from pg_settings
where source not in ('default', 'override') or name = 'shared_preload_libraries'
order by name`)
	if err != nil {
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = fmt.Sprintf("pg_settings: %v", err)
		return area, nil
	}
	preloadSeen := false
	for rows.Next() {
		var s migrationsnapshot.SettingFact
		if err := rows.Scan(&s.Name, &s.Setting, &s.Unit, &s.Source, &s.BootVal, &s.PendingRestart); err != nil {
			_ = rows.Close()
			area.Status = migrationsnapshot.StatusUnavailable
			area.StatusDetail = fmt.Sprintf("pg_settings scan: %v", err)
			area.Settings = nil
			return area, nil
		}
		if a, ok := attrs[s.Name]; ok {
			s.SourceFile, s.SourceLine = a.File, a.Line
			applied := a.Applied
			s.Applied = &applied
		}
		if s.Name == "shared_preload_libraries" {
			area.Preload = s
			preloadSeen = true
			if s.Source == "default" {
				continue // B4 records it; B1 excludes defaults.
			}
		}
		area.Settings = append(area.Settings, s)
	}
	if err := rows.Close(); err != nil {
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = fmt.Sprintf("pg_settings close: %v", err)
		return area, nil
	}
	if !preloadSeen {
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = "shared_preload_libraries missing from pg_settings"
		return area, nil
	}
	// Byte-wise canonical order (SQL ORDER BY follows the database
	// collation, which disagrees with byte order on underscores).
	sort.Slice(area.Settings, func(i, j int) bool { return area.Settings[i].Name < area.Settings[j].Name })

	// B3 — per-database/per-role overrides, names resolved (0 = all).
	rows, err = db.QueryContext(ctx, `
select coalesce(d.datname, ''), coalesce(r.rolname, ''), s.setconfig
from pg_db_role_setting s
left join pg_database d on d.oid = s.setdatabase
left join pg_roles r on r.oid = s.setrole
order by 1, 2`)
	if err != nil {
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = fmt.Sprintf("pg_db_role_setting: %v", err)
		return area, nil
	}
	for rows.Next() {
		var o migrationsnapshot.SettingScope
		var raw []byte
		if err := rows.Scan(&o.Database, &o.Role, &raw); err != nil {
			_ = rows.Close()
			area.Status = migrationsnapshot.StatusUnavailable
			area.StatusDetail = fmt.Sprintf("pg_db_role_setting scan: %v", err)
			area.Overrides = nil
			return area, nil
		}
		o.SetConfig = parsePGTextArray(string(raw))
		area.Overrides = append(area.Overrides, o)
	}
	if err := rows.Close(); err != nil {
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = fmt.Sprintf("pg_db_role_setting close: %v", err)
		return area, nil
	}
	sort.Slice(area.Overrides, func(i, j int) bool {
		if area.Overrides[i].Database != area.Overrides[j].Database {
			return area.Overrides[i].Database < area.Overrides[j].Database
		}
		return area.Overrides[i].Role < area.Overrides[j].Role
	})
	return area, nil
}

// parsePGTextArray parses a simple one-dimensional PG text array
// ({a,b,"c d"}) — setconfig entries carry no exotic quoting beyond
// optional double quotes.
func parsePGTextArray(s string) []string {
	if len(s) < 2 || s[0] != '{' || s[len(s)-1] != '}' {
		return nil
	}
	body := s[1 : len(s)-1]
	if body == "" {
		return nil
	}
	var out []string
	cur := ""
	inQuote := false
	for i := 0; i < len(body); i++ {
		c := body[i]
		switch {
		case c == '"':
			inQuote = !inQuote
		case c == '\\' && inQuote && i+1 < len(body):
			i++
			cur += string(body[i])
		case c == ',' && !inQuote:
			out = append(out, cur)
			cur = ""
		default:
			cur += string(c)
		}
	}
	out = append(out, cur)
	return out
}
