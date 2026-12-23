package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Anti-drift guard for the unified digest-bound release contract (#497, #499,
// #899/RSR, #984). Under the corrected RSR architecture the SINGLE customer-
// facing publication path is promote-candidate.yml (consume-decision.py over the
// nine-gate qualification decision, owner-approved, DISTRIBUTES — never
// rebuilds). release-staged.yml BUILDS ONCE only (its former integrated
// qualify/promote was retired in #984 — it could publish after only G1-G6). The
// legacy tag-triggered rebuild-and-publish in release.yml is RETIRED fail-closed.
// These assertions pin the load-bearing lines so a regression fails CI instead
// of silently (a) reviving a publish bypass, (b) dropping a registry/channel,
// (c) moving `latest` onto a pre-release, or (d) rebuilding at promote. They are
// string assertions against the workflow YAML because the thing under guard IS
// the declarative config.

func readWorkflow(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot(t), ".github", "workflows", name))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(data)
}

func readReleaseWorkflow(t *testing.T) string { return readWorkflow(t, "release.yml") }
func readStagedWorkflow(t *testing.T) string  { return readWorkflow(t, "release-staged.yml") }
func readPromoteWorkflow(t *testing.T) string { return readWorkflow(t, "promote-candidate.yml") }

// release.yml's tag-triggered rebuild-and-publish path is RETIRED (RSR-R013):
// no `push: tags` trigger, and a fail-closed `retired-path` guard that every
// publication job depends on — so no tag, dispatch, or rerun can publish.
func TestRelease_TagPublishBypassRetired(t *testing.T) {
	wf := readReleaseWorkflow(t)
	if strings.Contains(wf, "tags: ['v*']") || strings.Contains(wf, "tags: [\"v*\"]") {
		t.Error("release.yml: the `push: tags: ['v*']` rebuild-and-publish trigger must be RETIRED (#899 RSR-R013)")
	}
	if !strings.Contains(wf, "retired-path:") {
		t.Error("release.yml: missing the fail-closed `retired-path` guard job (#899 RSR-R013)")
	}
	for _, needs := range []string{
		"needs: [retired-path, validate, require-qualification, require-acceptance, test, lint, security-scan, built-image-smoke]", // publish
		"needs: [retired-path, validate, test, security-scan]",                                                                     // build-binaries
	} {
		if !strings.Contains(wf, needs) {
			t.Errorf("release.yml: a publication job does not depend on retired-path (%q) — bypass not closed", needs)
		}
	}
}

// release-staged.yml is BUILD-ONLY (#984): it builds once and pushes ONLY to the
// isolated -staging artifacts; it must NOT qualify or publish.
func TestStaged_IsBuildOnly(t *testing.T) {
	wf := readStagedWorkflow(t)
	// Binaries/chart/image are built ONCE here.
	if !strings.Contains(wf, "Build Go binaries ONCE") {
		t.Error("release-staged.yml: binaries must be built ONCE in build-stage (RSR-R002)")
	}
	if !strings.Contains(wf, "oci://${CANDIDATE_REGISTRY}/elevarq/charts-candidates") {
		t.Error("release-staged.yml: the chart must be pushed to the ISOLATED charts-candidates repo (#913)")
	}
	// No qualify/promote jobs; no customer-facing publication op (#984).
	for _, forbidden := range []string{
		"\n  qualify:",
		"\n  promote:",
		"imagetools create",             // customer retag
		"docker.io/${DOCKERHUB_IMAGE}",  // Docker Hub mirror
		"MOVE_LATEST",                   // moving latest
		"authorize-publication.sh",      // the <9-gate authorizer
		"oci://ghcr.io/elevarq/charts ", // customer chart repo (trailing space excludes charts-candidates)
	} {
		if strings.Contains(wf, forbidden) {
			t.Errorf("release-staged.yml: must be BUILD-ONLY but contains %q — the integrated qualify/promote bypass was retired in #984", forbidden)
		}
	}
}

