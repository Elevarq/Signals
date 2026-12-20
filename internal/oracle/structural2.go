package oracle

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// enrichSchema adds increment-2 surfaces to a collected scope: constraints,
// indexes, views, sequences (oracle-structural-collector.md increment 2).
func enrichSchema(db *sql.DB, schema string, scope *migrationsnapshot.Database) error {
	byTable := map[string]*migrationsnapshot.Table{}
	for ti := range scope.Tables {
		byTable[scope.Tables[ti].Name] = &scope.Tables[ti]
	}

	consCols := func(owner, name string) ([]string, error) {
		rows, err := db.Query(`select column_name from all_cons_columns
			where owner = :1 and constraint_name = :2 order by position`, owner, name)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var cols []string
		for rows.Next() {
			var c string
			if err := rows.Scan(&c); err != nil {
				return nil, err
			}
			cols = append(cols, c)
		}
		return cols, rows.Err()
	}

	type conRow struct {
		name, ctype, table, generated string
		condition                     sql.NullString
		indexName                     sql.NullString
		rOwner, rName, rTable         sql.NullString
	}
	rows, err := db.Query(`
		select c.constraint_name, c.constraint_type, c.table_name, c.generated,
		       c.search_condition, c.index_name,
		       c.r_owner, c.r_constraint_name, r.table_name
		from all_constraints c
		left join all_constraints r
		  on r.owner = c.r_owner and r.constraint_name = c.r_constraint_name
		where c.owner = :1 and c.constraint_type in ('P','U','R','C')
		order by c.table_name, c.constraint_name`, schema)
	if err != nil {
		return fmt.Errorf("oracle: all_constraints: %w", err)
	}
	var cons []conRow
	for rows.Next() {
		var r conRow
		if err := rows.Scan(&r.name, &r.ctype, &r.table, &r.generated,
			&r.condition, &r.indexName, &r.rOwner, &r.rName, &r.rTable); err != nil {
			rows.Close()
			return err
		}
		cons = append(cons, r)
	}
	if err := rows.Close(); err != nil {
		return err
	}

	// Indexes backing collected constraints never appear standalone.
	backing := map[string]bool{}
	for _, c := range cons {
		if c.indexName.Valid && (c.ctype == "P" || c.ctype == "U") {
			backing[c.indexName.String] = true
		}
	}

	for _, c := range cons {
		tbl := byTable[c.table]
		if tbl == nil {
			continue
		}
		switch c.ctype {
		case "P":
			cols, err := consCols(schema, c.name)
			if err != nil {
				return err
			}
			tbl.PrimaryKey = &migrationsnapshot.Key{Name: c.name, Columns: cols}
		case "U":
			cols, err := consCols(schema, c.name)
			if err != nil {
				return err
			}
			tbl.Indexes = append(tbl.Indexes, migrationsnapshot.Index{Name: c.name, Unique: true, Columns: cols})
		case "R":
			cols, err := consCols(schema, c.name)
			if err != nil {
				return err
			}
			var refCols []string
			if c.rOwner.Valid && c.rName.Valid {
				if refCols, err = consCols(c.rOwner.String, c.rName.String); err != nil {
					return err
				}
			}
			tbl.ForeignKeys = append(tbl.ForeignKeys, migrationsnapshot.ForeignKey{
				Name: c.name, Columns: cols,
				RefDatabase: c.rOwner.String, RefOwner: c.rOwner.String,
				RefTable: c.rTable.String, RefColumns: refCols,
			})
		case "C":
			// System-generated NOT NULL checks are plumbing: the column
			// already carries nullability.
			if c.generated != "USER NAME" {
				continue
			}
			tbl.Checks = append(tbl.Checks, migrationsnapshot.Check{
				Name: c.name, Expression: strings.TrimSpace(c.condition.String),
			})
		}
	}

	// Indexes: constraint-backing excluded; FBI expression parts (hidden
	// SYS_NC columns) resolve to plain columns only — never dropped.
	irows, err := db.Query(`
		select i.table_name, i.index_name, i.uniqueness, ic.column_name, ic.column_position
		from all_indexes i
		join all_ind_columns ic
		  on ic.index_owner = i.owner and ic.index_name = i.index_name
		where i.owner = :1
		order by i.table_name, i.index_name, ic.column_position`, schema)
	if err != nil {
		return fmt.Errorf("oracle: all_indexes: %w", err)
	}
	type ixKey struct{ table, name string }
	ixCols := map[ixKey][]string{}
	ixUnique := map[ixKey]bool{}
	var ixOrder []ixKey
	for irows.Next() {
		var table, name, uniqueness, col string
		var pos int
		if err := irows.Scan(&table, &name, &uniqueness, &col, &pos); err != nil {
			irows.Close()
			return err
		}
		if backing[name] {
			continue
		}
		k := ixKey{table, name}
		if _, seen := ixCols[k]; !seen {
			ixOrder = append(ixOrder, k)
			ixCols[k] = []string{}
			ixUnique[k] = uniqueness == "UNIQUE"
		}
		if !strings.HasPrefix(col, "SYS_NC") {
			ixCols[k] = append(ixCols[k], col)
		}
	}
	if err := irows.Close(); err != nil {
		return err
	}
	for _, k := range ixOrder {
		if tbl := byTable[k.table]; tbl != nil {
			tbl.Indexes = append(tbl.Indexes, migrationsnapshot.Index{
				Name: k.name, Unique: ixUnique[k], Columns: ixCols[k],
			})
		}
	}
	for _, tbl := range byTable {
		sort.Slice(tbl.Indexes, func(i, j int) bool { return tbl.Indexes[i].Name < tbl.Indexes[j].Name })
	}

	// Views verbatim (ALL_VIEWS.TEXT is LONG; go-ora reads it as string).
	vrows, err := db.Query(`select view_name, text from all_views where owner = :1 order by view_name`, schema)
	if err != nil {
		return fmt.Errorf("oracle: all_views: %w", err)
	}
	for vrows.Next() {
		var name string
		var text sql.NullString
		if err := vrows.Scan(&name, &text); err != nil {
			vrows.Close()
			return err
		}
		scope.Views = append(scope.Views, migrationsnapshot.View{
			Database: schema, SchemaOrOwner: schema, Name: name,
			Definition: text.String, SourceDigest: digestOf(text.String),
		})
	}
	if err := vrows.Close(); err != nil {
		return err
	}

	// Sequences with snapshot-time state; ISEQ$$ identity plumbing excluded.
	srows, err := db.Query(`
		select sequence_name, to_char(min_value), to_char(max_value),
		       to_char(increment_by), cache_size, cycle_flag, to_char(last_number)
		from all_sequences
		where sequence_owner = :1 and sequence_name not like 'ISEQ$$%'
		order by sequence_name`, schema)
	if err != nil {
		return fmt.Errorf("oracle: all_sequences: %w", err)
	}
	for srows.Next() {
		var name, minV, maxV, inc, cycle, last string
		var cache int
		if err := srows.Scan(&name, &minV, &maxV, &inc, &cache, &cycle, &last); err != nil {
			srows.Close()
			return err
		}
		scope.Sequences = append(scope.Sequences, migrationsnapshot.Sequence{
			Name: name, MinValue: minV, MaxValue: maxV, IncrementBy: inc,
			CacheSize: cache, Cycle: cycle == "Y", LastNumber: last,
		})
	}
	return srows.Close()
}
