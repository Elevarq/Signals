package config

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
)

// customer_reference_test.go — guards for the customer configuration
// reference (customer-config-reference.md, #1008): the reference and the
// facade implementation must not drift silently (CCR-R001/R002), examples
// must be real loadable configurations, and the document must stay inside
// its domain (CCR-R003/R004/R005). TC-CCR-01..05.
//
// Doc-source convention: facade fields are written in backticks WITHOUT a
// colon (`database`); a backticked key WITH a colon (`database:`) reads as
// an advanced-schema top-level section and is banned outside the
// ccr:advanced boundary (CCR-R005).

const customerReferencePath = "../../deploy/standalone/CONFIGURATION.md"

// structYAMLTags returns the yaml tags declared directly on a struct type.
func structYAMLTags(t *testing.T, typ reflect.Type) []string {
	t.Helper()
	var tags []string
	for i := 0; i < typ.NumField(); i++ {
		tag := strings.Split(typ.Field(i).Tag.Get("yaml"), ",")[0]
		if tag == "" || tag == "-" {
			t.Fatalf("%s.%s carries no yaml tag — facade fields must be yaml-addressable", typ.Name(), typ.Field(i).Name)
		}
		tags = append(tags, tag)
	}
	if len(tags) == 0 {
		t.Fatalf("%s declares no fields — guard is vacuous", typ.Name())
	}
	return tags
}

// referenceFieldRows extracts the field names (first backticked token of each
// table row) between the named ccr:fields markers (CCR-R001).
func referenceFieldRows(section string, content string) ([]string, error) {
	start := fmt.Sprintf("<!-- ccr:fields:%s:start -->", section)
	end := fmt.Sprintf("<!-- ccr:fields:%s:end -->", section)
	i := strings.Index(content, start)
	j := strings.Index(content, end)
	if i < 0 || j < 0 || j < i {
		return nil, fmt.Errorf("markers %q/%q missing or inverted", start, end)
	}
	var rows []string
	for _, line := range strings.Split(content[i:j], "\n") {
		if !strings.HasPrefix(line, "| `") {
			continue
		}
		name := line[len("| `"):]
		if k := strings.IndexByte(name, '`'); k > 0 {
			rows = append(rows, name[:k])
		}
	}
	return rows, nil
}

// fieldConsistencyViolations compares documented rows against struct tags in
// both directions (CCR-R001).
func fieldConsistencyViolations(section string, tags, rows []string) []string {
	var violations []string
	tagSet := map[string]bool{}
	for _, tag := range tags {
		tagSet[tag] = true
	}
	rowSet := map[string]bool{}
	for _, row := range rows {
		rowSet[row] = true
		if !tagSet[row] {
			violations = append(violations, fmt.Sprintf("%s: documented field %q does not exist in the facade", section, row))
		}
	}
	for _, tag := range tags {
		if !rowSet[tag] {
			violations = append(violations, fmt.Sprintf("%s: facade field %q is not documented in the reference", section, tag))
		}
	}
	return violations
}

// yamlExamples extracts every ```yaml fenced block (CCR-R002).
func yamlExamples(content string) []string {
	var examples []string
	var current []string
	inYAML := false
	for _, line := range strings.Split(content, "\n") {
		switch {
		case !inYAML && strings.TrimSpace(line) == "```yaml":
			inYAML, current = true, nil
		case inYAML && strings.TrimSpace(line) == "```":
			inYAML = false
			examples = append(examples, strings.Join(current, "\n"))
		case inYAML:
			current = append(current, line)
		}
	}
	return examples
}

// TestCustomerReferenceFieldConsistency — TC-CCR-01/03.
func TestCustomerReferenceFieldConsistency(t *testing.T) {
	raw, err := os.ReadFile(customerReferencePath)
	if err != nil {
		t.Fatalf("customer configuration reference missing: %v", err)
	}
	content := string(raw)
	for section, typ := range map[string]reflect.Type{
		"top":       reflect.TypeOf(customerConfig{}),
		"defaults":  reflect.TypeOf(customerDefaults{}),
		"databases": reflect.TypeOf(customerDatabase{}),
	} {
		rows, err := referenceFieldRows(section, content)
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) == 0 {
			t.Fatalf("section %s documents no fields — guard is vacuous", section)
		}
		for _, v := range fieldConsistencyViolations(section, structYAMLTags(t, typ), rows) {
			t.Error(v)
		}
	}
}

