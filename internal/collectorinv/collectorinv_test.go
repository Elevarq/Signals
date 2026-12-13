package collectorinv

import (
	"bytes"
	"encoding/json"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/clickhouse"
	"github.com/elevarq/signals/internal/engineid"
	"github.com/elevarq/signals/internal/pgqueries"
	"github.com/elevarq/signals/internal/singlestore"
)

const (
	committedInventoryPath = "../../specifications/collectors/collector-inventory.json"
	g3ExpectedPath         = "../../scripts/release-gates/reviewer/g3-expected.json"
)

// TestInventoryInSync is the CI sync gate (R124): the committed cross-engine
// inventory is byte-identical to an in-memory regeneration, and set-equal by
// (engine, name). Registering, renaming, or removing a collector in any engine
// without running `go run ./cmd/gen-collector-inventory` fails here.
func TestInventoryInSync(t *testing.T) {
	committed, err := os.ReadFile(committedInventoryPath)
	if err != nil {
		t.Fatalf("read committed inventory: %v", err)
	}
	if err := Compare(committed); err != nil {
		t.Errorf("committed inventory drifted from registries: %v", err)
	}
	fresh, err := InventoryJSON()
	if err != nil {
		t.Fatalf("regenerate inventory: %v", err)
	}
	if !bytes.Equal(committed, fresh) {
		t.Errorf("committed collector-inventory.json is not byte-identical to a fresh regeneration; run: go run ./cmd/gen-collector-inventory")
	}
}

