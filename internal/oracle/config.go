// Configuration-environment collector for Oracle (#1080, B1-B4 of
// specifications/oracle-config-collector.md). The v$ views are SYS-owned
// and need the documented grants (scripts/dev/oracle-fixture-config.sql,
// applied AS SYSDBA); a missing grant is a named gap, never a silent
// skip (B1). Read-only throughout (INV-OCC-03).

package oracle

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	go_ora "github.com/sijms/go-ora/v2"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// oracleParameterAllowList is the B4 allow-list.
var oracleParameterAllowList = []string{
	"compatible", "optimizer_features_enable", "max_string_size", "db_block_size",
}

// readServerFacts is the grant-gated v$ read seam (fault-injectable in
// AC-OCC-04). It returns the banner and identity facts as parameters.
var readServerFacts = func(ctx context.Context, db *sql.DB) (banner string, facts []migrationsnapshot.ConfigParameter, err error) {
	if err := db.QueryRowContext(ctx,
		`select banner_full from v$version where rownum = 1`).Scan(&banner); err != nil {
		return "", nil, fmt.Errorf("v$version: %w", err)
	}
	var dbid int64
	var name, role, platform string
	if err := db.QueryRowContext(ctx,
		`select dbid, name, database_role, platform_name from v$database`).Scan(&dbid, &name, &role, &platform); err != nil {
		return banner, nil, fmt.Errorf("v$database: %w", err)
	}
	var edition, version string
	if err := db.QueryRowContext(ctx,
		`select edition, version_full from v$instance`).Scan(&edition, &version); err != nil {
		return banner, nil, fmt.Errorf("v$instance: %w", err)
	}
	return banner, []migrationsnapshot.ConfigParameter{
		{Name: "dbid", Value: int(dbid)},
		{Name: "database_name", TextValue: name},
		{Name: "database_role", TextValue: role},
		{Name: "platform", TextValue: platform},
		{Name: "edition", TextValue: edition},
		{Name: "version_full", TextValue: version},
	}, nil
}

// CollectConfiguration collects the configuration-environment area.
func CollectConfiguration(ctx context.Context, cfg Config) (*migrationsnapshot.ConfigArea, error) {
	if cfg.Host == "" || cfg.Service == "" || cfg.User == "" {
		return nil, fmt.Errorf("%w: host, service and user are required", ErrInvalidConfig)
	}
	area := &migrationsnapshot.ConfigArea{
		SchemaVersion: migrationsnapshot.ConfigAreaSchemaVersion,
		Status:        migrationsnapshot.StatusCollected,
	}
	conn := go_ora.BuildUrl(cfg.Host, cfg.Port, cfg.Service, cfg.User, cfg.Password, nil)
	db, err := sql.Open("oracle", conn)
	if err != nil {
		return area, fmt.Errorf("connect: %w", err)
	}
	defer func() { _ = db.Close() }()

	// B2 — the FULL NLS set, verbatim: identity-critical, an unreadable
	// set classifies the whole area.
	rows, err := db.QueryContext(ctx,
		`select parameter, value from nls_database_parameters order by parameter`)
	if err != nil {
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = fmt.Sprintf("nls_database_parameters: %v", err)
		return area, nil
	}
	nlsSort := ""
	for rows.Next() {
		var name string
		var value *string
		if err := rows.Scan(&name, &value); err != nil {
			_ = rows.Close()
			area.Status = migrationsnapshot.StatusUnavailable
			area.StatusDetail = fmt.Sprintf("nls scan: %v", err)
			return area, nil
		}
		v := ""
		if value != nil {
			v = *value
		}
		area.Server.Parameters = append(area.Server.Parameters,
			migrationsnapshot.ConfigParameter{Name: "nls:" + name, TextValue: v})
		switch name {
		case "NLS_CHARACTERSET":
			area.Server.DefaultCharset = v
		case "NLS_SORT":
			nlsSort = v
			area.Server.DefaultSortOrder = v
		}
	}
	_ = rows.Close()
	if area.Server.DefaultCharset == "" {
		area.Status = migrationsnapshot.StatusUnavailable
		area.StatusDetail = "NLS_CHARACTERSET missing from nls_database_parameters"
		return area, nil
	}
	area.Server.CaseSensitive = OracleCaseSensitivity(nlsSort)

	// B1 — grant-gated server identity; a missing grant is a named gap
	// while the NLS core stands.
	banner, facts, err := readServerFacts(ctx, db)
	area.Server.VersionString = banner
	if err != nil {
		area.StatusDetail = "server facts unavailable: " + err.Error()
	} else {
		area.Server.Parameters = append(area.Server.Parameters, facts...)
	}

	// B5 (increment 2) — datafile layout under the documented grant; a
	// missing grant is a named gap while the rest stands.
	if dfRows, err := db.QueryContext(ctx,
		`select tablespace_name, file_name, bytes from dba_data_files order by tablespace_name, file_name`); err != nil {
		if area.StatusDetail == "" {
			area.StatusDetail = "datafiles unavailable: " + err.Error()
		}
	} else {
		for dfRows.Next() {
			var d migrationsnapshot.Device
			if err := dfRows.Scan(&d.Name, &d.PhysicalName, &d.SizeBytes); err != nil {
				_ = dfRows.Close()
				area.Status = migrationsnapshot.StatusUnavailable
				area.StatusDetail = fmt.Sprintf("datafiles scan: %v", err)
				return area, nil
			}
			area.Devices = append(area.Devices, d)
		}
		_ = dfRows.Close()
	}

	// B4 — allow-listed v$parameter values (same grant family as B1).
	for _, name := range oracleParameterAllowList {
		var value string
		err := db.QueryRowContext(ctx,
			`select value from v$parameter where name = :1`, name).Scan(&value)
		if err != nil {
			if area.StatusDetail == "" {
				area.StatusDetail = fmt.Sprintf("v$parameter unavailable: %v", err)
			}
			break
		}
		area.Server.Parameters = append(area.Server.Parameters,
			migrationsnapshot.ConfigParameter{Name: name, TextValue: value})
		if name == "db_block_size" {
			var bs int
			if _, scanErr := fmt.Sscanf(value, "%d", &bs); scanErr == nil {
				area.Server.PageSize = bs
			}
		}
	}
	return area, nil
}

// OracleCaseSensitivity derives the tri-state case sensitivity from
// NLS_SORT (B3): BINARY is case-sensitive, a _CI/_AI sort is not,
// anything else is unknown (nil) — never guessed.
func OracleCaseSensitivity(nlsSort string) *bool {
	t, f := true, false
	switch {
	case nlsSort == "BINARY":
		return &t
	case strings.HasSuffix(nlsSort, "_CI"), strings.HasSuffix(nlsSort, "_AI"):
		return &f
	}
	return nil
}
