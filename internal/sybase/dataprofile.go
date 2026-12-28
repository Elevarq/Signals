//go:build ase_freetds

package sybase

// Data-profile collector (#1090, B1-B3 of
// specifications/sybase-ase-dataprofile-collector.md). Counts, sizes
// and flags only — no customer values ever (INV-ADP-01); read-only
// (INV-ADP-03).

import (
	"context"
	"fmt"
	"sort"

	freetds "github.com/minus5/gofreetds"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// CollectDataProfile collects the data-profile area.
func CollectDataProfile(ctx context.Context, cfg Config) (*migrationsnapshot.DataProfileArea, error) {
	if cfg.Host == "" || cfg.Port <= 0 || cfg.User == "" || len(cfg.Databases) == 0 {
		return nil, fmt.Errorf("%w: host/port/user and at least one database are required", ErrInvalidConfig)
	}
	area := &migrationsnapshot.DataProfileArea{
		SchemaVersion: migrationsnapshot.DataProfileAreaSchemaVersion,
		Status:        migrationsnapshot.StatusCollected,
	}
	conn, err := freetds.NewConn(fmt.Sprintf(
		"host=%s:%d;user=%s;pwd=%s;compatibility_mode=sybase", cfg.Host, cfg.Port, cfg.User, cfg.Password))
	if err != nil {
		return area, fmt.Errorf("%w: %v", ErrConnect, err)
	}
	defer conn.Close()

	for _, db := range cfg.Databases {
		scope := migrationsnapshot.DataProfileDatabase{Name: db, Status: migrationsnapshot.StatusCollected}
		switch {
		case !identName.MatchString(db):
			scope.Status = migrationsnapshot.StatusUnavailable
			scope.StatusDetail = "unsupported database identifier"
		default:
			if _, err := conn.Exec("use " + db); err != nil {
				scope.Status = migrationsnapshot.StatusInsufficientPrivileges
				scope.StatusDetail = err.Error()
			} else if tabs, err := collectTableProfiles(conn); err != nil {
				// A failed profile query must not masquerade as collected;
				// no partial table list (spec failure conditions).
				scope.Status = migrationsnapshot.StatusUnavailable
				scope.StatusDetail = err.Error()
			} else {
				scope.Tables = tabs
			}
		}
		area.Databases = append(area.Databases, scope)
	}
	return area, nil
}

// collectTableProfiles reads B1-B3 for the current database's user
// tables: exact count(*) per table, size builtins, average row length,
// and the keyless derivation from sysindexes bits.
func collectTableProfiles(conn *freetds.Conn) ([]migrationsnapshot.TableProfile, error) {
	// Sizes, row length, and key bits in one catalog pass; identName-class
	// table names come from sysobjects itself.
	rs, err := conn.Exec(`
select o.name,
       convert(int, reserved_pages(db_id(), o.id)),
       convert(int, used_pages(db_id(), o.id)),
       convert(int, data_pages(db_id(), o.id, 0)),
       (select convert(int, st.datarowsize) from systabstats st where st.id = o.id and st.indid <= 1),
       (select count(*) from sysindexes i where i.id = o.id and i.indid between 1 and 250
          and (i.status & 2 = 2 or i.status2 & 2 = 2))
from sysobjects o
where o.type = 'U'
order by o.name`)
	if err != nil {
		return nil, fmt.Errorf("table profiles: %w", err)
	}
	var out []migrationsnapshot.TableProfile
	for rs[0].Next() {
		var p migrationsnapshot.TableProfile
		var avg, uniq *int
		var reserved, used, data int
		if err := rs[0].Scan(&p.Name, &reserved, &used, &data, &avg, &uniq); err != nil {
			return nil, fmt.Errorf("table profiles scan: %w", err)
		}
		p.ReservedPages, p.UsedPages, p.DataPages = int64(reserved), int64(used), int64(data)
		if avg != nil {
			p.AvgRowLength = *avg
		}
		p.Keyless = uniq == nil || *uniq == 0
		out = append(out, p)
	}
	// B4 (#1098) — identity tables get the engine's next identity value
	// (the backend's sequence-seeding read: next_identity).
	idRs, err := conn.Exec(`
select distinct o.name, user_name(o.uid) from sysobjects o, syscolumns c
where o.type = 'U' and c.id = o.id and c.status & 128 = 128`)
	if err != nil {
		return nil, fmt.Errorf("identity tables: %w", err)
	}
	identityOwners := map[string]string{}
	for idRs[0].Next() {
		var name, owner string
		if err := idRs[0].Scan(&name, &owner); err != nil {
			return nil, fmt.Errorf("identity tables scan: %w", err)
		}
		identityOwners[name] = owner
	}

	// B1 — the exact count, one count(*) per table. Names come from
	// sysobjects; a name outside the safe identifier class fails the
	// scope honestly (never quoted into a statement — ASE double quotes
	// are string literals without quoted_identifier).
	for i := range out {
		if !identName.MatchString(out[i].Name) {
			return nil, fmt.Errorf("table %q: name not collectable (unsupported identifier)", out[i].Name)
		}
		rs, err := conn.Exec("select count(*) from " + out[i].Name)
		if err != nil {
			return nil, fmt.Errorf("count %s: %w", out[i].Name, err)
		}
		if rs[0].Next() {
			var n int
			if err := rs[0].Scan(&n); err != nil {
				return nil, fmt.Errorf("count %s scan: %w", out[i].Name, err)
			}
			out[i].RowCount = int64(n)
		}
		if owner, ok := identityOwners[out[i].Name]; ok {
			rs, err := conn.Exec(fmt.Sprintf(`select next_identity('%s.%s')`, owner, out[i].Name))
			if err != nil {
				return nil, fmt.Errorf("next_identity %s: %w", out[i].Name, err)
			}
			if rs[0].Next() {
				var v *int64
				if err := rs[0].Scan(&v); err != nil {
					return nil, fmt.Errorf("next_identity %s scan: %w", out[i].Name, err)
				}
				if v != nil {
					out[i].NextIdentity = *v
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