// The single publisher is promote-candidate.yml, and it targets BOTH registries
// at the same qualified digest (#497/#499).
func TestPromote_PublishesBothRegistries(t *testing.T) {
	wf := readPromoteWorkflow(t)
	for _, want := range []string{
		"IMAGE_NAME: ghcr.io/elevarq/signals",
		"DOCKERHUB_IMAGE: elevarq/signals",
		"registry: docker.io",
	} {
		if !strings.Contains(wf, want) {
			t.Errorf("promote-candidate.yml: missing %q — GHCR/Docker Hub dual publish broken (#497/#499)", want)
		}
	}
}

// Docker Hub stays a REQUIRED channel and cannot silently disappear (#499): the
// mirror is gated on the explicit publish-mode output, missing creds hard-fail,
// and the destination digest is verified.
func TestPromote_DockerHubCannotSilentlyDisappear(t *testing.T) {
	wf := readPromoteWorkflow(t)
	for _, want := range []string{
		"vars.DOCKERHUB_PUBLISH",
		"Docker Hub is a required channel but credentials are unset",
		"did not resolve to the qualified digest", // destination integrity verify (RSR-R007)
	} {
		if !strings.Contains(wf, want) {
			t.Errorf("promote-candidate.yml: missing %q — a required-but-unpublished Docker Hub target could pass silently (#499)", want)
		}
	}
	if strings.Contains(wf, "continue-on-error: true") {
		t.Error("promote-candidate.yml: `continue-on-error: true` reintroduces the fail-soft/silent-degrade path (#499)")
	}
}

// Customer-facing publication passes the single fail-closed authorization gate
// (consume-decision.py over the nine-gate decision), and promotion must NOT
// rebuild (RSR-R006): no `go build` and no SBOM generation at promote;
// distribution is by `imagetools create` of the exact qualified digest + the
// pre-built artifacts. Binaries are built ONCE in release-staged.yml build-stage.
func TestPromote_AuthorizedAndNoRebuild(t *testing.T) {
	wf := readPromoteWorkflow(t)
	if !strings.Contains(wf, "consume-decision.py") {
		t.Error("promote-candidate.yml: promotion must be gated by the nine-gate consume-decision.py (#936/#984)")
	}
	if !strings.Contains(wf, "imagetools create") {
		t.Error("promote-candidate.yml: must retag the qualified digest via `imagetools create` (no rebuild, RSR-R006)")
	}
	if strings.Contains(wf, "go build") {
		t.Error("promote-candidate.yml: must NOT `go build` — it distributes the already-qualified binaries (RSR-R006)")
	}
	if strings.Contains(wf, "sbom-action") {
		t.Error("promote-candidate.yml: must NOT generate the SBOM — it distributes the one built + qualified upstream (RSR-R002/R006)")
	}
	if !strings.Contains(readStagedWorkflow(t), "Build Go binaries ONCE") {
		t.Error("release-staged.yml: binaries must be built ONCE in build-stage before qualification (RSR-R002)")
	}
}

// `latest` tracks the newest GA only; a prerelease never moves latest/stable
// (#497 / RSR-R010), and the semver tag set buyers pin against stays intact.
func TestPromote_LatestIsGAOnlyAndSemverTags(t *testing.T) {
	wf := readPromoteWorkflow(t)
	// Prerelease (REL contains `-`) does NOT move latest/stable.
	if !strings.Contains(wf, "not moving latest") {
		t.Error("promote-candidate.yml: a prerelease must not move latest/stable (GA-only, RSR-R010)")
	}
	// The GA-only tag set (major.minor, major, latest).
	for _, want := range []string{
		"${IMAGE_NAME}:${MM}",
		"${IMAGE_NAME}:${MAJOR}",
		"${IMAGE_NAME}:latest",
	} {
		if !strings.Contains(wf, want) {
			t.Errorf("promote-candidate.yml: missing GA tag %q", want)
		}
	}
	// No UNCONDITIONAL latest (would move latest onto a prerelease).
	if strings.Contains(wf, "type=raw,value=latest") || strings.Contains(wf, "latest=true") {
		t.Error("promote-candidate.yml: found an unconditional latest tag — it would move latest onto prereleases (RSR-R010)")
	}
}

