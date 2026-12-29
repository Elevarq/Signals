// Increment 5 (#1077, #1098 parity): object/collection type and domain
// FACTS — B11/B12 of specifications/oracle-structural-collector.md.
// The verbatim DDL lives in procedural-source (its increment 2).

package oracle

import (
	"database/sql"
	"sort"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// enrichSchemaTypes collects the user-defined type and domain facts for
// one collected schema scope.
func enrichSchemaTypes(db *sql.DB, schema string, scope *migrationsnapshot.Database) error {
	// B11 — object types with ordered attributes.
	rows, err := db.Query(`select type_name, typecode from all_types where owner = :1 order by type_name`, schema)
	if err != nil {
		return err
	}
	kinds := map[string]string{}
	for rows.Next() {
		var name, code string
		if err := rows.Scan(&name, &code); err != nil {
			_ = rows.Close()
			return err
		}
		kinds[name] = code
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for name, code := range kinds {
		switch code {
		case "OBJECT":
			ot := migrationsnapshot.ObjectType{Name: name, Attrs: []migrationsnapshot.TypeAttribute{}}
			arows, err := db.Query(`select attr_name, attr_type_name, attr_no
from all_type_attrs where owner = :1 and type_name = :2 order by attr_no`, schema, name)
			if err != nil {
				return err
			}
			for arows.Next() {
				var a migrationsnapshot.TypeAttribute
				if err := arows.Scan(&a.Name, &a.Type, &a.Position); err != nil {
					_ = arows.Close()
					return err
				}
				ot.Attrs = append(ot.Attrs, a)
			}
			if err := arows.Close(); err != nil {
				return err
			}
			scope.ObjectTypes = append(scope.ObjectTypes, ot)
		case "COLLECTION":
			var ct migrationsnapshot.CollectionType
			var bound *int
			if err := db.QueryRow(`select type_name, coll_type, upper_bound, elem_type_name
from all_coll_types where owner = :1 and type_name = :2`, schema, name).
				Scan(&ct.Name, &ct.Kind, &bound, &ct.ElemType); err != nil {
				return err
			}
			if bound != nil {
				ct.UpperBound = *bound
			}
			scope.CollectionTypes = append(scope.CollectionTypes, ct)
		}
	}
	sort.Slice(scope.ObjectTypes, func(i, j int) bool { return scope.ObjectTypes[i].Name < scope.ObjectTypes[j].Name })
	sort.Slice(scope.CollectionTypes, func(i, j int) bool {
		return scope.CollectionTypes[i].Name < scope.CollectionTypes[j].Name
	})

	// B12 — domains with their own column structure.
	rows, err = db.Query(`select name, data_display from all_domains where owner = :1 order by name`, schema)
	if err != nil {
		return err
	}
	for rows.Next() {
		var d migrationsnapshot.Domain
		var display *string
		if err := rows.Scan(&d.Name, &display); err != nil {
			_ = rows.Close()
			return err
		}
		if display != nil {
			d.Display = *display
		}
		scope.Domains = append(scope.Domains, d)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for di := range scope.Domains {
		crows, err := db.Query(`select column_name, data_type, nullable, data_default
from all_domain_cols where owner = :1 and domain_name = :2 order by column_id`, schema, scope.Domains[di].Name)
		if err != nil {
			return err
		}
		for crows.Next() {
			var c migrationsnapshot.DomainColumn
			var nullable string
			var def *string
			if err := crows.Scan(&c.Name, &c.DataType, &nullable, &def); err != nil {
				_ = crows.Close()
				return err
			}
			c.Nullable = nullable == "Y"
			if def != nil {
				c.Default = *def
			}
			scope.Domains[di].Columns = append(scope.Domains[di].Columns, c)
		}
		if err := crows.Close(); err != nil {
			return err
		}
	}
	return nil
}