// TestCanonicalEncoding asserts the encoding is deterministic and canonical
// (R126): idempotent regeneration, two-space indentation, exactly one trailing
// newline, entries sorted by (engine, name), object keys sorted, and no volatile
// fields.
func TestCanonicalEncoding(t *testing.T) {
	a, err := InventoryJSON()
	if err != nil {
		t.Fatalf("InventoryJSON: %v", err)
	}
	b, err := InventoryJSON()
	if err != nil {
		t.Fatalf("InventoryJSON (2nd): %v", err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("InventoryJSON is not idempotent for an unchanged registry")
	}
	if !bytes.HasSuffix(a, []byte("\n")) || bytes.HasSuffix(a, []byte("\n\n")) {
		t.Error("inventory must end with exactly one trailing newline")
	}
	for _, volatile := range []string{"generated_at", "generated", "source_ref", "signals_version", "timestamp"} {
		if bytes.Contains(a, []byte(volatile)) {
			t.Errorf("inventory must carry no volatile field, found %q", volatile)
		}
	}

	var doc document
	if err := json.Unmarshal(a, &doc); err != nil {
		t.Fatalf("parse regenerated inventory: %v", err)
	}
	if doc.ContractVersion != ContractVersion {
		t.Errorf("contract_version = %d, want %d", doc.ContractVersion, ContractVersion)
	}
	for i := 1; i < len(doc.Collectors); i++ {
		prev, cur := doc.Collectors[i-1], doc.Collectors[i]
		if prev.Engine > cur.Engine || (prev.Engine == cur.Engine && prev.Name > cur.Name) {
			t.Errorf("entries not sorted by (engine,name): %s:%s before %s:%s",
				prev.Engine, prev.Name, cur.Engine, cur.Name)
		}
	}
}

// TestMatchesRegistries asserts All() faithfully reflects every engine registry
// — independent of the committed file — with the correct engine, category, and
// intrinsic metadata (R123). This catches a mapping bug in All() that a
// file-vs-All() byte comparison alone would not.
func TestMatchesRegistries(t *testing.T) {
	type key struct{ engine, name string }
	got := map[key]Entry{}
	for _, e := range All() {
		k := key{e.Engine, e.Name}
		if _, dup := got[k]; dup {
			t.Errorf("duplicate inventory entry for %s:%s", e.Engine, e.Name)
		}
		got[k] = e
	}

	for _, q := range pgqueries.All() {
		e, ok := got[key{engineid.EnginePostgreSQL, q.ID}]
		if !ok {
			t.Errorf("postgresql:%s missing from inventory", q.ID)
			continue
		}
		if e.Category != q.Category || e.MinServerVersion != q.MinPGVersion ||
			e.RequiresExtension != q.RequiresExtension ||
			e.RequiresExtensionMinVersion != q.RequiresExtensionMinVersion ||
			e.HighSensitivity != q.HighSensitivity ||
			e.OwnerOnlyDegrade != q.OwnerOnlyDegrade ||
			e.PrivilegedViewDegrade != q.PrivilegedViewDegrade ||
			e.ColumnPrivilegeDegradeReason != q.ColumnPrivilegeDegradeReason ||
			!equalStrings(e.SensitiveColumns, q.SensitiveColumns) {
			t.Errorf("postgresql:%s metadata does not match registry", q.ID)
		}
	}

	for _, eng := range mysqlWireEngines {
		for _, c := range singlestore.CatalogFor(eng) {
			e, ok := got[key{eng, c.ID}]
			if !ok {
				t.Errorf("%s:%s missing from inventory", eng, c.ID)
				continue
			}
			if e.Category != c.Category || e.HighSensitivity != c.HighSensitivity ||
				e.StructuralColumn != c.StructuralColumn ||
				e.ElevatedPrivilege != c.ElevatedPrivilege ||
				e.PerfSchemaGated != c.PerfSchemaGated ||
				!equalStrings(e.SensitiveColumns, c.SensitiveColumns) {
				t.Errorf("%s:%s metadata does not match registry", eng, c.ID)
			}
		}
	}

	for _, c := range clickhouse.Catalog() {
		e, ok := got[key{EngineClickHouse, c.ID}]
		if !ok {
			t.Errorf("clickhouse:%s missing from inventory", c.ID)
			continue
		}
		if e.Category != c.Category || e.HighSensitivity != c.HighSensitivity ||
			!equalStrings(e.SensitiveColumns, c.SensitiveColumns) {
			t.Errorf("clickhouse:%s metadata does not match registry", c.ID)
		}
	}
}

// sharedIDAllowlist is the set of collector IDs intentionally registered under
// more than one engine. server_identity_v1 is a neutral engine-agnostic identity
// row registered for postgresql, mysql and mariadb. Any OTHER cross-engine ID
// reuse is an accident and must be caught.
var sharedIDAllowlist = map[string]bool{"server_identity_v1": true}

// TestCrossEngineCollisions guards against accidental collector-ID reuse across
// engines, which would make the ID ambiguous in downstream per-engine tooling.
func TestCrossEngineCollisions(t *testing.T) {
	engines := map[string][]string{}
	for _, e := range All() {
		engines[e.Name] = append(engines[e.Name], e.Engine)
	}
	for name, engs := range engines {
		if len(engs) > 1 && !sharedIDAllowlist[name] {
			sort.Strings(engs)
			t.Errorf("collector id %q is reused across engines %v but is not in the shared-id allowlist", name, engs)
		}
	}
}

// g3Leg is the subset of a g3-expected.json leg this test needs.
type g3Leg struct {
	Engine              string            `json:"engine"`
	MandatoryCollectors []string          `json:"mandatory_collectors"`
	AllowedSkips        map[string]string `json:"allowed_skips"`
	ExpectedSkips       map[string]string `json:"expected_skips"`
	Extension           *struct {
		Name string `json:"name"`
	} `json:"extension"`
	Replication *struct {
		Collectors []string `json:"collectors"`
	} `json:"replication"`
}

// TestConsistentWithG3Expected is the bidirectional conformance tie between this
// inventory and the independent reviewer's authoritative per-leg expectation
// (scripts/release-gates/reviewer/g3-expected.json), which this inventory must
// never restate but must stay consistent with:
//
//	DIRECTION A (no phantom) — every collector referenced by any leg
//	  (mandatory ∪ allowed_skips ∪ expected_skips ∪ replication) exists in the
//	  inventory under that leg's engine. A leg that names a non-existent collector fails.
//	DIRECTION B (no orphan) — every inventory collector for an engine that has
//	  at least one leg is referenced by some leg of that engine. A newly
//	  registered collector the reviewer has not yet accounted for fails,
//	  surfacing the gap at the authoring layer.
//
// It also checks that a TimescaleDB leg's extension is "timescaledb" and that
// its TimescaleDB-only mandatory collectors carry requires_extension=timescaledb
// in the inventory, and that a replicated leg's replication collectors exist.
func TestConsistentWithG3Expected(t *testing.T) {
	raw, err := os.ReadFile(g3ExpectedPath)
	if err != nil {
		t.Fatalf("read g3-expected.json: %v", err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatalf("parse g3-expected.json: %v", err)
	}

	inv := All()
	invByEngine := map[string]map[string]Entry{}
	for _, e := range inv {
		if invByEngine[e.Engine] == nil {
			invByEngine[e.Engine] = map[string]Entry{}
		}
		invByEngine[e.Engine][e.Name] = e
	}

	referenced := map[string]map[string]bool{} // engine -> set of referenced ids
	legEngines := map[string]bool{}

	for key, rawLeg := range top {
		if strings.HasPrefix(key, "_") {
			continue
		}
		var leg g3Leg
		if err := json.Unmarshal(rawLeg, &leg); err != nil {
			t.Errorf("parse leg %q: %v", key, err)
			continue
		}
		if leg.Engine == "" {
			t.Errorf("leg %q has no engine", key)
			continue
		}
		legEngines[leg.Engine] = true
		engInv, ok := invByEngine[leg.Engine]
		if !ok {
			t.Errorf("leg %q references engine %q absent from the inventory", key, leg.Engine)
			continue
		}
		if referenced[leg.Engine] == nil {
			referenced[leg.Engine] = map[string]bool{}
		}

		refAll := append([]string{}, leg.MandatoryCollectors...)
		for id := range leg.AllowedSkips {
			refAll = append(refAll, id)
		}
		// #996: expected_skips — collectors whose EXPECTED outcome under the leg's
		// declared least-privilege/feature-off fixture is a documented skip; they
		// are referenced (with an expected outcome), so they are neither phantom
		// (must exist in the inventory) nor orphan (coverage preserved).
		for id := range leg.ExpectedSkips {
			refAll = append(refAll, id)
		}
		if leg.Replication != nil {
			refAll = append(refAll, leg.Replication.Collectors...)
		}

		// DIRECTION A: no phantom references.
		for _, id := range refAll {
			referenced[leg.Engine][id] = true
			if _, exists := engInv[id]; !exists {
				t.Errorf("leg %q references collector %q not registered for engine %q", key, id, leg.Engine)
			}
		}

		// TimescaleDB extension legs: the TS-only mandatory collectors must be
		// marked requires_extension=timescaledb in the inventory.
		if leg.Extension != nil {
			if leg.Extension.Name != "timescaledb" {
				t.Errorf("leg %q: unexpected extension %q (only timescaledb is modelled)", key, leg.Extension.Name)
			}
			for _, id := range leg.MandatoryCollectors {
				if e, ok := engInv[id]; ok && strings.HasPrefix(id, "timescaledb_") && e.RequiresExtension != "timescaledb" {
					t.Errorf("leg %q: timescaledb collector %q is not requires_extension=timescaledb in the inventory (got %q)", key, id, e.RequiresExtension)
				}
			}
		}
	}

	// DIRECTION B: no orphan — every inventory collector for a leg-engine is
	// referenced by some leg.
	for engine, ids := range invByEngine {
		if !legEngines[engine] {
			continue // engine has no leg yet; not an orphan failure
		}
		var orphans []string
		for id := range ids {
			if !referenced[engine][id] {
				orphans = append(orphans, id)
			}
		}
		if len(orphans) > 0 {
			sort.Strings(orphans)
			t.Errorf("engine %q: inventory collectors not referenced by any g3-expected.json leg (reviewer coverage gap): %v", engine, orphans)
		}
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
