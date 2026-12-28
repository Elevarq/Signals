//go:build ase_freetds

// Package sybase implements the Sybase ASE structural collector
// (specifications/sybase-ase-structural-collector.md) over FreeTDS db-lib.
// It exists only in builds with the ase_freetds tag: the default Signals
// binary stays CGO_ENABLED=0 (ASC-R004).
package sybase

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	freetds "github.com/minus5/gofreetds"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// Sentinel error classes per ASC-R005: connection-class failures and
// configuration validation are distinguishable from each other and from
// per-scope permission classifications (which are area statuses, not errors).
var (
	// ErrInvalidConfig reports a Config that cannot identify a collection
	// target (missing host/port/user or empty database list).
	ErrInvalidConfig = errors.New("sybase: invalid collector config")
	// ErrConnect reports that the server was unreachable or refused login.
	ErrConnect = errors.New("sybase: connection failed")
)

// Config identifies the ASE server and the databases to collect.
type Config struct {
	Host      string
	Port      int
	User      string
	Password  string
	Databases []string
}

// identName constrains database identifiers interpolated into `use`; anything
// else is classified unavailable rather than quoted into a statement.
var identName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Collect enumerates databases, tables and columns per increment 1 of the
// specification and returns a contract-conformant structural area. Catalog
// SELECTs only (ASC-R001/INV-ASC-02).
func Collect(ctx context.Context, cfg Config) (migrationsnapshot.StructuralArea, error) {
	var area migrationsnapshot.StructuralArea
	if cfg.Host == "" || cfg.Port <= 0 || cfg.User == "" || len(cfg.Databases) == 0 {
		return area, fmt.Errorf("%w: host/port/user and at least one database are required", ErrInvalidConfig)
	}
	conn, err := freetds.NewConn(fmt.Sprintf(
		"host=%s:%d;user=%s;pwd=%s;compatibility_mode=sybase", cfg.Host, cfg.Port, cfg.User, cfg.Password))
	if err != nil {
		return area, fmt.Errorf("%w: %v", ErrConnect, err)
	}
	defer conn.Close()

	area.SchemaVersion = migrationsnapshot.StructuralAreaSchemaVersion
	area.Status = migrationsnapshot.StatusCollected
	area.ExcludedSystemDatabases = []string{"master", "model", "tempdb", "sybsystemdb", "sybsystemprocs", "sybpcidb"}

	charset, err := serverCharset(conn)
	if err != nil {
		return area, err
	}
	tr := transcoderFor(charset)
	if tr == nil {
		// B10: unsupported charset is a classified fidelity gap, never
		// silently replaced text.
		for _, db := range cfg.Databases {
			area.Databases = append(area.Databases, migrationsnapshot.Database{
				Name: db, Status: migrationsnapshot.StatusUnavailable,
				StatusDetail: "unsupported source charset " + charset,
			})
		}
		return area, nil
	}

	for _, db := range cfg.Databases {
		scope := migrationsnapshot.Database{Name: db, Status: migrationsnapshot.StatusCollected}
		var colDefaults map[string]map[string]int
		switch {
		case !identName.MatchString(db):
			scope.Status = migrationsnapshot.StatusUnavailable
			scope.StatusDetail = "unsupported database identifier"
		default:
			if _, err := conn.Exec("use " + db); err != nil {
				scope.Status = migrationsnapshot.StatusInsufficientPrivileges
				scope.StatusDetail = err.Error()
			} else if scope.Tables, colDefaults, err = collectTables(conn, db); err != nil {
				// A failed catalog query must not masquerade as collected (B5).
				scope.Status = migrationsnapshot.StatusUnavailable
				scope.StatusDetail = err.Error()
				scope.Tables = nil
			} else if err := collectStructural2(conn, db, &scope, colDefaults); err != nil {
				scope.Status = migrationsnapshot.StatusUnavailable
				scope.StatusDetail = err.Error()
				scope.Tables, scope.Views, scope.UserTypes = nil, nil, nil
			}
		}
		if scope.Status == migrationsnapshot.StatusCollected {
			// B14 (#1096): identity is supplementary — a failed read is
			// a NAMED gap, never silent and never a scope failure.
			if id, err := readSourceIdentity(conn, db); err != nil {
				scope.StatusDetail = "identity unavailable: " + err.Error()
			} else {
				scope.Identity = id
			}
			// B15 (#1098): user messages in the backend's exact read
			// order; a query failure classifies the scope.
			if msgs, err := collectUserMessages(conn); err != nil {
				scope.Status = migrationsnapshot.StatusUnavailable
				scope.StatusDetail = err.Error()
				scope.Tables, scope.Views, scope.UserTypes = nil, nil, nil
			} else {
				scope.UserMessages = msgs
			}
		}
		area.Databases = append(area.Databases, scope)
	}
	transcodeStructural(&area, tr)
	return area, nil
}

