package migrationsnapshot

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
)

// ReplicationAreaSchemaVersion identifies the replication-posture area
// (#1133): the inputs for choosing pg_upgrade vs dump/restore vs
// logical replication. Facts only; the method decision is downstream
// (epic #1128 boundary).
const ReplicationAreaSchemaVersion = "replication-posture.v1"

// ReplicationArea is the replication-posture area payload.
type ReplicationArea struct {
	SchemaVersion string     `json:"schema_version"`
	Status        AreaStatus `json:"status"`
	StatusDetail  string     `json:"status_detail,omitempty"`

	WALLevel            string `json:"wal_level"`
	MaxReplicationSlots string `json:"max_replication_slots"`
	MaxWALSenders       string `json:"max_wal_senders"`
	SyncStandbyNames    string `json:"synchronous_standby_names"`

	Slots         []ReplicationSlot `json:"slots"`
	Publications  []Publication     `json:"publications"`
	Subscriptions []Subscription    `json:"subscriptions"`

	// StandbyCount is a volatile point-in-time fact (B4).
	StandbyCount int `json:"standby_count"`

	DatabaseSizeBytes int64          `json:"database_size_bytes"`
	TopRelations      []RelationSize `json:"top_relations"`
}

// ReplicationSlot is one slot.
type ReplicationSlot struct {
	Name   string `json:"name"`
	Plugin string `json:"plugin,omitempty"`
	Type   string `json:"type"`
	Active bool   `json:"active"`
}

// Publication is one logical publication.
type Publication struct {
	Name      string `json:"name"`
	AllTables bool   `json:"all_tables"`
}

// Subscription is one logical subscription.
type Subscription struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

// RelationSize is one relation's total size.
type RelationSize struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

// ItemCount sums slots, publications and subscriptions.
func (a ReplicationArea) ItemCount() int {
	return len(a.Slots) + len(a.Publications) + len(a.Subscriptions)
}

// MarshalDeterministic serializes the area with canonical ordering and
// returns the payload bytes and their SHA-256 digest.
func (a ReplicationArea) MarshalDeterministic() ([]byte, string, error) {
	c := a
	c.Slots = append([]ReplicationSlot(nil), a.Slots...)
	sort.Slice(c.Slots, func(i, j int) bool { return c.Slots[i].Name < c.Slots[j].Name })
	c.Publications = append([]Publication(nil), a.Publications...)
	sort.Slice(c.Publications, func(i, j int) bool { return c.Publications[i].Name < c.Publications[j].Name })
	c.Subscriptions = append([]Subscription(nil), a.Subscriptions...)
	sort.Slice(c.Subscriptions, func(i, j int) bool { return c.Subscriptions[i].Name < c.Subscriptions[j].Name })
	c.TopRelations = append([]RelationSize(nil), a.TopRelations...)
	sort.Slice(c.TopRelations, func(i, j int) bool {
		if c.TopRelations[i].Bytes != c.TopRelations[j].Bytes {
			return c.TopRelations[i].Bytes > c.TopRelations[j].Bytes
		}
		return c.TopRelations[i].Name < c.TopRelations[j].Name
	})
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:]), nil
}