// #913: the Helm chart is built + pushed to an ISOLATED staging repo
// (charts-candidates) in release-staged.yml build-stage, and only PROMOTED to the
// customer `charts` repo in promote-candidate.yml by pushing the identical
// packaged .tgz (same bytes -> same digest, no repackage), with a digest-match
// check that refuses on mismatch.
func TestChartIsolatedUntilPromote(t *testing.T) {
	staged := readStagedWorkflow(t)
	if !strings.Contains(staged, "oci://${CANDIDATE_REGISTRY}/elevarq/charts-candidates") ||
		!strings.Contains(staged, "CANDIDATE_REGISTRY: ${{ vars.CANDIDATE_AWS_ACCOUNT_ID }}.dkr.ecr.us-east-1.amazonaws.com") ||
		!strings.Contains(staged, "uses: ./.github/actions/candidate-ecr") {
		t.Error("release-staged.yml: build-stage must push the chart to the isolated charts-candidates repo (#913)")
	}
	if strings.Contains(staged, "helm push") && strings.Contains(staged, "oci://ghcr.io/elevarq/charts ") {
		t.Error("release-staged.yml: build-stage must NOT push the chart to the customer `charts` repo (#913)")
	}
	promote := readPromoteWorkflow(t)
	if !strings.Contains(promote, "CHART_REPO: oci://ghcr.io/elevarq/charts") {
		t.Error("promote-candidate.yml: must publish the chart to the customer `charts` repo (#913)")
	}
	if !strings.Contains(promote, "refusing (no repackage)") {
		t.Error("promote-candidate.yml: must verify the promoted chart digest equals the qualified digest, refusing a repackage (#913)")
	}
}

// Nothing outside the SANCTIONED release workflows may push an image or log in to
// Docker Hub. Sanctioned: release-staged.yml (build-stage builder -> -staging
// only), promote-candidate.yml (authoritative, decision-gated production
// publisher), release.yml (retired fail-closed). promote-candidate.yml's publish
// is additionally required to be decision-gated under the production environment.
func TestRelease_NoPublishOutsideSanctionedWorkflows(t *testing.T) {
	dir := filepath.Join(repoRoot(t), ".github", "workflows")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read workflows dir: %v", err)
	}
	sawStagedDispatch := false
	sawPromoteCandidate := false
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".yml") {
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", e.Name(), err)
		}
		s := string(body)
		sanctioned := e.Name() == "release.yml" || e.Name() == "release-staged.yml" || e.Name() == "promote-candidate.yml"
		if strings.Contains(s, "push: true") && !sanctioned {
			t.Errorf("%s: has `push: true` — only the sanctioned release workflows may publish images (#497)", e.Name())
		}
		if strings.Contains(s, "registry: docker.io") && !sanctioned {
			t.Errorf("%s: logs in to docker.io — only the sanctioned release workflows may touch the Docker Hub token (#899)", e.Name())
		}
		if e.Name() == "release-staged.yml" {
			if strings.Contains(s, "workflow_dispatch:") {
				sawStagedDispatch = true
			}
			if strings.Contains(s, "pull_request:") {
				t.Error("release-staged.yml must NOT trigger on pull_request (no auto-publish)")
			}
		}
		// #936/#931/#984: promote-candidate.yml, the authoritative production
		// publisher, must be DECISION-GATED under the production environment.
		if e.Name() == "promote-candidate.yml" {
			sawPromoteCandidate = true
			if !strings.Contains(s, "environment: production") {
				t.Error("promote-candidate.yml: promotion must be gated by the `production` environment (owner approval)")
			}
			if !strings.Contains(s, "consume-decision.py") {
				t.Error("promote-candidate.yml: promotion must consume the qualification decision (consume-decision.py) — the single authoritative contract (#936)")
			}
			if strings.Contains(s, "OWNER_APPROVED") {
				t.Error("promote-candidate.yml: must NOT carry a legacy OWNER_APPROVED authorization bypass (#936 RQ-R007)")
			}
		}
	}
	if !sawStagedDispatch {
		t.Error("release-staged.yml must be workflow_dispatch-triggered (the owner-driven build entry)")
	}
	if !sawPromoteCandidate {
		t.Error("promote-candidate.yml (the decision-gated production promotion path) must exist (#936)")
	}
}
