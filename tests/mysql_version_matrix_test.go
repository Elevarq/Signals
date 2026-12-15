package tests

import (
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/elevarq/signals/internal/engineid"
	"github.com/elevarq/signals/internal/singlestore"
)

// TC-VSP-01 (version-support-policy.md VSP-R002): the integration-mysql CI job
// must qualify the MySQL 8.0 legacy line, the 8.4 + 9.7 LTS lines, and the 26.10
// Innovation (calendar-versioned) line as separate pinned live legs. This parses
// the real workflow, so it cannot drift from what CI runs: drop any of these legs
// (leaving a support claim with no evidence) and this goes red. Each leg carries a
// version_prefix matching its line, so the live verifier asserts the exact
// generation (#831: 26.10 -> "26.").
func TestMySQLVersionMatrixQualifies80And84(t *testing.T) {
	b, err := os.ReadFile("../.github/workflows/ci.yml")
	if err != nil {
		t.Fatalf("read ci.yml: %v", err)
	}
	var wf struct {
		Jobs struct {
			IntegrationMySQL struct {
				Strategy struct {
					Matrix struct {
						Include []struct {
							MySQLVersion  string `yaml:"mysql_version"`
							Image         string `yaml:"image"`
							VersionPrefix string `yaml:"version_prefix"`
						} `yaml:"include"`
					} `yaml:"matrix"`
				} `yaml:"strategy"`
			} `yaml:"integration-mysql"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatalf("parse ci.yml: %v", err)
	}

	legs := wf.Jobs.IntegrationMySQL.Strategy.Matrix.Include
	if len(legs) < 4 {
		t.Fatalf("integration-mysql must qualify >=4 MySQL versions (8.0 + 8.4 LTS + 9.7 LTS + 26.10 Innovation); got %d legs (VSP-R002)", len(legs))
	}
	// Each qualified line must be present, pinned by digest, and carry a
	// version_prefix matching its line (so the live verifier asserts the exact
	// generation, not just a shared major).
	want := map[string]string{
		"8.0":   "8.",
		"8.4":   "8.",
		"9.7":   "9.",
		"26.10": "26.",
	}
	seen := map[string]bool{}
	for _, leg := range legs {
		prefix, ok := want[leg.MySQLVersion]
		if ok {
			seen[leg.MySQLVersion] = true
			if leg.VersionPrefix != prefix {
				t.Errorf("integration-mysql leg %q version_prefix=%q, want %q (VSP-R002)", leg.MySQLVersion, leg.VersionPrefix, prefix)
			}
		}
		// Each qualified leg must be a pinned digest, never a float tag (VSP-R001).
		if !strings.Contains(leg.Image, "@sha256:") {
			t.Errorf("integration-mysql leg %q image %q must be pinned by digest", leg.MySQLVersion, leg.Image)
		}
	}
	for v := range want {
		if !seen[v] {
			t.Errorf("integration-mysql must include a live-qualified MySQL %s leg (VSP-R002)", v)
		}
	}
}

// TC-MYG-04 (#1009). The grant rule describes the registered catalog, including
// shared collectors such as server_identity_v1. The expected set and live
// outcomes have their own tests, so this check needs no second list of IDs.
func TestMySQLGrantCatalogCount(t *testing.T) {
	doc, err := os.ReadFile("../specifications/mysql-grants.md")
	if err != nil {
		t.Fatal(err)
	}
	row := regexp.MustCompile(`(?m)^\|\s*\*\*MYG-R001\*\*\s*\|[^|\n]*\b([0-9]+) collectors\b`)
	m := row.FindSubmatch(doc)
	if m == nil {
		t.Fatal("mysql-grants.md MYG-R001 must state the collector count")
	}
	if n := len(singlestore.CatalogFor(engineid.EngineMySQL)); string(m[1]) != strconv.Itoa(n) {
		t.Fatalf("mysql-grants.md MYG-R001 says %s collectors, MySQL registry has %d", m[1], n)
	}
}
