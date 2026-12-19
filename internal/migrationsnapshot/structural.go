// Package migrationsnapshot holds the pure-Go types of the migration-evidence
// snapshot contract (specifications/migration-evidence-snapshot.md). Producers
// (engine collectors) fill these types; consumers parse them offline. The
// package is free of cgo and engine drivers by design.
package migrationsnapshot

// AreaStatus classifies the completeness of a collected area
// (migration-evidence-snapshot.md, manifest `areas` map).
type AreaStatus string

const (
	StatusCollected              AreaStatus = "collected"
	StatusUnavailable            AreaStatus = "unavailable"
	StatusInsufficientPrivileges AreaStatus = "insufficient-privileges"
	StatusNotApplicable          AreaStatus = "not-applicable"
)

// StructuralAreaSchemaVersion identifies the structural-catalog area format.
const StructuralAreaSchemaVersion = "structural-catalog.v1"

// StructuralArea is the increment-1 subset of the structural-catalog area:
// databases, tables, and columns. Later increments add constraints, indexes,
// views, UDTs and bound objects per the contract.
type StructuralArea struct {
	SchemaVersion string     `json:"schema_version"`
	Status        AreaStatus `json:"status"`
	// StatusDetail carries the server message for insufficient-privileges /
	// unavailable scopes (ASC-R005); empty when collected.
	StatusDetail string     `json:"status_detail,omitempty"`
	Databases    []Database `json:"databases"`
	// ExcludedSystemDatabases records what was deliberately not treated as
	// user content (INV-ASC-03).
	ExcludedSystemDatabases []string `json:"excluded_system_databases"`
}

// Database is one collected database scope (ASE) or schema scope (Oracle).
type Database struct {
	Name string `json:"name"`
	// Status allows per-scope classification: a login that cannot open one
	// database of a multi-database server still yields the others (B5).
	Status       AreaStatus `json:"status"`
	StatusDetail string     `json:"status_detail,omitempty"`
	Tables       []Table    `json:"tables"`
}

// Table is a user table with its columns in ordinal order.
type Table struct {
	Database      string   `json:"database"`
	SchemaOrOwner string   `json:"schema_or_owner"`
	Name          string   `json:"name"`
	Kind          string   `json:"kind"` // "table" in increment 1
	Columns       []Column `json:"columns"`
}

// Column carries verbatim and parsed type facts per contract MES-R002 and the
// declared/effective nullability pair per contract B6.
type Column struct {
	Name     string `json:"name"`
	Position int    `json:"position"`
	// DeclaredType is the verbatim engine type text, never post-processed.
	DeclaredType string `json:"declared_type"`
	// NullableDeclared is "null", "not-null", or "omitted".
	NullableDeclared  string `json:"nullable_declared"`
	NullableEffective bool   `json:"nullable_effective"`
	HasDefault        bool   `json:"has_default"`
	Identity          bool   `json:"identity"`
}

// ItemCount returns the number of tables across collected database scopes.
func (a StructuralArea) ItemCount() int {
	n := 0
	for _, d := range a.Databases {
		n += len(d.Tables)
	}
	return n
}
