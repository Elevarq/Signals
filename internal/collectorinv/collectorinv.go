// Package collectorinv assembles the canonical, cross-engine collector
// inventory from the live collector registries of every supported engine —
// PostgreSQL (and its TimescaleDB extension collectors), the MySQL-wire family
// (MySQL, MariaDB, SingleStore), and ClickHouse — into a single committed,
// machine-readable artifact (specifications/collectors/collector-inventory.json)
// kept in sync by a CI gate.
//
// This is the ONE inventory assembler: it supersedes the earlier PostgreSQL-only
// machinery that lived in internal/pgqueries. It imports every engine registry
// (no engine registry imports it, so there is no cycle) and emits one entry per
// (engine, collector-id) pair, carrying the code-authoritative intrinsic
// metadata of each collector.
//
// Authority boundary (deliberate, to avoid documentation-vs-reality drift):
//   - This inventory OWNS the collector set and each collector's intrinsic,
//     code-derived metadata: engine applicability, category, minimum server
//     version, required extension (+ floor), sensitivity and the columns
//     redacted on opt-out, and the privilege/perf-schema degrade capabilities
//     that determine which skip reasons a collector may legitimately emit.
//   - It deliberately does NOT restate per-leg release decisions — which
//     collectors are MANDATORY for a given engine/version leg, and which skips
//     are ALLOWED there. Those live once in the independent reviewer's
//     scripts/release-gates/reviewer/g3-expected.json. Duplicating them here
//     would create two sources that silently drift. Consistency between the two
//     is asserted by the bidirectional conformance tests instead.
package collectorinv

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/elevarq/signals/internal/clickhouse"
	"github.com/elevarq/signals/internal/engineid"
	"github.com/elevarq/signals/internal/pgqueries"
	"github.com/elevarq/signals/internal/singlestore"
)

// ContractVersion identifies the schema of collector-inventory.json. Version 2
// introduces the cross-engine `engine` dimension and the intrinsic per-collector
// metadata fields below; version 1 was PostgreSQL-only with just name+category.
// Adding fields or changing the encoding is a deliberate spec amendment that
// bumps this.
const ContractVersion = 2

// EngineClickHouse is the engine identifier for ClickHouse collectors. Unlike
// the MySQL-wire and PostgreSQL engines it has no connection-time identity
// constant in internal/engineid (ClickHouse is not probed over those wires), so
// the canonical string — matching the leg engine in g3-expected.json — lives
// here.
const EngineClickHouse = "clickhouse"

// Entry is one (engine, collector) applicability record. The same collector ID
// may appear under more than one engine (e.g. server_identity_v1 is registered
// for postgresql, mysql and mariadb); each is a distinct Entry. Fields are
// declared in ascending json-tag order so the marshalled object keys are sorted
// (canonical encoding, R120/R126).
type Entry struct {
	Category                     string   `json:"category"`
	ColumnPrivilegeDegradeReason string   `json:"column_privilege_degrade_reason,omitempty"`
	ElevatedPrivilege            string   `json:"elevated_privilege,omitempty"`
	Engine                       string   `json:"engine"`
	HighSensitivity              bool     `json:"high_sensitivity,omitempty"`
	MinServerVersion             int      `json:"min_server_version,omitempty"`
	Name                         string   `json:"name"`
	OwnerOnlyDegrade             bool     `json:"owner_only_degrade,omitempty"`
	PerfSchemaGated              bool     `json:"perf_schema_gated,omitempty"`
	PrivilegedViewDegrade        bool     `json:"privileged_view_degrade,omitempty"`
	RequiresExtension            string   `json:"requires_extension,omitempty"`
	RequiresExtensionMinVersion  string   `json:"requires_extension_min_version,omitempty"`
	SensitiveColumns             []string `json:"sensitive_columns,omitempty"`
	StructuralColumn             string   `json:"structural_column,omitempty"`
}

// mysqlWireEngines is the set of engines served by the MySQL-wire catalog, in a
// stable order. CatalogFor returns the per-engine collector set for each.
var mysqlWireEngines = []string{
	engineid.EngineMySQL,
	engineid.EngineMariaDB,
	engineid.EngineSingleStore,
}

