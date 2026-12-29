// Data-profile collector for Oracle (#1082, B1-B3 of
// specifications/oracle-dataprofile-collector.md). Counts, sizes, flags
// and dates only — no customer values (INV-ODP-01); statistics are
// read, never gathered (INV-ODP-03).

package oracle

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"sort"
	"strings"

	go_ora "github.com/sijms/go-ora/v2"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// oracleIdent is the safe identifier class for dictionary-sourced
// names interpolated into the count statements (B1).
var oracleIdent = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_$#]*$`)

// CollectDataProfile collects the data-profile area.
func CollectDataProfile(ctx context.Context, cfg Config) (*migrationsnapshot.DataProfileArea, error) {
	if cfg.Host == "" || cfg.Service == "" || cfg.User == "" || len(cfg.Schemas) == 0 {
		return nil, fmt.Errorf("%w: host, service, user and at least one schema are required", ErrInvalidConfig)
	}
	area := &migrationsnapshot.DataProfileArea{
		SchemaVersion: migrationsnapshot.DataProfileAreaSchemaVersion,
		Status:        migrationsnapshot.StatusCollected,
	}
	conn := go_ora.BuildUrl(cfg.Host, cfg.Port, cfg.Service, cfg.User, cfg.Password, nil)
	db, err := sql.Open("oracle", conn)
	if err != nil {
		return area, fmt.Errorf("connect: %w", err)
	}
	defer func() { _ = db.Close() }()

	schemas := append([]string{}, cfg.Schemas...)
	sort.Strings(schemas)
	for _, schema := range schemas {
		scope := migrationsnapshot.DataProfileDatabase{Name: schema, Status: migrationsnapshot.StatusCollected}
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
			if tabs, err := collectOracleProfiles(ctx, db, schema, strings.EqualFold(schema, cfg.User)); err != nil {
				scope.Status = classifyOracleProfileErr(err)
				scope.StatusDetail = err.Error()
			} else {
				scope.Tables = tabs
			}
		}
		area.Databases = append(area.Databases, scope)
	}
	return area, nil
}

// classifyOracleProfileErr maps a profile failure to its scope class:
// a privilege denial is insufficient-privileges, the rest unavailable.
func classifyOracleProfileErr(err error) migrationsnapshot.AreaStatus {
	if strings.Contains(err.Error(), "ORA-00942") || strings.Contains(err.Error(), "ORA-01031") {
		return migrationsnapshot.StatusInsufficientPrivileges
	}
	return migrationsnapshot.StatusUnavailable
}

// collectOracleProfiles reads B1-B3 for one schema. ownSchema gates the
// USER_SEGMENTS size read (B2).
func collectOracleProfiles(ctx context.Context, db *sql.DB, schema string, ownSchema bool) ([]migrationsnapshot.TableProfile, error) {
	// B1 statistics facts (verbatim, nullable) + B3 keyless inputs in
	// one dictionary pass.
	rows, err := db.QueryContext(ctx, `
select t.table_name, t.num_rows, t.blocks, t.avg_row_len,
       to_char(t.last_analyzed, 'YYYY-MM-DD"T"HH24:MI:SS'),
       (select count(*) from all_constraints c
         where c.owner = t.owner and c.table_name = t.table_name and c.constraint_type in ('P','U'))
       + (select count(*) from all_indexes i
           where i.table_owner = t.owner and i.table_name = t.table_name and i.uniqueness = 'UNIQUE')
from all_tables t where t.owner = :1 order by t.table_name`, schema)
	if err != nil {
		return nil, fmt.Errorf("all_tables: %w", err)
	}
	var out []migrationsnapshot.TableProfile
	for rows.Next() {
		var p migrationsnapshot.TableProfile
		var analyzed *string
		var avgLen *int64
		var keys int
		if err := rows.Scan(&p.Name, &p.StatNumRows, &p.StatBlocks, &avgLen, &analyzed, &keys); err != nil {
			_ = rows.Close()
			return nil, fmt.Errorf("all_tables scan: %w", err)
		}
		if avgLen != nil {
			p.AvgRowLength = int(*avgLen)
		}
		if analyzed != nil {
			p.LastAnalyzed = *analyzed
		}
		p.Keyless = keys == 0
		out = append(out, p)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("all_tables close: %w", err)
	}

	// B2 — own-schema segment bytes (cross-schema needs DBA_SEGMENTS;
	// deferred with reason in-spec).
	sizes := map[string]int64{}
	if ownSchema {
		srows, err := db.QueryContext(ctx,
			`select segment_name, bytes from user_segments where segment_type = 'TABLE'`)
		if err != nil {
			return nil, fmt.Errorf("user_segments: %w", err)
		}
		for srows.Next() {
			var name string
			var bytes int64
			if err := srows.Scan(&name, &bytes); err != nil {
				_ = srows.Close()
				return nil, fmt.Errorf("user_segments scan: %w", err)
			}
			sizes[name] = bytes
		}
		_ = srows.Close()
	}

	// B1 — the exact count, one count(*) per table. Names come from the
	// data dictionary and are additionally gated by a strict identifier
	// class; a name outside it fails the scope honestly (never
	// interpolated).
	for i := range out {
		if !oracleIdent.MatchString(schema) || !oracleIdent.MatchString(out[i].Name) {
			return nil, fmt.Errorf("table %q: name not collectable (unsupported identifier)", out[i].Name)
		}
		var n int64
		// nosemgrep: go.lang.security.audit.database.string-formatted-query.string-formatted-query -- identifiers are dictionary-sourced AND gated by oracleIdent immediately above; bind variables cannot name objects
		q := fmt.Sprintf(`select count(*) from %s."%s"`, schema, out[i].Name)
		if err := db.QueryRowContext(ctx, q).Scan(&n); err != nil {
			return nil, fmt.Errorf("count %s: %w", out[i].Name, err)
		}
		out[i].RowCount = n
		out[i].SizeBytes = sizes[out[i].Name]
	}
	return out, nil
}
