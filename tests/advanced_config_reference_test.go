package tests

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/elevarq/signals/internal/collector"
	"github.com/elevarq/signals/internal/config"
	"gopkg.in/yaml.v3"
)

func advancedReference(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot(t), "features", "signals", "appendix-b-configuration-schema.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// AC-CFG-04. The example must start under production policy without a
// weakening flag. Resolve only synthetic credentials, with no network calls.
func TestAdvancedReferenceExample(t *testing.T) {
	for _, pair := range os.Environ() {
		key, _, _ := strings.Cut(pair, "=")
		if strings.HasPrefix(key, "SIGNALS_") {
			t.Setenv(key, "")
		}
	}
	_, body, ok := strings.Cut(advancedReference(t), "```yaml\n")
	example, _, end := strings.Cut(body, "\n```")
	if !ok || !end {
		t.Fatal("missing YAML example")
	}
	path := filepath.Join(t.TempDir(), "signals.yaml")
	if err := os.WriteFile(path, []byte(example), 0600); err != nil {
		t.Fatal(err)
	}
	load := func() config.Config {
		t.Helper()
		cfg, err := config.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = config.ValidateEffective(cfg.Env, cfg); err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	cfg := load()
	sample, err := config.Load(filepath.Join(repoRoot(t), "examples", "signals.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = config.ValidateEffective(sample.Env, sample); err != nil {
		t.Errorf("annotated example: %v", err)
	}
	if cfg.Env != "prod" || cfg.Signals.PollInterval != 5*time.Minute || len(cfg.Targets) != len(config.SupportedEngines) {
		t.Fatal("expected production example for each engine with default polling")
	}
	seen := map[string]bool{}
	for _, target := range cfg.Targets {
		engine := target.EffectiveEngine()
		if !target.Enabled || target.SSLMode != "verify-full" || seen[engine] || target.PasswordEnv == "" {
			t.Fatalf("check engine, credentials and TLS for %s", target.Name)
		}
		seen[engine] = true
		t.Setenv(target.PasswordEnv, "fixture-"+engine)
	}
	for _, target := range cfg.Targets {
		got, err := collector.ResolvePassword(target)
		if err != nil || got != "fixture-"+target.EffectiveEngine() {
			t.Fatalf("password reference for %s: %v", target.Name, err)
		}
	}
	t.Setenv("SIGNALS_POLL_INTERVAL", "9m")
	t.Setenv("SIGNALS_TARGET_HOST", "additional.example.com")
	t.Setenv("SIGNALS_TARGET_USER", "reader")
	t.Setenv("SIGNALS_TARGET_SSLMODE", "verify-full")
	t.Setenv("SIGNALS_TARGET_ENGINE", "mariadb")
	overridden := load()
	if overridden.Signals.PollInterval != 9*time.Minute || len(overridden.Targets) != len(cfg.Targets)+1 || !reflect.DeepEqual(cfg.Targets, overridden.Targets[:len(cfg.Targets)]) {
		t.Fatal("unexpected scalar or target precedence")
	}
	last := overridden.Targets[len(cfg.Targets)]
	if last.Port != 3306 || last.DBName != "" || last.Host != "additional.example.com" {
		t.Fatal("unexpected environment target defaults")
	}
}

// AC-CFG-05. A disabled exporter can package snapshots from both sides of
// an opt-out. Check the documented metadata excerpt against that actual ZIP.
func TestAdvancedReferenceExportPolicy(t *testing.T) {
	// Single-policy histories are JSON strings in collection_policy. The
	// top-level Boolean describes the exporter at packaging time.
	for _, flag := range []bool{false, true} {
		history := openTestDB(t)
		tid := ctpTarget(t, history)
		seedPolicySnapshot(t, history, "uniform", tid, time.Now().UTC().Format(time.RFC3339), ctpBoolPtr(false), ctpBoolPtr(flag))
		metadata := ctpExportMetadata(t, history)
		const name = "high_sensitivity_collectors_enabled"
		value := ctpCollectionPolicy(t, metadata)[name]
		if _, isBool := metadata[name].(bool); !isBool || value != fmt.Sprint(flag) {
			t.Fatalf("unexpected metadata types or value for uniform history %v", flag)
		}
		section, _, _ := strings.Cut(advancedReference(t), "## TLS validation")
		_, policy, found := strings.Cut(section, "Check `collection_policy.high_sensitivity_collectors_enabled`")
		if !found || !strings.Contains(policy, fmt.Sprintf("`%q`", value)) {
			t.Errorf("document the exact JSON string %q for uniform aggregate history", value)
		}
	}

	store := openTestDB(t)
	target := ctpTarget(t, store)
	now := time.Now().UTC()
	seedPolicySnapshot(t, store, "before", target, now.Add(-time.Hour).Format(time.RFC3339), ctpBoolPtr(false), ctpBoolPtr(true))
	seedPolicySnapshot(t, store, "after", target, now.Format(time.RFC3339), ctpBoolPtr(false), ctpBoolPtr(false))
	meta := ctpExportMetadata(t, store)
	const key = "high_sensitivity_collectors_enabled"
	excerpt := map[string]any{
		key:                 meta[key],
		"collection_policy": map[string]any{key: ctpCollectionPolicy(t, meta)[key]},
	}
	if meta[key] != false || ctpCollectionPolicy(t, meta)[key] != "mixed" {
		t.Fatalf("expected a disabled exporter with mixed history, got %v", excerpt)
	}
	_, body, ok := strings.Cut(advancedReference(t), "```json\n")
	example, _, end := strings.Cut(body, "\n```")
	if !ok || !end {
		t.Fatal("missing metadata.json example for mixed history")
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(example), &doc); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(doc, excerpt) {
		t.Errorf("reference says %v, exported metadata has %v", doc, excerpt)
	}
}

// Check complete paths, types and actual input defaults. The existing #908
// word inventory alone accepts a field name mentioned only in prose.
func TestAdvancedReferenceInventory(t *testing.T) {
	doc := advancedReference(t)
	var check func(string, reflect.Value)
	check = func(prefix string, v reflect.Value) {
		for i := 0; i < v.NumField(); i++ {
			key, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("yaml"), ",")
			if key == "" || key == "-" {
				continue
			}
			name := prefix + key
			field := v.Field(i)
			kind, def := field.Kind().String(), fmt.Sprint(field.Interface())
			switch field.Kind() {
			case reflect.Struct:
				check(name+".", field)
				continue
			case reflect.Slice:
				if field.Type().Elem().Kind() == reflect.Struct {
					item := reflect.New(field.Type().Elem())
					if err := yaml.Unmarshal([]byte("{}"), item.Interface()); err != nil {
						t.Fatal(err)
					}
					check(name+"[].", item.Elem())
					continue
				}
				kind = "string list"
			case reflect.Pointer:
				kind = field.Type().Elem().Kind().String()
				if field.IsNil() {
					def = "unset"
				} else {
					def = fmt.Sprint(field.Elem().Interface())
				}
			case reflect.String:
				if def == "" {
					def = `""`
				}
			}
			row := fmt.Sprintf("| `%s` | %s | `%s` |", name, kind, def)
			if !strings.Contains(doc, row) {
				t.Errorf("missing field, type or default: %s", row)
			}
		}
	}
	check("", reflect.ValueOf(config.DefaultConfig()))
	src, err := os.ReadFile(filepath.Join(repoRoot(t), "internal", "config", "config.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, match := range regexp.MustCompile(`(?:Getenv|parseEnvBool|parseEnvInt)\("(SIGNALS_[A-Z0-9_]+)"\)`).FindAllStringSubmatch(string(src), -1) {
		if !strings.Contains(doc, "| `"+match[1]+"` |") {
			t.Errorf("undocumented override %s", match[1])
		}
	}
}
