package migrationsnapshot

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
)

// BlockerAreaSchemaVersion identifies the upgrade-blockers area
// (#1132): the catalog facts pg_upgrade --check and per-major
// release-note breaks reason about. Facts only; the per-target
// evaluation is downstream (epic #1128 boundary).
const BlockerAreaSchemaVersion = "upgrade-blockers.v1"

// BlockerArea is the upgrade-blockers area payload.
type BlockerArea struct {
	SchemaVersion string     `json:"schema_version"`
	Status        AreaStatus `json:"status"`
	StatusDetail  string     `json:"status_detail,omitempty"`

	PreparedCount int            `json:"prepared_count"`
	Prepared      []PreparedXact `json:"prepared,omitempty"`

	Tablespaces []Tablespace `json:"tablespaces"`
	RegColumns  []RegColumn  `json:"reg_columns"`

	LargeObjectCount int64 `json:"large_object_count"`

	PublicSchemaACL string `json:"public_schema_acl"`

	EventTriggers []EventTrigger `json:"event_triggers"`
	MatViews      []MatView      `json:"mat_views"`
}

// PreparedXact is one prepared transaction (gid/owner/database only).
type PreparedXact struct {
	GID      string `json:"gid"`
	Owner    string `json:"owner"`
	Database string `json:"database"`
}

// Tablespace is one tablespace with its location (empty for built-ins).
type Tablespace struct {
	Name     string `json:"name"`
	Location string `json:"location,omitempty"`
}

// RegColumn is one reg*-typed user column.
type RegColumn struct {
	Table  string `json:"table"`
	Column string `json:"column"`
	Type   string `json:"type"`
}

// EventTrigger is one event trigger.
type EventTrigger struct {
	Name     string `json:"name"`
	Event    string `json:"event"`
	Function string `json:"function"`
}

// MatView is one materialized view with its populated state.
type MatView struct {
	Name      string `json:"name"`
	Populated bool   `json:"populated"`
}

// ItemCount sums the enumerated blocker facts.
func (a BlockerArea) ItemCount() int {
	return len(a.Prepared) + len(a.RegColumns) + len(a.EventTriggers) + len(a.MatViews)
}

// MarshalDeterministic serializes the area with canonical ordering and
// returns the payload bytes and their SHA-256 digest.
func (a BlockerArea) MarshalDeterministic() ([]byte, string, error) {
	c := a
	c.Prepared = append([]PreparedXact(nil), a.Prepared...)
	sort.Slice(c.Prepared, func(i, j int) bool { return c.Prepared[i].GID < c.Prepared[j].GID })
	c.Tablespaces = append([]Tablespace(nil), a.Tablespaces...)
	sort.Slice(c.Tablespaces, func(i, j int) bool { return c.Tablespaces[i].Name < c.Tablespaces[j].Name })
	c.RegColumns = append([]RegColumn(nil), a.RegColumns...)
	sort.Slice(c.RegColumns, func(i, j int) bool {
		if c.RegColumns[i].Table != c.RegColumns[j].Table {
			return c.RegColumns[i].Table < c.RegColumns[j].Table
		}
		return c.RegColumns[i].Column < c.RegColumns[j].Column
	})
	c.EventTriggers = append([]EventTrigger(nil), a.EventTriggers...)
	sort.Slice(c.EventTriggers, func(i, j int) bool { return c.EventTriggers[i].Name < c.EventTriggers[j].Name })
	c.MatViews = append([]MatView(nil), a.MatViews...)
	sort.Slice(c.MatViews, func(i, j int) bool { return c.MatViews[i].Name < c.MatViews[j].Name })
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:]), nil
}
