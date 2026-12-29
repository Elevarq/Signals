package tests

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

// Evidence-era pinning for the genuine-evidence replay (GER-R001/R002,
// #1165): preserved evidence verifies against its contemporaneous pinned
// expectations snapshot, never the live contract — so registering a new
// collector never flips historical verdicts, and the live contract carries
// no replay-driven exemptions.

const (
	replayScript  = "../scripts/release-gates/reviewer/g3-replay-regression-test.sh"
	pinnedSnap    = "../scripts/release-gates/reviewer/testdata/g3-replay/g3-expected.pinned.json"
	liveExpected  = "../scripts/release-gates/reviewer/g3-expected.json"
	vendoredNotes = "../scripts/release-gates/reviewer/VENDORED.md"
)

type gerLeg struct {
	MandatoryCollectors []string `json:"mandatory_collectors"`
}

func gerLoadLeg(t *testing.T, path, leg string) gerLeg {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	var l gerLeg
	if err := json.Unmarshal(top[leg], &l); err != nil {
		t.Fatalf("parse %s leg %s: %v", path, leg, err)
	}
	return l
}

func gerContains(ss []string, want string) bool {
	for _, s := range ss {
		if s == want {
			return true
		}
	}
	return false
}

// GER-R001: the replay reads the pinned snapshot, never the live contract.
func TestReplayUsesPinnedExpectations(t *testing.T) {
	raw, err := os.ReadFile(replayScript)
	if err != nil {
		t.Fatalf("read replay script: %v", err)
	}
	s := string(raw)
	if !strings.Contains(s, "g3-expected.pinned.json") {
		t.Errorf("replay script does not reference the pinned expectations snapshot (GER-R001)")
	}
	if m := regexp.MustCompile(`EXP="\$\{here\}/g3-expected\.json"`).FindString(s); m != "" {
		t.Errorf("replay script still verifies preserved evidence against the LIVE contract (%s) — the #1165 defect class", m)
	}
}

// INV-GER-01: the pinned snapshot exists, parses, and is byte-covered by a
// VENDORED.md digest so it cannot drift silently.
func TestPinnedSnapshotIntegrity(t *testing.T) {
	raw, err := os.ReadFile(pinnedSnap)
	if err != nil {
		t.Fatalf("pinned expectations snapshot missing: %v (GER-R001)", err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatalf("pinned snapshot is not valid JSON: %v", err)
	}
	for _, leg := range []string{"postgresql:16", "mysql:8.0", "clickhouse:24.8"} {
		if _, ok := top[leg]; !ok {
			t.Errorf("pinned snapshot lacks replayed leg %q", leg)
		}
	}
	sum := sha256.Sum256(raw)
	got := hex.EncodeToString(sum[:])
	vend, err := os.ReadFile(vendoredNotes)
	if err != nil {
		t.Fatalf("read VENDORED.md: %v", err)
	}
	m := regexp.MustCompile(`g3-expected\.pinned\.json\s+sha256:([0-9a-f]{64})`).FindStringSubmatch(string(vend))
	if m == nil {
		t.Fatal("VENDORED.md carries no digest line for g3-expected.pinned.json (INV-GER-01)")
	}
	if m[1] != got {
		t.Errorf("pinned snapshot drifted: VENDORED.md sha256:%s != actual %s (INV-GER-01: replace evidence+snapshot together, never edit)", m[1], got)
	}
}

// INV-GER-02: fresh-qualification paths never read the pinned snapshot —
// it exists solely for replaying preserved evidence. The positive clause
// (snapshot must exist) keeps this red until the snapshot is vendored; the
// absence clauses then guard every live path against a future repoint.
func TestFreshPathsNeverReadPinned(t *testing.T) {
	if _, err := os.Stat(pinnedSnap); err != nil {
		t.Fatalf("pinned expectations snapshot missing: %v (GER-R001/INV-GER-02 need it to exist first)", err)
	}
	freshPaths := []string{
		"../scripts/release-gates/g3-matrix.sh",
		"../scripts/release-gates/reviewer/g3_negative_test.sh",
		"../scripts/release-gates/reviewer/g3-matrix-completeness-test.sh",
		"../scripts/release-gates/ci-infra/g3-fixture-id-binding-test.sh",
		"../scripts/release-gates/ci-infra/g3-singlestore-leg.sh",
		"../scripts/release-gates/ci-infra/g3-producer-verifier-compat.sh",
		"../.github/workflows/qualify-candidate.yml",
	}
	for _, p := range freshPaths {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Errorf("read fresh-qualification path %s: %v", p, err)
			continue
		}
		if strings.Contains(string(raw), "g3-expected.pinned.json") {
			t.Errorf("%s reads the pinned snapshot — fresh qualification must use the live contract only (INV-GER-02)", p)
		}
	}
}

// GER-R002 + the era separation itself: the live contract fully enforces
// the grown collector set (no replay-driven exemption on postgresql:16),
// while the pinned snapshot stays frozen at the preserved evidence's era.
func TestEraSeparationPG16(t *testing.T) {
	const collector = "io_timing_flags_v1" // first post-preservation addition (#825)
	live := gerLoadLeg(t, liveExpected, "postgresql:16")
	if !gerContains(live.MandatoryCollectors, collector) {
		t.Errorf("live contract postgresql:16 does not require %s — the #825 replay-driven exemption must be reverted (GER-R002)", collector)
	}
	pinned := gerLoadLeg(t, pinnedSnap, "postgresql:16")
	if gerContains(pinned.MandatoryCollectors, collector) {
		t.Errorf("pinned snapshot postgresql:16 requires %s, which postdates the preserved evidence — the snapshot is not contemporaneous (GER-R001)", collector)
	}
}
