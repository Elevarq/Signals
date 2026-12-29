package migrationsnapshot

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
)

// DataProfileAreaSchemaVersion identifies the data-profile area (#1090):
// exact row counts, size statistics and keyless flags for transfer
// planning and reconciliation. Counts/sizes/flags only — no customer
// row values ever (epic #1084 decision 2).
const DataProfileAreaSchemaVersion = "data-profile.v1"

// DataProfileArea is the data-profile area payload.
type DataProfileArea struct {
	SchemaVersion string                `json:"schema_version"`
	Status        AreaStatus            `json:"status"`
	StatusDetail  string                `json:"status_detail,omitempty"`
	Databases     []DataProfileDatabase `json:"databases"`
}

// DataProfileDatabase is one database scope.
type DataProfileDatabase struct {
	Name         string         `json:"name"`
	Status       AreaStatus     `json:"status"`
	StatusDetail string         `json:"status_detail,omitempty"`
	Tables       []TableProfile `json:"tables"`
}

// TableProfile is one table's shape evidence.
type TableProfile struct {
	Name          string `json:"name"`
	RowCount      int64  `json:"row_count"`
	ReservedPages int64  `json:"reserved_pages"`
	UsedPages     int64  `json:"used_pages"`
	DataPages     int64  `json:"data_pages"`
	AvgRowLength  int    `json:"avg_row_length"`
	// Keyless marks a table with neither a declarative primary key nor
	// any unique index (B3) — a reconciliation-strategy signal.
	Keyless bool `json:"keyless,omitempty"`
	// NextIdentity is the engine's reported next identity value for
	// identity tables (#1098 parity); absent otherwise.
	NextIdentity int64 `json:"next_identity,omitempty"`
	// SizeBytes is the segment size where the engine reports one
	// (Oracle #1082: USER_SEGMENTS, own schema this increment).
	SizeBytes int64 `json:"size_bytes,omitempty"`
	// StatNumRows/StatBlocks/LastAnalyzed are optimizer-statistics
	// facts (Oracle #1082): nullable, statistics-based, never
	// presented as exact counts (INV-ODP-02).
	StatNumRows  *int64 `json:"stat_num_rows,omitempty"`
	StatBlocks   *int64 `json:"stat_blocks,omitempty"`
	LastAnalyzed string `json:"last_analyzed,omitempty"`
}

// ItemCount returns the number of table entries across scopes.
func (a DataProfileArea) ItemCount() int {
	n := 0
	for _, d := range a.Databases {
		n += len(d.Tables)
	}
	return n
}

// MarshalDeterministic serializes the area with canonical ordering and
// returns the payload bytes and their SHA-256 digest.
func (a DataProfileArea) MarshalDeterministic() ([]byte, string, error) {
	c := a
	c.Databases = make([]DataProfileDatabase, len(a.Databases))
	copy(c.Databases, a.Databases)
	sort.Slice(c.Databases, func(i, j int) bool { return c.Databases[i].Name < c.Databases[j].Name })
	for di := range c.Databases {
		tabs := make([]TableProfile, len(c.Databases[di].Tables))
		copy(tabs, c.Databases[di].Tables)
		sort.Slice(tabs, func(i, j int) bool { return tabs[i].Name < tabs[j].Name })
		c.Databases[di].Tables = tabs
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:]), nil
}
