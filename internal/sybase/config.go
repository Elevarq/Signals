//go:build ase_freetds

package sybase

// Configuration-environment collector (#1088, B1-B5 of
// specifications/sybase-ase-config-collector.md). Every catalog source
// is live-verified; see the issue's probe evidence. Read-only catalog
// selects throughout (INV-ACC-03).

import (
	"context"
	"fmt"

	"github.com/minus5/gofreetds"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// configParameterAllowList is the B3 allow-list: semantics-relevant
// server parameters only — the snapshot never dumps the whole
// configuration surface.
var configParameterAllowList = []string{
	"default character set id",
	"default sortorder id",
	"identity burning set factor",
	"page utilization percent",
}

// CollectConfiguration collects the configuration-environment area.
func CollectConfiguration(ctx context.Context, cfg Config) (*migrationsnapshot.ConfigArea, error) {
	if cfg.Host == "" || cfg.Port <= 0 || cfg.User == "" || len(cfg.Databases) == 0 {
		return nil, fmt.Errorf("%w: host/port/user and at least one database are required", ErrInvalidConfig)
	}
	area := &migrationsnapshot.ConfigArea{
		SchemaVersion: migrationsnapshot.ConfigAreaSchemaVersion,
		Status:        migrationsnapshot.StatusCollected,
	}
	conn, err := freetds.NewConn(fmt.Sprintf(
		"host=%s:%d;user=%s;pwd=%s;compatibility_mode=sybase", cfg.Host, cfg.Port, cfg.User, cfg.Password))
	if err != nil {
		return area, fmt.Errorf("%w: %v", ErrConnect, err)
	}
	defer conn.Close()

	if err := collectServerEnvironment(conn, &area.Server); err != nil {
		// A failed master-catalog read classifies the whole area (spec
		// failure conditions) — never a partial fabrication.
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = err.Error()
		return area, nil
	}
	// The collector's own negotiated protocol — a client-side fact,
	// labeled as such (FreeTDS db-lib speaks TDS 5.0 to ASE).
	area.Server.ClientProtocol = "freetds-dblib/tds-5.0"

	if err := collectDevices(conn, area); err != nil {
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = err.Error()
		return area, nil
	}

	for _, db := range cfg.Databases {
		scope := migrationsnapshot.DatabaseOptions{Name: db, Status: migrationsnapshot.StatusCollected}
		if !identName.MatchString(db) {
			scope.Status = migrationsnapshot.StatusUnavailable
			scope.StatusDetail = "unsupported database identifier"
		} else if err := collectDatabaseOptions(conn, db, area.Server.PageSize, &scope); err != nil {
			scope.Status = migrationsnapshot.StatusUnavailable
			scope.StatusDetail = err.Error()
		}
		area.Databases = append(area.Databases, scope)
	}
	return area, nil
}

// collectServerEnvironment reads the B1/B2/B3 server facts.
func collectServerEnvironment(conn *freetds.Conn, s *migrationsnapshot.ServerEnvironment) error {
	rs, err := conn.Exec(`select @@version, @@maxpagesize`)
	if err != nil {
		return fmt.Errorf("server identity: %w", err)
	}
	if rs[0].Next() {
		if err := rs[0].Scan(&s.VersionString, &s.PageSize); err != nil {
			return fmt.Errorf("server identity scan: %w", err)
		}
	}

	// B2 — charset (config 131) and sort order (config 123), each
	// resolved through syscharsets; the sort order carries its verbatim
	// description and the derived tri-state case sensitivity.
	rs, err = conn.Exec(`
select cs.name from master..sysconfigures cfg, master..syscharsets cs
where cfg.config = 131 and cs.id = cfg.value and cs.type between 1001 and 1999`)
	if err != nil {
		return fmt.Errorf("default charset: %w", err)
	}
	if rs[0].Next() {
		if err := rs[0].Scan(&s.DefaultCharset); err != nil {
			return fmt.Errorf("default charset scan: %w", err)
		}
	}
	rs, err = conn.Exec(`
select cs.name, cs.description from master..sysconfigures cfg, master..syscharsets cs
where cfg.config = 123 and cs.id = cfg.value and cs.type >= 2000`)
	if err != nil {
		return fmt.Errorf("default sort order: %w", err)
	}
	if rs[0].Next() {
		if err := rs[0].Scan(&s.DefaultSortOrder, &s.SortOrderDescription); err != nil {
			return fmt.Errorf("default sort order scan: %w", err)
		}
	}
	s.CaseSensitive = migrationsnapshot.CaseSensitivityFor(s.DefaultSortOrder)

	// B3 — allow-listed run values from syscurconfigs. An absent
	// parameter is simply absent, not an error. Names are compile-time
	// constants from the allow-list, never user input.
	for _, name := range configParameterAllowList {
		rs, err = conn.Exec(fmt.Sprintf(`
select cu.value from master..sysconfigures co, master..syscurconfigs cu
where co.config = cu.config and co.name = '%s'`, name))
		if err != nil {
			return fmt.Errorf("parameter %s: %w", name, err)
		}
		if rs[0].Next() {
			var v int
			if err := rs[0].Scan(&v); err != nil {
				return fmt.Errorf("parameter %s scan: %w", name, err)
			}
			s.Parameters = append(s.Parameters, migrationsnapshot.ConfigParameter{Name: name, Value: v})
		}
	}
	return nil
}

// collectDevices reads B5: physical database devices (status bit 2).
func collectDevices(conn *freetds.Conn, area *migrationsnapshot.ConfigArea) error {
	rs, err := conn.Exec(`select name, phyname, status from master..sysdevices where status & 2 = 2`)
	if err != nil {
		return fmt.Errorf("devices: %w", err)
	}
	for rs[0].Next() {
		var d migrationsnapshot.Device
		if err := rs[0].Scan(&d.Name, &d.PhysicalName, &d.RawStatus); err != nil {
			return fmt.Errorf("devices scan: %w", err)
		}
		area.Devices = append(area.Devices, d)
	}
	return nil
}

// collectDatabaseOptions reads B4 for one database: the live-verified
// sysdatabases status bits (select into = 4, trunc log on chkpt = 8,
// ddl in tran = 512) with the raw values preserved, and the allocated
// size from sysusages (size is in server pages; bytes = pages x page
// size, live-verified).
func collectDatabaseOptions(conn *freetds.Conn, db string, pageSize int, scope *migrationsnapshot.DatabaseOptions) error {
	// db passed identName above; never arbitrary input. The explicit
	// convert(int, ...) avoids a db-lib smallint conversion overflow at
	// the int16 minimum (status2 = -32768, observed live as Msg 20049).
	rs, err := conn.Exec(fmt.Sprintf(`
select convert(int, d.status), convert(int, d.status2),
       (select convert(int, sum(u.size)) from master..sysusages u where u.dbid = d.dbid)
from master..sysdatabases d where d.name = '%s'`, db))
	if err != nil {
		return fmt.Errorf("database options: %w", err)
	}
	if !rs[0].Next() {
		return fmt.Errorf("database %s not present in sysdatabases", db)
	}
	var pages *int
	if err := rs[0].Scan(&scope.RawStatus, &scope.RawStatus2, &pages); err != nil {
		return fmt.Errorf("database options scan: %w", err)
	}
	scope.SelectInto = scope.RawStatus&4 != 0
	scope.TruncLog = scope.RawStatus&8 != 0
	scope.DDLInTran = scope.RawStatus&512 != 0
	if pages != nil {
		scope.SizePages = *pages
		scope.SizeBytes = int64(*pages) * int64(pageSize)
	}
	return nil
}
