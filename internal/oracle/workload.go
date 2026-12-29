// Workload-usage collector for Oracle (#1081, B1-B3 of
// specifications/oracle-workload-collector.md). License-free by design:
// no ASH, no historical-snapshot views, no SQL text — the licensing
// boundary (B3) is enforced by a source-level test on this file, so the
// collection SQL must stay here. Read-only: the privileged monitoring
// flush is never called (INV-OWC-01).

package oracle

import (
	"context"
	"database/sql"
	"fmt"
	"sort"

	go_ora "github.com/sijms/go-ora/v2"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// readPackAccess is the capability seam (fault-injectable in AC-OWC-02).
var readPackAccess = func(ctx context.Context, db *sql.DB) (string, error) {
	var v string
	if err := db.QueryRowContext(ctx,
		`select value from v$parameter where name = 'control_management_pack_access'`).Scan(&v); err != nil {
		return "", fmt.Errorf("v$parameter control_management_pack_access: %w", err)
	}
	return v, nil
}

// CollectWorkload collects the workload-usage area.
func CollectWorkload(ctx context.Context, cfg Config) (*migrationsnapshot.WorkloadArea, error) {
	if cfg.Host == "" || cfg.Service == "" || cfg.User == "" || len(cfg.Schemas) == 0 {
		return nil, fmt.Errorf("%w: host, service, user and at least one schema are required", ErrInvalidConfig)
	}
	area := &migrationsnapshot.WorkloadArea{
		SchemaVersion: migrationsnapshot.WorkloadAreaSchemaVersion,
		Status:        migrationsnapshot.StatusCollected,
	}
	conn := go_ora.BuildUrl(cfg.Host, cfg.Port, cfg.Service, cfg.User, cfg.Password, nil)
	db, err := sql.Open("oracle", conn)
	if err != nil {
		return area, fmt.Errorf("connect: %w", err)
	}
	defer func() { _ = db.Close() }()

	// B1 — the licensing capability state, always attempted; a gap is
	// named and the license-free collection proceeds.
	if pack, err := readPackAccess(ctx, db); err != nil {
		area.StatusDetail = "capability state unavailable: " + err.Error()
	} else {
		area.MonitoringConfig = append(area.MonitoringConfig,
			migrationsnapshot.ConfigParameter{Name: "control_management_pack_access", TextValue: pack})
	}

	// B2 — license-free usage evidence per schema.
	schemas := append([]string{}, cfg.Schemas...)
	sort.Strings(schemas)
	for _, schema := range schemas {
		scope := migrationsnapshot.WorkloadDatabase{Name: schema, Status: migrationsnapshot.StatusCollected}
		var maintained string
		err := db.QueryRowContext(ctx,
			`select oracle_maintained from all_users where username = :1`, schema).Scan(&maintained)
		switch {
		case err == sql.ErrNoRows:
			scope.Status = migrationsnapshot.StatusUnavailable
			scope.StatusDetail = "schema does not exist"
		case err != nil:
			scope.Status = migrationsnapshot.StatusUnavailable
			scope.StatusDetail = err.Error()
		case maintained == "Y":
			scope.Status = migrationsnapshot.StatusUnavailable
			scope.StatusDetail = "oracle-maintained schema is excluded"
		default:
			if rows, err := collectTabModifications(ctx, db, schema); err != nil {
				scope.Status = migrationsnapshot.StatusUnavailable
				scope.StatusDetail = err.Error()
			} else {
				scope.ObjectUsage = rows
			}
		}
		area.Databases = append(area.Databases, scope)
	}
	return area, nil
}

// collectTabModifications reads ALL_TAB_MODIFICATIONS for one schema:
// DML counts since the last statistics gathering, flushed on the
// engine's own schedule — volatile point-in-time facts.
func collectTabModifications(ctx context.Context, db *sql.DB, schema string) ([]migrationsnapshot.UsageEntry, error) {
	rows, err := db.QueryContext(ctx, `
select table_name, inserts, updates, deletes, truncated,
       to_char(timestamp, 'YYYY-MM-DD"T"HH24:MI:SS')
from all_tab_modifications
where table_owner = :1 and partition_name is null
order by table_name`, schema)
	if err != nil {
		return nil, fmt.Errorf("all_tab_modifications: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []migrationsnapshot.UsageEntry
	for rows.Next() {
		var e migrationsnapshot.UsageEntry
		var truncated *string
		var since *string
		if err := rows.Scan(&e.Object, &e.RowsInserted, &e.RowsUpdated, &e.RowsDeleted, &truncated, &since); err != nil {
			return nil, fmt.Errorf("all_tab_modifications scan: %w", err)
		}
		e.Truncated = truncated != nil && *truncated == "YES"
		if since != nil {
			e.Since = *since
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Object < out[j].Object })
	return out, nil
}