// All returns every (engine, collector) record across all engine registries,
// sorted by (engine, name). It reads only process-global registries populated at
// init() time: no database, no network, no environment dependence.
func All() []Entry {
	var out []Entry

	for _, q := range pgqueries.All() {
		out = append(out, Entry{
			Engine:                       engineid.EnginePostgreSQL,
			Name:                         q.ID,
			Category:                     q.Category,
			MinServerVersion:             q.MinPGVersion,
			RequiresExtension:            q.RequiresExtension,
			RequiresExtensionMinVersion:  q.RequiresExtensionMinVersion,
			HighSensitivity:              q.HighSensitivity,
			SensitiveColumns:             q.SensitiveColumns,
			OwnerOnlyDegrade:             q.OwnerOnlyDegrade,
			PrivilegedViewDegrade:        q.PrivilegedViewDegrade,
			ColumnPrivilegeDegradeReason: q.ColumnPrivilegeDegradeReason,
		})
	}

	for _, eng := range mysqlWireEngines {
		for _, c := range singlestore.CatalogFor(eng) {
			out = append(out, Entry{
				Engine:            eng,
				Name:              c.ID,
				Category:          c.Category,
				HighSensitivity:   c.HighSensitivity,
				SensitiveColumns:  c.SensitiveColumns,
				StructuralColumn:  c.StructuralColumn,
				ElevatedPrivilege: c.ElevatedPrivilege,
				PerfSchemaGated:   c.PerfSchemaGated,
			})
		}
	}

	for _, c := range clickhouse.Catalog() {
		out = append(out, Entry{
			Engine:           EngineClickHouse,
			Name:             c.ID,
			Category:         c.Category,
			HighSensitivity:  c.HighSensitivity,
			SensitiveColumns: c.SensitiveColumns,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Engine != out[j].Engine {
			return out[i].Engine < out[j].Engine
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// document is the on-disk shape. Keys are declared in sorted order (collectors
// before contract_version) for canonical encoding.
type document struct {
	Collectors      []Entry `json:"collectors"`
	ContractVersion int     `json:"contract_version"`
}

// InventoryJSON returns the canonical collector-inventory.json bytes for the
// current registries: two-space indentation, object keys sorted, entries sorted
// by (engine, name), exactly one trailing newline, and no volatile fields.
// Regenerating from unchanged registries is a byte-identical no-op.
func InventoryJSON() ([]byte, error) {
	raw, err := json.MarshalIndent(document{
		Collectors:      All(),
		ContractVersion: ContractVersion,
	}, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal collector inventory: %w", err)
	}
	raw = append(raw, '\n')
	return raw, nil
}

// Compare checks committed inventory bytes against the live registries by
// (engine, name) set equality, reporting the specific drifted records. It does
// not compare bytes — byte-level canonicality is asserted separately by the
// sync test — so a hand-edit that is still set-equal is caught there, while this
// gives a precise missing/extra report.
func Compare(committed []byte) error {
	var doc document
	if err := json.Unmarshal(committed, &doc); err != nil {
		return fmt.Errorf("parse committed inventory: %w", err)
	}

	key := func(engine, name string) string { return engine + "\x00" + name }

	live := map[string]bool{}
	for _, e := range All() {
		live[key(e.Engine, e.Name)] = true
	}
	have := map[string]bool{}
	for _, e := range doc.Collectors {
		have[key(e.Engine, e.Name)] = true
	}

	var missing, extra []string
	for k := range live {
		if !have[k] {
			missing = append(missing, humanKey(k))
		}
	}
	for k := range have {
		if !live[k] {
			extra = append(extra, humanKey(k))
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)

	if len(missing) == 0 && len(extra) == 0 {
		if doc.ContractVersion != ContractVersion {
			return fmt.Errorf("contract_version mismatch: committed %d, want %d", doc.ContractVersion, ContractVersion)
		}
		return nil
	}
	return fmt.Errorf("collector inventory drift: registered-but-missing=%v inventory-but-unregistered=%v", missing, extra)
}

// humanKey renders the internal "engine\x00name" key as "engine:name".
func humanKey(k string) string {
	return strings.Replace(k, "\x00", ":", 1)
}