// collectTables reads user tables and their columns from the current
// database's catalog in one pass, columns in colid order.
func collectTables(conn *freetds.Conn, db string) ([]migrationsnapshot.Table, map[string]map[string]int, error) {
	// Computed-column expressions: the hidden compute object's verbatim
	// syscomments text, keyed by its object id (increment 3, AC-ASC-14).
	computed := map[int]string{}
	crs, err := conn.Exec(`
select c.computedcol, m.text
from syscolumns c, syscomments m
where c.computedcol = m.id
order by c.computedcol, m.colid`)
	if err != nil {
		return nil, nil, fmt.Errorf("computed-column query: %w", err)
	}
	for crs[0].Next() {
		var id int
		var text *string
		if err := crs[0].Scan(&id, &text); err != nil {
			return nil, nil, fmt.Errorf("computed-column scan: %w", err)
		}
		if text != nil {
			computed[id] += *text
		}
	}

	const q = `
select o.name, u.name, c.colid, c.name, t.name,
       c.length, c.prec, c.scale, c.status, c.cdefault, c.computedcol
from sysobjects o, sysusers u, syscolumns c, systypes t
where o.type = 'U' and o.uid = u.uid
  and c.id = o.id and c.usertype = t.usertype
order by u.name, o.name, c.colid`
	rs, err := conn.Exec(q)
	if err != nil {
		return nil, nil, fmt.Errorf("catalog query: %w", err)
	}
	var tables []migrationsnapshot.Table
	colDefaults := map[string]map[string]int{}
	var cur *migrationsnapshot.Table
	r := rs[0]
	for r.Next() {
		var tname, owner, cname, typ string
		var colid, length, status, cdefault int
		var prec, scale, computedcol *int // nullable in syscolumns
		if err := r.Scan(&tname, &owner, &colid, &cname, &typ, &length, &prec, &scale, &status, &cdefault, &computedcol); err != nil {
			return nil, nil, fmt.Errorf("catalog scan: %w", err)
		}
		if cdefault != 0 {
			if colDefaults[tname] == nil {
				colDefaults[tname] = map[string]int{}
			}
			colDefaults[tname][cname] = cdefault
		}
		if cur == nil || cur.Name != tname || cur.SchemaOrOwner != owner {
			tables = append(tables, migrationsnapshot.Table{
				Database: db, SchemaOrOwner: owner, Name: tname, Kind: "table",
			})
			cur = &tables[len(tables)-1]
		}
		nullable := status&8 != 0 // syscolumns.status bit 8: nulls allowed
		decl := "not-null"
		if nullable {
			decl = "null"
		}
		col := migrationsnapshot.Column{
			Name:              cname,
			Position:          colid,
			DeclaredType:      declaredType(typ, length, prec, scale, status),
			NullableDeclared:  decl, // catalog form; omitted-vs-explicit needs DDL source (B2)
			NullableEffective: nullable,
			HasDefault:        cdefault != 0,
			Identity:          status&128 != 0, // bit 128: identity column
		}
		if computedcol != nil && *computedcol != 0 {
			// Computed column: virtual marking + verbatim expression,
			// per the contract's generated-column note (increment 3).
			col.Virtual = true
			col.HasDefault = true
			col.DefaultExpression = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(computed[*computedcol]), "AS"))
		}
		cur.Columns = append(cur.Columns, col)
	}
	return tables, colDefaults, nil
}

// declaredType reconstructs the verbatim type text from the catalog
// (ASC-R002): user-defined type names stand as declared; sized physical
// types carry their length or precision/scale; identity is part of the text.
func declaredType(typ string, length int, prec, scale *int, status int) string {
	var b strings.Builder
	b.WriteString(typ)
	switch typ {
	case "char", "varchar", "nchar", "nvarchar", "unichar", "univarchar", "binary", "varbinary":
		fmt.Fprintf(&b, "(%d)", length)
	case "numeric", "decimal":
		if prec != nil && scale != nil {
			fmt.Fprintf(&b, "(%d,%d)", *prec, *scale)
		}
	case "float":
		if prec != nil {
			fmt.Fprintf(&b, "(%d)", *prec)
		}
	}
	if status&128 != 0 {
		b.WriteString(" identity")
	}
	return b.String()
}
