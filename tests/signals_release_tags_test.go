package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Anti-drift guard for the unified digest-bound release contract (#497, #499,
// #899/RSR). Under the approved RSR architecture the SINGLE customer-facing
// publication path is release-staged.yml (build once -> qualify the exact
// inventory -> owner-approved promote that DISTRIBUTES, never rebuilds). The
// legacy tag-triggered rebuild-and-publish in release.yml is RETIRED. These
// assertions pin the load-bearing lines so a regression fails CI instead of
// silently (a) reviving release.yml's tag-publish bypass, (b) dropping a
// registry/channel, (c) moving `latest` onto a pre-release, or (d) rebuilding at
// promote. They are string assertions against the workflow YAML because the
// thing under guard IS the declarative config.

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
	// Every publication job must depend on the retired-path guard.
	for _, needs := range []string{
		"needs: [retired-path, validate, require-qualification, require-acceptance, test, lint, security-scan, built-image-smoke]", // publish
		"needs: [retired-path, validate, test, security-scan]",                                                                     // build-binaries
	} {
		if !strings.Contains(wf, needs) {
			t.Errorf("release.yml: a publication job does not depend on retired-path (%q) — bypass not closed", needs)
		}
	}
}

// The single publisher is release-staged.yml, and it targets BOTH registries at
// the same qualified digest (#497/#499 contract, now owned by the staged path).
func TestStaged_PublishesBothRegistries(t *testing.T) {
	wf := readStagedWorkflow(t)
	for _, want := range []string{
		"IMAGE_NAME: ghcr.io/elevarq/signals",
		"DOCKERHUB_IMAGE: elevarq/signals",
		"registry: docker.io",
	} {
		if !strings.Contains(wf, want) {
			t.Errorf("release-staged.yml: missing %q — GHCR/Docker Hub dual publish broken (#497/#499)", want)
		}
	}
}

// Docker Hub stays a REQUIRED target and cannot silently disappear (#499): the
// mirror is gated on the explicit publish-mode output, missing creds hard-fail,
// and the destination digest is verified.
func TestStaged_DockerHubCannotSilentlyDisappear(t *testing.T) {
	wf := readStagedWorkflow(t)
	for _, want := range []string{
		"vars.DOCKERHUB_PUBLISH",
		"Docker Hub is a required release target but credentials are unset",
		"did not resolve to the qualified digest", // destination integrity verify (RSR-R007)
	} {
		if !strings.Contains(wf, want) {
			t.Errorf("release-staged.yml: missing %q — a required-but-unpublished Docker Hub target could pass silently (#499)", want)
		}
	}
	if strings.Contains(wf, "continue-on-error: true") {
		t.Error("release-staged.yml: `continue-on-error: true` reintroduces the fail-soft/silent-degrade path (#499)")
	}
}

// Every customer-facing publication must pass the single fail-closed
// authorization gate, and promotion must NOT rebuild (RSR-R006): no `go build`
// and no SBOM generation at promote; distribution is by `imagetools create` of
// the exact qualified digest + the pre-built artifacts.
func TestStaged_AuthorizedAndNoRebuild(t *testing.T) {
	wf := readStagedWorkflow(t)
	if !strings.Contains(wf, "authorize-publication.sh") {
		t.Error("release-staged.yml: promote does not invoke authorize-publication.sh — publication is not gated (#899)")
	}
	if !strings.Contains(wf, "imagetools create") {
		t.Error("release-staged.yml: promote must retag the qualified digest via `imagetools create` (no rebuild, RSR-R006)")
	}
	// Artifacts are built ONCE in build-stage; promote distributes them.
	if !strings.Contains(wf, "Build Go binaries ONCE") {
		t.Error("release-staged.yml: binaries must be built ONCE in build-stage before qualification (RSR-R002)")
	}
	// Guard against promote rebuilding: the promote job must download the
	// pre-built artifacts, not go build them.
	promote := wf[strings.Index(wf, "promote:"):]
	if strings.Contains(promote, "go build") {
		t.Error("release-staged.yml: promote must NOT `go build` — it distributes the already-qualified binaries (RSR-R006)")
	}
	if strings.Contains(promote, "sbom-action") {
		t.Error("release-staged.yml: promote must NOT generate the SBOM — it distributes the one built + qualified in build-stage (RSR-R002/R006)")
	}
}

