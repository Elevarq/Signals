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
	Views        []View     `json:"views,omitempty"`
	UserTypes    []UserType `json:"user_types,omitempty"`
	Sequences    []Sequence `json:"sequences,omitempty"`
	// MaterializedViews and Synonyms are backend-parity additions
	// (#1077 increment 4 / #1098); additive, omitempty.
	MaterializedViews []MaterializedView `json:"materialized_views,omitempty"`
	Synonyms          []Synonym          `json:"synonyms,omitempty"`
	// ObjectTypes, CollectionTypes and Domains are the user-defined
	// type FACTS (#1077 increment 5); verbatim DDL lives in
	// procedural-source.
	ObjectTypes     []ObjectType     `json:"object_types,omitempty"`
	CollectionTypes []CollectionType `json:"collection_types,omitempty"`
	Domains         []Domain         `json:"domains,omitempty"`
	// Identity is the engine-native stable identity (#1096, additive);
	// absent when unreadable — the gap is named in StatusDetail.
	Identity *SourceIdentity `json:"identity,omitempty"`
	// UserMessages are sp_addmessage entries (#1098 parity): the
	// conversion backend resolves RAISERROR numbers through them.
	UserMessages []UserMessage `json:"user_messages,omitempty"`
}

// UserMessage is one sysusermessages entry, verbatim.
type UserMessage struct {
	Error       int    `json:"error"`
	Description string `json:"description"`
	LangID      int    `json:"langid"`
}

// ObjectType is one user-defined object type's dictionary facts
// (#1077 increment 5).
type ObjectType struct {
	Name  string          `json:"name"`
	Attrs []TypeAttribute `json:"attrs"`
}

// TypeAttribute is one ordered attribute of an object type.
type TypeAttribute struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Position int    `json:"position"`
}

// CollectionType is one collection type's shape.
type CollectionType struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"` // VARYING ARRAY | TABLE
	UpperBound int    `json:"upper_bound,omitempty"`
	ElemType   string `json:"elem_type"`
}

// Domain is one (23ai) domain definition with its column structure.
type Domain struct {
	Name    string         `json:"name"`
	Display string         `json:"display,omitempty"`
	Columns []DomainColumn `json:"columns,omitempty"`
}

// DomainColumn is one column of a domain definition.
type DomainColumn struct {
	Name     string `json:"name"`
	DataType string `json:"data_type"`
	Nullable bool   `json:"nullable"`
	Default  string `json:"default,omitempty"`
}

// MaterializedView is one mview with its verbatim query and refresh
// facts (#1077 increment 4).
type MaterializedView struct {
	Name          string `json:"name"`
	Query         string `json:"query"`
	SourceDigest  string `json:"source_digest"`
	RefreshMode   string `json:"refresh_mode,omitempty"`
	RefreshMethod string `json:"refresh_method,omitempty"`
	BuildMode     string `json:"build_mode,omitempty"`
}

// Synonym is one name -> target mapping (#1077 increment 4).
type Synonym struct {
	Name        string `json:"name"`
	TargetOwner string `json:"target_owner,omitempty"`
	TargetName  string `json:"target_name"`
	DBLink      string `json:"db_link,omitempty"`
}

// Sequence is a named number generator with its snapshot-time state
// (#1077, additive). Numeric bounds are strings: engine numerics (Oracle
// NUMBER) can exceed int64.
type Sequence struct {
	Name        string `json:"name"`
	StartWith   string `json:"start_with,omitempty"`
	IncrementBy string `json:"increment_by"`
	MinValue    string `json:"min_value,omitempty"`
	MaxValue    string `json:"max_value,omitempty"`
	CacheSize   int    `json:"cache_size,omitempty"`
	Cycle       bool   `json:"cycle,omitempty"`
	LastNumber  string `json:"last_number"`
}

// View carries the verbatim definition text and its digest.
type View struct {
	Database      string `json:"database"`
	SchemaOrOwner string `json:"schema_or_owner"`
	Name          string `json:"name"`
	Definition    string `json:"definition"`
	SourceDigest  string `json:"source_digest"`
}

// UserType is a user-defined type with its bound rule/default objects —
// ASE's sp_addtype lineage; rules and defaults are standalone objects whose
// verbatim source matters for conversion.
type UserType struct {
	Name         string `json:"name"`
	BaseType     string `json:"base_type"`
	Length       int    `json:"length,omitempty"`
	BoundRule    string `json:"bound_rule,omitempty"`
	BoundRuleSrc string `json:"bound_rule_source,omitempty"`
	BoundDefault string `json:"bound_default,omitempty"`
	BoundDefSrc  string `json:"bound_default_source,omitempty"`
}

