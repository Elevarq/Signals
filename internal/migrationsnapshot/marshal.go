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
		}
		c.Databases[di].Tables = tables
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