// `latest` tracks the newest GA only; a prerelease never moves latest/stable
// (#497 / RSR-R010), and the semver tag set buyers pin against stays intact.
func TestStaged_LatestIsGAOnlyAndSemverTags(t *testing.T) {
	wf := readStagedWorkflow(t)
	if !strings.Contains(wf, "MOVE_LATEST=false") {
		t.Error("release-staged.yml: a prerelease must set MOVE_LATEST=false (latest is GA-only, RSR-R010)")
	}
	// The GA-only tag set (major.minor, major, latest) is created only under the
	// move_latest guard.
	for _, want := range []string{
		"${IMAGE_NAME}:${MM}",
		"${IMAGE_NAME}:${MAJOR}",
		"${IMAGE_NAME}:latest",
	} {
		if !strings.Contains(wf, want) {
			t.Errorf("release-staged.yml: missing GA tag %q", want)
		}
	}
	// No UNCONDITIONAL latest.
	if strings.Contains(wf, "type=raw,value=latest") || strings.Contains(wf, "latest=true") {
		t.Error("release-staged.yml: found an unconditional latest tag — it would move latest onto prereleases (RSR-R010)")
	}
	// Prerelease flagged on the GitHub release from the channel.
	if !strings.Contains(wf, "prerelease: ${{ steps.authz.outputs.channel != 'ga' }}") {
		t.Error("release-staged.yml: pre-release flag not derived from the channel")
	}
}

// #913: the Helm chart must be built + pushed to an ISOLATED staging repo
// (charts-staging) before qualification, and only PROMOTED to the customer
// `charts` repo in the owner-gated promote job by pushing the identical packaged
// .tgz (same bytes -> same digest, no repackage), with a digest-match check.
func TestStaged_ChartIsolatedUntilPromote(t *testing.T) {
	wf := readStagedWorkflow(t)
	bsEnd := strings.Index(wf, "qualify:")
	if bsEnd < 0 {
		t.Fatal("release-staged.yml: no qualify job")
	}
	buildStage := wf[:bsEnd]
	// build-stage must push the chart to the ISOLATED staging repo, never the
	// customer-facing charts repo.
	if !strings.Contains(buildStage, "oci://ghcr.io/elevarq/charts-staging") {
		t.Error("release-staged.yml: build-stage must push the chart to the isolated charts-staging repo (#913)")
	}
	if strings.Contains(buildStage, "helm push") && strings.Contains(buildStage, "oci://ghcr.io/elevarq/charts ") {
		t.Error("release-staged.yml: build-stage must NOT push the chart to the customer `charts` repo before qualification (#913)")
	}
	// promote must publish the chart to the customer repo and verify its digest
	// equals the qualified one (no repackage/substitution).
	promote := wf[strings.Index(wf, "promote:"):]
	if !strings.Contains(promote, "oci://ghcr.io/elevarq/charts ") {
		t.Error("release-staged.yml: promote must publish the chart to the customer `charts` repo (#913)")
	}
	if !strings.Contains(promote, "QUALIFIED_CHART_DIGEST") || !strings.Contains(promote, "!= \"${QUALIFIED_CHART_DIGEST}\"") {
		t.Error("release-staged.yml: promote must verify the promoted chart digest equals the qualified digest (#913)")
	}
}

// Nothing outside the SANCTIONED release workflows may push an image or log in to
// Docker Hub — PR/branch/dev builds must never publish or touch the token. The
// sanctioned publishers are: release-staged.yml (build-stage builder) and
// promote-candidate.yml (the #936/#931 authoritative, decision-gated production
// promotion path); release.yml is retired. promote-candidate.yml's Docker Hub
// access is additionally required to be decision-gated (consume-decision.py under
// the production environment), asserted below.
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
			if !strings.Contains(s, "environment: production") {
				t.Error("release-staged.yml: promote must be gated by the `production` environment (owner approval, RSR-R011)")
			}
		}
		// #936/#931: promote-candidate.yml, the authoritative production publisher,
		// must be DECISION-GATED — it consumes the qualification decision under the
		// production environment. A sanctioned publisher that touches the token
		// without the decision gate would reintroduce a bypass.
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
		t.Error("release-staged.yml must be workflow_dispatch-triggered (the single owner-driven publish entry)")
	}
	if !sawPromoteCandidate {
		t.Error("promote-candidate.yml (the decision-gated production promotion path) must exist (#936)")
	}
}
