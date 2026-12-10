package tests

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/config"
)

// #909 — verify heterogeneous multi-target configuration through a SINGLE YAML
// file: one signals.yaml drives multiple targets of DIFFERENT engines, each with
// independent connection config. examples/signals.jkl.yaml is the canonical case
// (2 PostgreSQL + 1 MySQL). This asserts the file loads under the production
// loader and genuinely exercises >=2 distinct engines across >=3 enabled targets
// with independent host/port — not merely multiple targets of one engine.
func TestConfig_HeterogeneousMultiTargetSingleYAML(t *testing.T) {
	path := filepath.Join(repoRoot(t), "examples", "signals.jkl.yaml")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("load %s under the production loader: %v", path, err)
	}
	enabled := 0
	engines := map[string]bool{}
	hosts := map[string]bool{}
	for _, tgt := range cfg.Targets {
		if !tgt.Enabled {
			continue
		}
		enabled++
		engines[tgt.EffectiveEngine()] = true
		hosts[tgt.Host] = true
	}
	if enabled < 3 {
		t.Errorf("heterogeneous single-YAML config must drive >=3 enabled targets; got %d", enabled)
	}
	if len(engines) < 2 {
		t.Errorf("single-YAML config must be HETEROGENEOUS (>=2 distinct engines); got %d: %v", len(engines), engines)
	}
	if len(hosts) < enabled {
		t.Errorf("each target must have independent connection config (distinct host); got %d hosts for %d targets", len(hosts), enabled)
	}
}

// collectYAMLKeys walks a config struct type recursively, descending into nested
// structs and slices/pointers of structs, and returns every distinct YAML-surfaced
// parameter key (the part before any comma in the `yaml:"..."` tag). Fields tagged
// `yaml:"-"` (env-only) and untagged fields are not YAML-surfaced and are skipped.
func collectYAMLKeys(rt reflect.Type, out *[]string, have map[string]bool, seen map[reflect.Type]bool) {
	for rt.Kind() == reflect.Pointer || rt.Kind() == reflect.Slice || rt.Kind() == reflect.Array {
		rt = rt.Elem()
	}
	if rt.Kind() != reflect.Struct || seen[rt] {
		return
	}
	seen[rt] = true
	for i := 0; i < rt.NumField(); i++ {
		f := rt.Field(i)
		tag := f.Tag.Get("yaml")
		if tag != "" {
			if key := strings.SplitN(tag, ",", 2)[0]; key != "" && key != "-" && !have[key] {
				have[key] = true
				*out = append(*out, key)
			}
		}
		// Recurse into the field's (possibly pointer/slice-wrapped) type so the
		// whole config tree is covered, not just the top level.
		ft := f.Type
		for ft.Kind() == reflect.Pointer || ft.Kind() == reflect.Slice || ft.Kind() == reflect.Array {
			ft = ft.Elem()
		}
		if ft.Kind() == reflect.Struct {
			collectYAMLKeys(ft, out, have, seen)
		}
	}
}

// TestConfig_ParameterInventoryDocumented is the #908 automated-verification gate:
// EVERY YAML-surfaced configuration parameter across the ENTIRE config tree (root
// Config and all nested structs — signals, targets, api, database, circuit,
// retention, per-target collector settings, TLS and auth) must appear in the
// single authoritative reference, appendix-b-configuration-schema.md. A new config
// field added without documenting it fails here, so the inventory cannot drift.
func TestConfig_ParameterInventoryDocumented(t *testing.T) {
	schemaPath := filepath.Join(repoRoot(t), "features", "signals", "appendix-b-configuration-schema.md")
	data, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatalf("read schema doc: %v", err)
	}
	doc := string(data)

	var keys []string
	collectYAMLKeys(reflect.TypeOf(config.Config{}), &keys, map[string]bool{}, map[reflect.Type]bool{})
	sort.Strings(keys)
	if len(keys) == 0 {
		t.Fatal("no YAML-surfaced config parameters discovered — reflection walk is broken")
	}

	var undocumented []string
	for _, key := range keys {
		if !strings.Contains(doc, key) {
			undocumented = append(undocumented, key)
		}
	}
	if len(undocumented) > 0 {
		t.Errorf("config parameters missing from appendix-b-configuration-schema.md (inventory drift, #908): %v", undocumented)
	}
}