// Table is a user table with its columns in ordinal order. Increment-2
// fields are omitempty so increment-1 content keeps its canonical bytes.
type Table struct {
	Database      string       `json:"database"`
	SchemaOrOwner string       `json:"schema_or_owner"`
	Name          string       `json:"name"`
	Kind          string       `json:"kind"`
	Columns       []Column     `json:"columns"`
	PrimaryKey    *Key         `json:"primary_key,omitempty"`
	ForeignKeys   []ForeignKey `json:"foreign_keys,omitempty"`
	Checks        []Check      `json:"checks,omitempty"`
	Indexes       []Index      `json:"indexes,omitempty"`
	// Comment is the verbatim table comment (#1077 increment 4).
	Comment string `json:"comment,omitempty"`
	// LockScheme is the engine's table locking scheme (ASE: allpages /
	// datapages / datarows via the lockscheme() builtin; increment 4).
	LockScheme string `json:"lock_scheme,omitempty"`
	// IdentityGap is the configured identity gap (ASE
	// sysindexes.identitygap; 0 = unconfigured, omitted).
	IdentityGap int `json:"identity_gap,omitempty"`
}

// SourceIdentity is the engine-native stable identity of one database
// (#1096): the fingerprinting key for per-database licensing. Created is
// the engine-local wall-clock creation timestamp — no timezone invented.
type SourceIdentity struct {
	EngineDBID int    `json:"engine_db_id"`
	Created    string `json:"created"`
	ServerName string `json:"server_name,omitempty"`
	// PDBGuid is Oracle's multitenant-stable PDB identity (#1096);
	// absent for engines/configurations without one.
	PDBGuid string `json:"pdb_guid,omitempty"`
}

// Key is a primary-key (or unique-key) constraint realized by an index.
type Key struct {
	Name      string   `json:"name"`
	Columns   []string `json:"columns"`
	Clustered bool     `json:"clustered"`
}

// ForeignKey is a referential constraint with resolved column names.
type ForeignKey struct {
	Name        string   `json:"name"`
	Columns     []string `json:"columns"`
	RefDatabase string   `json:"ref_database"`
	RefOwner    string   `json:"ref_owner"`
	RefTable    string   `json:"ref_table"`
	RefColumns  []string `json:"ref_columns"`
	// ReferentialAction is the declared on-delete/on-update semantic.
	// ASE declarative RI is restrict-only (increment 4, B13).
	ReferentialAction string `json:"referential_action,omitempty"`
}

// Check is a check constraint with its verbatim expression text.
type Check struct {
	Name       string `json:"name"`
	Expression string `json:"expression"`
}

// Index is one index with derived semantics plus the raw engine bits
// preserved (MES-R002 spirit).
type Index struct {
	Name         string         `json:"name"`
	Unique       bool           `json:"unique"`
	Clustered    bool           `json:"clustered"`
	Columns      []string       `json:"columns"`
	EngineStatus map[string]int `json:"engine_status,omitempty"`
	// IgnoreDupKey marks ASE's with ignore_dup_key semantic
	// (sysindexes.status bit 1; increment 4, B12).
	IgnoreDupKey bool `json:"ignore_dup_key,omitempty"`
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
	// DefaultExpression is the verbatim bound/inline default object source
	// (increment 2); empty when HasDefault is false or source unavailable.
	// For virtual columns it carries the generation expression (#1077).
	DefaultExpression string `json:"default_expression,omitempty"`
	// Virtual marks a generated/computed column (#1077, additive).
	Virtual bool `json:"virtual,omitempty"`
	// Comment is the verbatim column comment (#1077 increment 4).
	Comment string `json:"comment,omitempty"`
	// IdentityGeneration/IdentityOptions carry the engine's identity
	// generation detail verbatim (#1077 parity: ALWAYS / BY DEFAULT +
	// the options string — the backend's sequence-rebuild read).
	IdentityGeneration string `json:"identity_generation,omitempty"`
	IdentityOptions    string `json:"identity_options,omitempty"`
	// Invisible marks a column excluded from implicit star-expansion
	// (#1077, additive); structural truth, never dropped.
	Invisible bool `json:"invisible,omitempty"`
}

// ItemCount returns the number of tables across collected database scopes.
func (a StructuralArea) ItemCount() int {
	n := 0
	for _, d := range a.Databases {
		n += len(d.Tables)
	}
	return n
}
