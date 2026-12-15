package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestSingleAuthoritativePublicationPath is the release-control negative guard
// (#984). It proves that customer-facing publication is reachable through
// exactly ONE authoritative, nine-gated path and that no other entry point can
// publish — in particular that the former release-staged.yml integrated
// qualify(G1-G6)->promote path is gone and cannot be reintroduced silently.
//
// Customer publication = retagging the image to a customer tag, pushing to
// Docker Hub, moving `latest`, or pushing the chart to the customer (non-
// staging) chart repo. The ONLY workflow allowed to do that is
// promote-candidate.yml, which gates on consume-decision.py over the
// qualify-candidate.yml nine-gate decision (requires qualified +
// all_mandatory_satisfied). release.yml may contain legacy publish steps ONLY
// if every publish job is fail-closed behind its `retired-path` guard. Any
// other workflow performing a publish op fails this test.
//
// The behavioural half — that consume-decision.py REFUSES an incomplete /
// not-qualified decision (e.g. only G1-G6) — is the mandatory
// promote-authz-negatives-selftest. Together they demonstrate the legacy path
// cannot publish after only G1-G6.
func TestSingleAuthoritativePublicationPath(t *testing.T) {
	dir := "../.github/workflows"
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read workflows dir: %v", err)
	}

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yml") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", e.Name(), err)
		}
		if !hasCustomerPublishOp(execLines(string(raw))) {
			continue
		}
		switch e.Name() {
		case "promote-candidate.yml":
			if !strings.Contains(string(raw), "consume-decision.py") {
				t.Errorf("promote-candidate.yml publishes but does not gate on consume-decision.py (the nine-gate decision) (#984)")
			}
		case "release.yml":
			assertReleaseYmlRetired(t, raw)
		default:
			t.Errorf("%s performs a customer-facing publication op but is not the authoritative nine-gated path — a release-control bypass (#984)", e.Name())
		}
	}

	// release-staged.yml must be BUILD-ONLY: exactly the build-stage job, no
	// qualify/promote, and no customer publication op at all.
	rs, err := os.ReadFile(filepath.Join(dir, "release-staged.yml"))
	if err != nil {
		t.Fatalf("read release-staged.yml: %v", err)
	}
	var rsWf struct {
		Jobs map[string]yaml.Node `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(rs, &rsWf); err != nil {
		t.Fatalf("parse release-staged.yml: %v", err)
	}
	for job := range rsWf.Jobs {
		if job != "build-stage" {
			t.Errorf("release-staged.yml has an unexpected job %q — it must be BUILD-ONLY (the qualify/promote jobs were retired in #984)", job)
		}
	}
	if _, ok := rsWf.Jobs["build-stage"]; !ok {
		t.Error("release-staged.yml lost its build-stage job — the independently-accepted build-once functionality must be preserved (#984)")
	}
	if hasCustomerPublishOp(execLines(string(rs))) {
		t.Error("release-staged.yml performs a customer-facing publication op — it must only build + push to the isolated -staging artifacts (#984)")
	}

	// authorize-publication.sh (digest+owner only; NOT the nine-gate decision)
	// must not be invoked by any workflow run step — the nine-gate consumer is
	// consume-decision.py.
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yml") {
			continue
		}
		raw, _ := os.ReadFile(filepath.Join(dir, e.Name()))
		for _, ln := range execLines(string(raw)) {
			if strings.Contains(ln, "authorize-publication.sh") {
				t.Errorf("%s invokes authorize-publication.sh (does not enforce the nine-gate decision) in a run step — publication must go through consume-decision.py (#984)", e.Name())
			}
		}
	}
}

// execLines returns the non-comment, non-blank lines (comments legitimately
// mention retired ops to explain them; only executable YAML is inspected).
func execLines(s string) []string {
	var out []string
	for _, ln := range strings.Split(s, "\n") {
		t := strings.TrimSpace(ln)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		out = append(out, ln)
	}
	return out
}

// hasCustomerPublishOp reports whether the executable lines contain a
// customer-facing publication operation (excludes the isolated -staging repos).
func hasCustomerPublishOp(lines []string) bool {
	for _, ln := range lines {
		if strings.Contains(ln, "imagetools create") {
			return true // image retag to a customer tag
		}
		if strings.Contains(ln, "docker.io/${DOCKERHUB_IMAGE}") {
			return true // Docker Hub mirror
		}
		if (strings.Contains(ln, "codebuild start-build") && strings.Contains(ln, "COPY_PROJECT")) || strings.Contains(ln, "qualification/registry-copy.yml") {
			return true // direct-download registry promotion (#1004)
		}
		if strings.Contains(ln, "MOVE_LATEST") {
			return true // moving the latest/stable pointer
		}
		if strings.Contains(ln, "helm push") &&
			strings.Contains(ln, "ghcr.io/elevarq/charts") &&
			!strings.Contains(ln, "charts-staging") {
			return true // chart push to the customer (non-staging) repo
		}
	}
	return false
}

// assertReleaseYmlRetired proves release.yml cannot publish: it has a
// retired-path guard that fails closed, and every publish job depends on it
// (directly or transitively) so no dispatch/rerun can publish.
func assertReleaseYmlRetired(t *testing.T, raw []byte) {
	t.Helper()
	type job struct {
		Needs flexStrings `yaml:"needs"`
	}
	var wf struct {
		Jobs map[string]job `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(raw, &wf); err != nil {
		t.Fatalf("parse release.yml: %v", err)
	}
	if _, ok := wf.Jobs["retired-path"]; !ok {
		t.Fatal("release.yml publishes but has no retired-path guard (#984/RSR-R013)")
	}
	if !strings.Contains(string(raw), "exit 1") {
		t.Error("release.yml retired-path does not fail closed (no `exit 1`)")
	}
	needs := func(j string) map[string]bool {
		m := map[string]bool{}
		for _, n := range wf.Jobs[j].Needs {
			m[n] = true
		}
		return m
	}
	// publish + build-binaries depend on retired-path directly; publish-chart
	// and release depend (transitively) through publish.
	if !needs("publish")["retired-path"] {
		t.Error("release.yml `publish` does not depend on retired-path — it could publish (#984)")
	}
	if _, ok := wf.Jobs["build-binaries"]; ok && !needs("build-binaries")["retired-path"] {
		t.Error("release.yml `build-binaries` does not depend on retired-path (#984)")
	}
	if _, ok := wf.Jobs["publish-chart"]; ok && !needs("publish-chart")["publish"] {
		t.Error("release.yml `publish-chart` is not gated transitively via publish->retired-path (#984)")
	}
}
