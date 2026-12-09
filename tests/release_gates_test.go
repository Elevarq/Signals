// Copyright (c) 2026 Scantr LLC. All rights reserved.
// Elevarq is a trade name of Scantr LLC.
// This file is part of Elevarq Signals. Use is governed by the
// commercial license at LICENSE in the repository root.

package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// STDD for the release infrastructure itself (#899): positive and negative
// acceptance tests for the mandatory release gates, proving they fail closed on
// bad input (empty/malformed/unknown digest, off-lineage source, absent runner)
// and only pass on genuinely valid input.

// runGate execs a release-gate script from the repo root and returns its exit code.
func runGate(t *testing.T, env []string, script string, args ...string) int {
	t.Helper()
	root := repoRoot(t)
	cmd := exec.Command("bash", append([]string{filepath.Join(root, script)}, args...)...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), env...)
	err := cmd.Run()
	if err == nil {
		return 0
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode()
	}
	t.Fatalf("running %s: %v", script, err)
	return -1
}

// AC-RAG-01 (normal): a candidate descended from the recovery baseline passes G1 lineage.
func TestReleaseGate_LineageAcceptsDescendant(t *testing.T) {
	if code := runGate(t, nil, "scripts/release-gates/check-lineage.sh", "HEAD"); code != 0 {
		t.Errorf("lineage gate must accept HEAD (descends from db45491), got exit %d", code)
	}
}

// AC-RAG-02 (failure): a pre-baseline commit is rejected by G1 lineage.
func TestReleaseGate_LineageRejectsPreBaseline(t *testing.T) {
	// 0ab1d4a is the common ancestor — strictly before the recovery baseline.
	if code := runGate(t, nil, "scripts/release-gates/check-lineage.sh", "0ab1d4a"); code == 0 {
		t.Error("lineage gate must REJECT a pre-baseline commit, but it passed")
	}
}

// AC-RAG-03 (normal): a pinned <ref>@sha256:<64hex> digest validates.
func TestReleaseGate_DigestAcceptsPinned(t *testing.T) {
	good := "ghcr.io/elevarq/signals@sha256:" +
		"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	if code := runGate(t, nil, "scripts/release-gates/validate-digest.sh", good, "image"); code != 0 {
		t.Errorf("digest validator must accept a pinned digest, got exit %d", code)
	}
}

// AC-RAG-04 (failure): empty / tag / malformed digests are rejected (#899).
func TestReleaseGate_DigestRejectsInvalid(t *testing.T) {
	cases := map[string]string{
		"empty":       "",
		"floatingTag": "ghcr.io/elevarq/signals:latest",
		"shortHex":    "ghcr.io/elevarq/signals@sha256:deadbeef",
		"noAlgo":      "ghcr.io/elevarq/signals@deadbeef",
	}
	for name, d := range cases {
		t.Run(name, func(t *testing.T) {
			if code := runGate(t, nil, "scripts/release-gates/validate-digest.sh", d, "image"); code == 0 {
				t.Errorf("digest validator must REJECT %q (%s), but it passed", d, name)
			}
		})
	}
}

// AC-RAG-05 (failure): G4/G5 fail closed with no candidate digest / no runner.
func TestReleaseGate_InstallStorageFailClosed(t *testing.T) {
	if code := runGate(t, []string{"CANDIDATE_IMAGE_DIGEST=", "CANDIDATE_CHART_DIGEST="},
		"scripts/release-gates/g4-install.sh"); code == 0 {
		t.Error("G4 must fail closed with no candidate digest / reviewer runner")
	}
	if code := runGate(t, []string{"CANDIDATE_IMAGE_DIGEST="},
		"scripts/release-gates/g5-storage.sh"); code == 0 {
		t.Error("G5 must fail closed with no candidate digest / reviewer runner")
	}
}
