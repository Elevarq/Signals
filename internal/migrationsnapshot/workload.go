package migrationsnapshot

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
)

// WorkloadAreaSchemaVersion identifies the workload-usage area (#1089):
// which objects are actively used, rarely used, or unused — collection
// is capability-gated and the monitoring enablement state is itself
// part of the evidence (epic #1084 decision 4).
const WorkloadAreaSchemaVersion = "workload-usage.v1"

// WorkloadArea is the workload-usage area payload.
type WorkloadArea struct {
	SchemaVersion string     `json:"schema_version"`
	Status        AreaStatus `json:"status"`
	StatusDetail  string     `json:"status_detail,omitempty"`
	// MonitoringConfig records the required option run values on EVERY
	// outcome (INV-AWC-01).
	MonitoringConfig []ConfigParameter  `json:"monitoring_config"`
	Databases        []WorkloadDatabase `json:"databases,omitempty"`
}

// WorkloadDatabase is one database scope of usage evidence.
type WorkloadDatabase struct {
	Name         string       `json:"name"`
	Status       AreaStatus   `json:"status"`
	StatusDetail string       `json:"status_detail,omitempty"`
	ObjectUsage  []UsageEntry `json:"object_usage"`
}

// UsageEntry is one monOpenObjectActivity row; counters are volatile
// point-in-time MDA values.
type UsageEntry struct {
	Object        string `json:"object"`
	IndexID       int    `json:"index_id"`
	LogicalReads  int64  `json:"logical_reads"`
	PhysicalReads int64  `json:"physical_reads"`
	Operations    int64  `json:"operations"`
	UsedCount     int64  `json:"used_count"`
	RowsInserted  int64  `json:"rows_inserted"`
	// RowsUpdated/RowsDeleted/Truncated/Since are DML-tracking facts
	// (Oracle ALL_TAB_MODIFICATIONS, #1081); additive, ASE untouched.
	RowsUpdated int64  `json:"rows_updated,omitempty"`
	RowsDeleted int64  `json:"rows_deleted,omitempty"`
	Truncated   bool   `json:"truncated,omitempty"`
	Since       string `json:"since,omitempty"`
}

// ItemCount returns the number of usage rows across scopes.
func (a WorkloadArea) ItemCount() int {
	n := 0
	for _, d := range a.Databases {
		n += len(d.ObjectUsage)
	}
	return n
}

// MarshalDeterministic serializes the area with canonical ordering and
// returns the payload bytes and their SHA-256 digest.
func (a WorkloadArea) MarshalDeterministic() ([]byte, string, error) {
	c := a
	c.MonitoringConfig = make([]ConfigParameter, len(a.MonitoringConfig))
	copy(c.MonitoringConfig, a.MonitoringConfig)
	sort.Slice(c.MonitoringConfig, func(i, j int) bool {
		return c.MonitoringConfig[i].Name < c.MonitoringConfig[j].Name
	})
	c.Databases = make([]WorkloadDatabase, len(a.Databases))
	copy(c.Databases, a.Databases)
	sort.Slice(c.Databases, func(i, j int) bool { return c.Databases[i].Name < c.Databases[j].Name })
	for di := range c.Databases {
		rows := make([]UsageEntry, len(c.Databases[di].ObjectUsage))
		copy(rows, c.Databases[di].ObjectUsage)
		sort.Slice(rows, func(i, j int) bool {
			if rows[i].Object != rows[j].Object {
				return rows[i].Object < rows[j].Object
			}
			return rows[i].IndexID < rows[j].IndexID
		})
		c.Databases[di].ObjectUsage = rows
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:]), nil
}
