package migrationsnapshot

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
)

// ConfigAreaSchemaVersion identifies the configuration-environment area
// format (#1088): the server facts that determine migration feasibility
// and PostgreSQL target configuration. The charset and sort order are
// part of the snapshot identity (epic #1084 decision 6).
const ConfigAreaSchemaVersion = "configuration-environment.v1"

// ConfigArea is the configuration-environment area payload.
type ConfigArea struct {
	SchemaVersion string            `json:"schema_version"`
	Status        AreaStatus        `json:"status"`
	StatusDetail  string            `json:"status_detail,omitempty"`
	Server        ServerEnvironment `json:"server"`
	Databases     []DatabaseOptions `json:"databases"`
	Devices       []Device          `json:"devices,omitempty"`
}

// ServerEnvironment carries server-level identity and semantics facts.
type ServerEnvironment struct {
	// VersionString is the verbatim @@version text, never re-parsed.
	VersionString string `json:"version_string"`
	PageSize      int    `json:"page_size"`
	// DefaultCharset / DefaultSortOrder are syscharsets names.
	DefaultCharset       string `json:"default_charset"`
	DefaultSortOrder     string `json:"default_sort_order"`
	SortOrderDescription string `json:"sort_order_description,omitempty"`
	// CaseSensitive is tri-state: absent when the sort-order family is
	// unknown (INV-ACC-04 — never guessed).
	CaseSensitive *bool `json:"case_sensitive,omitempty"`
	// Parameters is the spec's allow-listed run-value set, nothing more.
	Parameters []ConfigParameter `json:"parameters,omitempty"`
	// ClientProtocol states the collector's own negotiated connection
	// (driver + TDS version) — a client-side fact, labeled as such.
	ClientProtocol string `json:"client_protocol,omitempty"`
}

// ConfigParameter is one allow-listed server parameter run value.
// Value carries numeric engines (ASE); TextValue carries string-valued
// engines (Oracle, #1080) — additive, one of the two is set.
type ConfigParameter struct {
	Name      string `json:"name"`
	Value     int    `json:"value"`
	TextValue string `json:"text_value,omitempty"`
}

// DatabaseOptions carries one database's decoded semantics options, the
// raw bits they came from (INV-ACC-02), and its allocated size.
type DatabaseOptions struct {
	Name         string     `json:"name"`
	Status       AreaStatus `json:"status"`
	StatusDetail string     `json:"status_detail,omitempty"`
	SelectInto   bool       `json:"select_into"`
	TruncLog     bool       `json:"trunc_log_on_chkpt"`
	DDLInTran    bool       `json:"ddl_in_tran"`
	RawStatus    int        `json:"raw_status"`
	RawStatus2   int        `json:"raw_status2"`
	SizePages    int        `json:"size_pages"`
	SizeBytes    int64      `json:"size_bytes"`
}

// Device is one physical database device (ASE sysdevices) or datafile
// (Oracle DBA_DATA_FILES, #1077 parity: Name = tablespace).
type Device struct {
	Name         string `json:"name"`
	PhysicalName string `json:"physical_name"`
	RawStatus    int    `json:"raw_status,omitempty"`
	SizeBytes    int64  `json:"size_bytes,omitempty"`
}

// ItemCount returns the number of database scopes.
func (a ConfigArea) ItemCount() int { return len(a.Databases) }

// MarshalDeterministic serializes the area with canonical ordering and
// returns the payload bytes and their SHA-256 digest.
func (a ConfigArea) MarshalDeterministic() ([]byte, string, error) {
	c := a
	c.Databases = make([]DatabaseOptions, len(a.Databases))
	copy(c.Databases, a.Databases)
	sort.Slice(c.Databases, func(i, j int) bool { return c.Databases[i].Name < c.Databases[j].Name })
	c.Devices = make([]Device, len(a.Devices))
	copy(c.Devices, a.Devices)
	sort.Slice(c.Devices, func(i, j int) bool { return c.Devices[i].Name < c.Devices[j].Name })
	c.Server.Parameters = make([]ConfigParameter, len(a.Server.Parameters))
	copy(c.Server.Parameters, a.Server.Parameters)
	sort.Slice(c.Server.Parameters, func(i, j int) bool {
		return c.Server.Parameters[i].Name < c.Server.Parameters[j].Name
	})
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:]), nil
}

// CaseSensitivityFor derives the tri-state case sensitivity for a sort
// order name (B2/INV-ACC-04): binary and dictionary orderings are
// case-sensitive, nocase orderings are not, anything else is unknown
// (nil) — never guessed.
func CaseSensitivityFor(sortOrder string) *bool {
	t, f := true, false
	switch {
	case strings.HasPrefix(sortOrder, "bin_"), strings.HasPrefix(sortOrder, "dict"):
		return &t
	case strings.HasPrefix(sortOrder, "nocase"):
		return &f
	}
	return nil
}