// TestCustomerReferenceExamplesLoad — TC-CCR-02/04: every yaml example loads
// through the exact strict path the daemon uses, and coverage floors hold.
func TestCustomerReferenceExamplesLoad(t *testing.T) {
	raw, err := os.ReadFile(customerReferencePath)
	if err != nil {
		t.Fatalf("customer configuration reference missing: %v", err)
	}
	examples := yamlExamples(string(raw))
	if len(examples) < 8 {
		t.Fatalf("only %d yaml examples — the reference must ship at least 8 (per-engine + scenarios)", len(examples))
	}
	// The shipped starter file is example zero: the reference and the file a
	// customer first touches must not drift apart (reviewer finding, #1008).
	starter, err := os.ReadFile("../../deploy/standalone/config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	examples = append([]string{string(starter)}, examples...)
	engines := map[string]bool{}
	multiTarget := false
	for i, example := range examples {
		cfg, err := loadCustomerConfig([]byte(example))
		if err != nil {
			t.Errorf("example %d does not load through the strict facade loader: %v\n---\n%s", i, err, example)
			continue
		}
		// The loader defers engine membership, PostgreSQL database-required
		// and auth-method coherence to ValidateStrict — run the full daemon
		// path so a guard-green example can never be daemon-rejected.
		if err := resolveDefaultsAndDurations(&cfg); err != nil {
			t.Errorf("example %d fails default/duration resolution: %v", i, err)
			continue
		}
		if _, err := ValidateStrict(cfg); err != nil {
			t.Errorf("example %d fails ValidateStrict: %v\n---\n%s", i, err, example)
			continue
		}
		if len(cfg.Targets) > 1 {
			multiTarget = true
		}
		for _, target := range cfg.Targets {
			engines[target.Engine] = true
		}
	}
	for _, engine := range SupportedEngines {
		if !engines[engine] {
			t.Errorf("no loadable example covers engine %q", engine)
		}
	}
	if !multiTarget {
		t.Error("no example exercises multiple database targets")
	}
}

// TestCustomerReferenceDomain — CCR-R003/R004: no secret-shaped keys, no
// install-command duplication.
func TestCustomerReferenceDomain(t *testing.T) {
	raw, err := os.ReadFile(customerReferencePath)
	if err != nil {
		t.Fatalf("customer configuration reference missing: %v", err)
	}
	content := string(raw)
	if strings.Contains(content, "password:") {
		t.Error("the reference documents a 'password:' key — the facade has no secret field by design (INV-CCF-02); use credential/password_env/secret_ref indirection")
	}
	if strings.Contains(content, "docker compose ") {
		t.Error("the reference carries an install command — installation steps are INSTALL.md's domain (CCR-R004)")
	}
	if strings.Contains(content, "GRANT ") {
		t.Error("the reference carries GRANT SQL — database-side verification is DATABASES.md's domain (CCR-R004)")
	}
	for _, required := range []string{"INSTALL.md", "DATABASES.md", "signalsctl doctor"} {
		if !strings.Contains(content, required) {
			t.Errorf("the reference must cross-reference %q", required)
		}
	}
	for _, v := range advancedBoundaryViolations(content) {
		t.Error(v)
	}
}

// advancedBoundaryViolations enforces CCR-R005: advanced-schema top-level
// keys may be mentioned as config keys only inside the
// ccr:advanced:start/end boundary. The filename signals.yaml is allowed
// anywhere. TC-CCR-05.
func advancedBoundaryViolations(content string) []string {
	start := strings.Index(content, "<!-- ccr:advanced:start -->")
	end := strings.Index(content, "<!-- ccr:advanced:end -->")
	if start < 0 || end < 0 || end < start {
		return []string{"ccr:advanced boundary markers missing or inverted (CCR-R005)"}
	}
	outside := content[:start] + content[end:]
	var violations []string
	for _, key := range []string{"`signals:`", "`api:`", "`targets:`", "`database:`"} {
		if strings.Contains(outside, key) {
			violations = append(violations, fmt.Sprintf("advanced-schema key %s mentioned outside the ccr:advanced boundary (CCR-R005)", key))
		}
	}
	return violations
}

// TestCustomerReferenceGuardsRejectDrift proves the guards are non-vacuous
// against mutated inputs — TC-CCR-03/04 executable.
func TestCustomerReferenceGuardsRejectDrift(t *testing.T) {
	tags := []string{"engine", "host"}
	if v := fieldConsistencyViolations("x", tags, []string{"engine", "host", "phantom"}); len(v) != 1 || !strings.Contains(v[0], "phantom") {
		t.Errorf("phantom documented field not rejected: %v", v)
	}
	if v := fieldConsistencyViolations("x", tags, []string{"engine"}); len(v) != 1 || !strings.Contains(v[0], "host") {
		t.Errorf("undocumented facade field not rejected: %v", v)
	}
	if v := fieldConsistencyViolations("x", tags, []string{"engine", "host"}); len(v) != 0 {
		t.Errorf("consistent sets flagged: %v", v)
	}
	if _, err := loadCustomerConfig([]byte("export_directory: /srv/x\ndatabases:\n  - label: a\n    engine: postgresql\n    host: h\n    database: d\n    username: u\n    not_a_field: 1\n")); err == nil {
		t.Error("strict loader accepted an unknown field — CCR-R002's backing contract is gone")
	}
	if rows, err := referenceFieldRows("x", "<!-- ccr:fields:x:start -->\n| `alpha` | doc |\n| beta | undelimited |\n<!-- ccr:fields:x:end -->"); err != nil || len(rows) != 1 || rows[0] != "alpha" {
		t.Errorf("row extraction wrong: %v %v", rows, err)
	}
	leaky := "see `signals:` internals\n<!-- ccr:advanced:start -->\n`api:` here is fine\n<!-- ccr:advanced:end -->\n"
	if v := advancedBoundaryViolations(leaky); len(v) != 1 || !strings.Contains(v[0], "`signals:`") {
		t.Errorf("advanced key outside the boundary not rejected: %v", v)
	}
	clean := "the filename signals.yaml may appear\n<!-- ccr:advanced:start -->\n`signals:` `api:` `targets:` `database:`\n<!-- ccr:advanced:end -->\n"
	if v := advancedBoundaryViolations(clean); len(v) != 0 {
		t.Errorf("compliant boundary flagged: %v", v)
	}
	if v := advancedBoundaryViolations("no markers at all"); len(v) != 1 {
		t.Errorf("missing boundary markers not rejected: %v", v)
	}
}
