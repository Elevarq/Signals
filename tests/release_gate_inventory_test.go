package tests

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// parseGateInventory extracts the canonical mandatory-gate inventory from the
// STDD spec's machine-readable `gate-inventory` fenced block (RAG-R007, #982).
//
// The block is the single authoritative declaration:
//
//	```gate-inventory
//	release-gates: G1, G2, ...
//	merge-acceptances: docker-cleanroom, ...
//	```
//
// Parsing fails closed: a missing block, a missing/empty key, an unknown key,
// or a duplicate key is an error, never a silently-empty set — an empty
// canonical set would make every enforcement assertion below vacuously green.
func parseGateInventory(md string) (releaseGates, mergeAcceptances []string, err error) {
	const fence = "```gate-inventory"
	start := strings.Index(md, fence)
	if start < 0 {
		return nil, nil, fmt.Errorf("no ```gate-inventory block found — the canonical mandatory-gate inventory must be declared in the spec (RAG-R007)")
	}
	rest := md[start+len(fence):]
	end := strings.Index(rest, "```")
	if end < 0 {
		return nil, nil, fmt.Errorf("unterminated ```gate-inventory block")
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(rest[:end], "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			return nil, nil, fmt.Errorf("malformed gate-inventory line %q (want `key: v1, v2, ...`)", line)
		}
		key = strings.TrimSpace(key)
		if seen[key] {
			return nil, nil, fmt.Errorf("duplicate gate-inventory key %q", key)
		}
		seen[key] = true
		var items []string
		for _, it := range strings.Split(val, ",") {
			if it = strings.TrimSpace(it); it != "" {
				items = append(items, it)
			}
		}
		if len(items) == 0 {
			return nil, nil, fmt.Errorf("gate-inventory key %q declares no entries — an empty canonical set would make enforcement vacuous", key)
		}
		switch key {
		case "release-gates":
			releaseGates = items
		case "merge-acceptances":
			mergeAcceptances = items
		default:
			return nil, nil, fmt.Errorf("unknown gate-inventory key %q", key)
		}
	}
	if releaseGates == nil {
		return nil, nil, fmt.Errorf("gate-inventory block declares no release-gates")
	}
	if mergeAcceptances == nil {
		return nil, nil, fmt.Errorf("gate-inventory block declares no merge-acceptances")
	}
	return releaseGates, mergeAcceptances, nil
}

// loadCanonicalGateInventory reads the inventory from the authoritative spec
// file for use by the enforcement audit.
func loadCanonicalGateInventory(t *testing.T) (releaseGates, mergeAcceptances []string) {
	t.Helper()
	raw, err := os.ReadFile("../specifications/release-acceptance-gates.md")
	if err != nil {
		t.Fatalf("read release-acceptance-gates.md: %v", err)
	}
	releaseGates, mergeAcceptances, err = parseGateInventory(string(raw))
	if err != nil {
		t.Fatalf("canonical gate inventory unavailable: %v — a gate may only be added/removed via this spec block (RAG-R007, #982)", err)
	}
	return releaseGates, mergeAcceptances
}

// TestGateInventoryParserFailsClosed pins the parser's failure semantics
// (AC-RAG-07): the canonical set can never be silently empty or partial.
func TestGateInventoryParserFailsClosed(t *testing.T) {
	valid := "```gate-inventory\nrelease-gates: G1, G2\nmerge-acceptances: docker-cleanroom\n```\n"
	rg, ma, err := parseGateInventory("# spec\n\n" + valid)
	if err != nil {
		t.Fatalf("valid block must parse, got: %v", err)
	}
	if len(rg) != 2 || rg[0] != "G1" || rg[1] != "G2" {
		t.Errorf("release-gates parsed wrong: %v", rg)
	}
	if len(ma) != 1 || ma[0] != "docker-cleanroom" {
		t.Errorf("merge-acceptances parsed wrong: %v", ma)
	}

	bad := map[string]string{
		"missing block":       "# spec with no block\n",
		"unterminated block":  "```gate-inventory\nrelease-gates: G1\n",
		"missing release key": "```gate-inventory\nmerge-acceptances: a\n```",
		"missing merge key":   "```gate-inventory\nrelease-gates: G1\n```",
		"empty value":         "```gate-inventory\nrelease-gates:\nmerge-acceptances: a\n```",
		"malformed line":      "```gate-inventory\nrelease-gates G1\n```",
		"unknown key":         "```gate-inventory\nrelease-gates: G1\nmerge-acceptances: a\nextra-key: x\n```",
		"duplicate key":       "```gate-inventory\nrelease-gates: G1\nrelease-gates: G2\nmerge-acceptances: a\n```",
	}
	for name, md := range bad {
		if _, _, err := parseGateInventory(md); err == nil {
			t.Errorf("%s: parser must fail closed, got nil error", name)
		}
	}
}

// TestGateInventoryDeclaredInSpec asserts the real spec carries the
// machine-readable inventory and that it is non-trivial (AC-RAG-06). The
// enforcement audit (TestReleaseEnforcementContract) then proves the workflows
// agree with it in both directions — so a two-sided deletion (workflow + set)
// is impossible without a visible, reviewable edit to the spec block (#982).
func TestGateInventoryDeclaredInSpec(t *testing.T) {
	releaseGates, mergeAcceptances := loadCanonicalGateInventory(t)
	t.Logf("canonical release gates (from spec): %v", releaseGates)
	t.Logf("canonical merge acceptances (from spec): %v", mergeAcceptances)
}
