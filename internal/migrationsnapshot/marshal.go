package migrationsnapshot

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
)

// MarshalDeterministic renders the area as canonical bytes and returns them
// with their SHA-256 hex digest (contract B5/MES-R003). Input ordering never
// influences the output: databases sort by name, tables by
// (database, schema_or_owner, name), columns by position. The receiver is not
// mutated.
func (a StructuralArea) MarshalDeterministic() ([]byte, string, error) {
	c := a
	c.Databases = make([]Database, len(a.Databases))
	copy(c.Databases, a.Databases)
	sort.Slice(c.Databases, func(i, j int) bool { return c.Databases[i].Name < c.Databases[j].Name })
	for di := range c.Databases {
		src := c.Databases[di].Tables
		tables := make([]Table, len(src))
		copy(tables, src)
		sort.Slice(tables, func(i, j int) bool {
			a, b := tables[i], tables[j]
			if a.Database != b.Database {
				return a.Database < b.Database
			}
			if a.SchemaOrOwner != b.SchemaOrOwner {
				return a.SchemaOrOwner < b.SchemaOrOwner
			}
			return a.Name < b.Name
		})
		for ti := range tables {
			cols := make([]Column, len(tables[ti].Columns))
			copy(cols, tables[ti].Columns)
			sort.Slice(cols, func(i, j int) bool { return cols[i].Position < cols[j].Position })
			tables[ti].Columns = cols
			fks := make([]ForeignKey, len(tables[ti].ForeignKeys))
			copy(fks, tables[ti].ForeignKeys)
			sort.Slice(fks, func(i, j int) bool { return fks[i].Name < fks[j].Name })
			tables[ti].ForeignKeys = fks
			chks := make([]Check, len(tables[ti].Checks))
			copy(chks, tables[ti].Checks)
			sort.Slice(chks, func(i, j int) bool { return chks[i].Name < chks[j].Name })
			tables[ti].Checks = chks
			idxs := make([]Index, len(tables[ti].Indexes))
			copy(idxs, tables[ti].Indexes)
			sort.Slice(idxs, func(i, j int) bool { return idxs[i].Name < idxs[j].Name })
			tables[ti].Indexes = idxs
		}
		c.Databases[di].Tables = tables
		views := make([]View, len(c.Databases[di].Views))
		copy(views, c.Databases[di].Views)
		sort.Slice(views, func(i, j int) bool {
			a, b := views[i], views[j]
			if a.Database != b.Database {
				return a.Database < b.Database
			}
			if a.SchemaOrOwner != b.SchemaOrOwner {
				return a.SchemaOrOwner < b.SchemaOrOwner
			}
			return a.Name < b.Name
		})
		if len(views) > 0 {
			c.Databases[di].Views = views
		}
		uts := make([]UserType, len(c.Databases[di].UserTypes))
		copy(uts, c.Databases[di].UserTypes)
		sort.Slice(uts, func(i, j int) bool { return uts[i].Name < uts[j].Name })
		if len(uts) > 0 {
			c.Databases[di].UserTypes = uts
		}
	}
	if c.ExcludedSystemDatabases != nil {
		ex := make([]string, len(c.ExcludedSystemDatabases))
		copy(ex, c.ExcludedSystemDatabases)
		sort.Strings(ex)
		c.ExcludedSystemDatabases = ex
	}
	b, err := json.Marshal(c)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(b)
	return b, hex.EncodeToString(sum[:]), nil
}
