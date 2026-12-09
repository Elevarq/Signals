package tests

import (
	"os"
	"path/filepath"
	"reflect"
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

// #908 — automated verification of the configuration parameter inventory: every
// per-target parameter the production loader accepts MUST be documented in the
// authoritative schema (features/signals/appendix-b-configuration-schema.md),
// and the inventory must not drift from the code. Reflects the TargetConfig yaml
// tags (the load-bearing per-target surface) and asserts each is present in the
// schema doc. A new field added to the loader without documenting it fails here.
func TestConfig_ParameterInventoryDocumented(t *testing.T) {
	schemaPath := filepath.Join(repoRoot(t), "features", "signals", "appendix-b-configuration-schema.md")
	data, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatalf("read schema doc: %v", err)
	}
	doc := string(data)

	rt := reflect.TypeOf(config.TargetConfig{})
	var undocumented []string
	for i := 0; i < rt.NumField(); i++ {
		tag := rt.Field(i).Tag.Get("yaml")
		if tag == "" {
			continue
		}
		key := strings.SplitN(tag, ",", 2)[0]
		if key == "" || key == "-" {
			continue // not a YAML-surfaced parameter
		}
		if !strings.Contains(doc, key) {
			undocumented = append(undocumented, key)
		}
	}
	if len(undocumented) > 0 {
		t.Errorf("TargetConfig parameters missing from appendix-b-configuration-schema.md (inventory drift, #908): %v", undocumented)
	}
}
