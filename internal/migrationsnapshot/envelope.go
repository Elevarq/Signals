package migrationsnapshot

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Manifest carries the migration-evidence manifest fields
// (migration-evidence-snapshot.md). Kind and the snapshot schema version are
// builder-owned constants.
type Manifest struct {
	CollectorVersion string
	CollectorCommit  string
	CollectedAt      string
	Engine           string
	EngineVersion    string
	SourceCharset    string // original source charset; text is transcoded to UTF-8
	Kind             string // ignored: the builder always emits migration-evidence
	RunMode          string
	ConsistencyPoint ConsistencyPoint
	Target           TargetRef
}

// ConsistencyPoint records how the collection was made consistent.
type ConsistencyPoint struct {
	Mechanism  string `json:"mechanism"`
	Reference  string `json:"reference"`
	RecordedAt string `json:"recorded_at"`
}

// TargetRef identifies the collected source server.
type TargetRef struct {
	Name   string `json:"name"`
	Host   string `json:"host"`
	Port   int    `json:"port"`
	DBName string `json:"dbname"`
}

// AreaDoc is one area entry: manifest fields plus the canonical payload.
type AreaDoc struct {
	Status        string
	SchemaVersion string
	Digest        string
	ItemCount     int
	Payload       []byte
}

// BuildDocument assembles a contract-valid migration-evidence snapshot
// document (EMT-R001/2). Kind and the snapshot schema version are constants
// of the contract; the caller cannot override them (B3).
func BuildDocument(m Manifest, areas map[string]AreaDoc) ([]byte, error) {
	if m.Engine == "" || m.EngineVersion == "" {
		return nil, errors.New("migrationsnapshot: manifest engine and engine version are required")
	}
	if len(areas) == 0 {
		return nil, errors.New("migrationsnapshot: at least one area is required")
	}
	type areaEntry struct {
		Status        string          `json:"status"`
		SchemaVersion string          `json:"schema_version"`
		Digest        string          `json:"digest"`
		ItemCount     int             `json:"item_count"`
		Payload       json.RawMessage `json:"payload"`
	}
	entries := make(map[string]areaEntry, len(areas))
	for name, a := range areas {
		if a.Digest == "" || a.SchemaVersion == "" || a.Status == "" {
			return nil, fmt.Errorf("migrationsnapshot: area %s entry incomplete", name)
		}
		entries[name] = areaEntry{
			Status: a.Status, SchemaVersion: a.SchemaVersion,
			Digest: a.Digest, ItemCount: a.ItemCount, Payload: a.Payload,
		}
	}
	doc := struct {
		Metadata map[string]any       `json:"metadata"`
		Areas    map[string]areaEntry `json:"areas"`
	}{
		Metadata: map[string]any{
			"schema_version":    "signals-snapshot.v1",
			"collector_version": m.CollectorVersion,
			"collector_commit":  m.CollectorCommit,
			"collected_at":      m.CollectedAt,
			"pg_version":        "",
			"engine":            m.Engine,
			"engine_version":    m.EngineVersion,
			"source_charset":    m.SourceCharset,
			"kind":              "migration-evidence",
			"run_mode":          m.RunMode,
			"consistency_point": m.ConsistencyPoint,
			"target":            m.Target,
		},
		Areas: entries,
	}
	return json.Marshal(doc) // map keys marshal sorted: deterministic (EMT-R002)
}
