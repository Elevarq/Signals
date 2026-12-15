package tests

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TC-RQ-09 runs the actual notes renderer. The only registry boundary is
// an isolated ORAS fixture. No signing, promotion or network calls run.
func TestPromoteReleaseNotes(t *testing.T) {
	var workflow struct {
		Jobs map[string]struct {
			Steps []struct {
				Name string
				Run  string
				Env  map[string]string
			}
		}
	}
	if err := yaml.Unmarshal([]byte(readPromoteWorkflow(t)), &workflow); err != nil {
		t.Fatal(err)
	}
	var script string
	for _, step := range workflow.Jobs["promote"].Steps {
		if step.Name == "Extract release notes" {
			script = step.Run
			for key, want := range map[string]string{
				"HUB_ENABLED":   "steps.dockerhub.outputs.enabled",
				"HUB_OUTCOME":   "steps.mirror.outcome",
				"GHCR_OUTCOME":  "steps.verify_ghcr.outcome",
				"CHART_OUTCOME": "steps.publish_chart.outcome",
			} {
				if step.Env[key] != "${{ "+want+" }}" {
					t.Errorf("notes lack binding to %s", want)
				}
			}
		}
	}
	if script == "" {
		t.Fatal("missing release notes step")
	}
	const version = "2.3.4-rc.7"
	const ghcr = "ghcr.io/elevarq/signals"
	const hub = "docker.io/elevarq/signals"
	digest := "sha256:" + strings.Repeat("a", 64)
	chart := "sha256:" + strings.Repeat("b", 64)
	other := "sha256:" + strings.Repeat("c", 64)
	oras := `#!/bin/sh
set -eu
[ "$1 $2 $3" = "manifest fetch --descriptor" ]
echo "$4" >> lookups
case "$4" in
  ghcr.io/elevarq/signals:*) got=$GHCR_DIGEST ;;
  docker.io/elevarq/signals:*) got=$HUB_DIGEST ;;
  *) exit 1 ;;
esac
[ -n "$got" ] || exit 1
printf '{"digest":"%s","manifests":[{"digest":"%s"}]}\n' "$got" "${IMAGE_DIGEST##*@}"
`
	for _, tc := range []struct {
		name, mode, mirror, ghcr, chart, ghcrDigest, hubDigest string
		ok                                                     bool
	}{
		{"disabled", "false", "skipped", "success", "success", digest, "", true},
		{"enabled", "true", "success", "success", "success", digest, digest, true},
		{"required but skipped", "true", "skipped", "success", "success", digest, digest, false},
		{"failed mirror", "true", "failure", "success", "success", digest, digest, false},
		{"unknown mode", "", "skipped", "success", "success", digest, "", false},
		{"failed ghcr", "false", "skipped", "failure", "success", digest, "", false},
		{"failed chart", "false", "skipped", "success", "failure", digest, "", false},
		{"wrong index", "true", "success", "success", "success", digest, other, false},
		{"wrong ghcr", "false", "skipped", "success", "success", other, "", false},
		{"lookup failure", "true", "success", "success", "success", digest, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, data := range map[string]string{
				"oras":                   oras,
				"CHANGELOG.md":           "## [" + version + "]\nWrong section\n",
				"candidate-CHANGELOG.md": "## [" + version + "]\nRelease content\n## [earlier]\nWrong section\n",
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0700); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.Command("bash", "-c", script)
			cmd.Dir = dir
			cmd.Env = []string{"PATH=" + dir + ":" + os.Getenv("PATH"),
				"IMAGE_NAME=" + ghcr, "DOCKERHUB_IMAGE=elevarq/signals", "REL=" + version,
				"IMAGE_DIGEST=" + ghcr + "@" + digest, "CHART_DIGEST=" + chart,
				"GHCR_OUTCOME=" + tc.ghcr, "HUB_OUTCOME=" + tc.mirror, "HUB_ENABLED=" + tc.mode, "CHART_OUTCOME=" + tc.chart,
				"GHCR_DIGEST=" + tc.ghcrDigest, "HUB_DIGEST=" + tc.hubDigest}
			output, err := cmd.CombinedOutput()
			body, readErr := os.ReadFile(filepath.Join(dir, "release-notes.md"))
			if !tc.ok {
				if err == nil || !os.IsNotExist(readErr) {
					t.Fatalf("unverified channel accepted or notes emitted: %v %s %s", err, output, body)
				}
				return
			}
			if err != nil || readErr != nil {
				t.Fatalf("render: %v %v %s", err, readErr, output)
			}
			notes := string(body)
			queries := ghcr + ":" + version + "\n"
			if !strings.Contains(notes, "Release content") || strings.Contains(notes, "Wrong section") || !strings.Contains(notes, ghcr+":"+version+"@"+digest) || !strings.Contains(notes, chart) {
				t.Fatalf("missing exact release metadata: %s", notes)
			}
			if tc.mode == "true" {
				queries += hub + ":" + version + "\n"
				if !strings.Contains(notes, hub+":"+version+"@"+digest) {
					t.Fatalf("missing mirror reference: %s", notes)
				}
			} else if strings.Contains(notes, "Docker Hub") || strings.Contains(notes, "docker.io/") {
				t.Fatalf("unpublished channel advertised: %s", notes)
			}
			if got, err := os.ReadFile(filepath.Join(dir, "lookups")); err != nil || string(got) != queries {
				t.Fatalf("registry lookups %s, want %s (%v)", got, queries, err)
			}
		})
	}
}

func TestQualifyVersionDescription(t *testing.T) {
	wf := readWorkflow(t, "qualify-candidate.yml")
	if !strings.Contains(wf, "no leading v") || strings.Contains(wf, "e.g. v2.") {
		t.Fatal("qualification must request an unprefixed build artifact version")
	}
}

// TC-RQ-11. The harness checkout can advance after the build. Exercise
// the production check with a local Git shim, without creating any tags.
func TestPromoteReleaseSource(t *testing.T) {
	var workflow struct {
		Jobs map[string]struct {
			Steps []struct {
				ID   string
				Run  string
				Uses string
				With map[string]string
				Env  map[string]string
			}
		}
	}
	if err := yaml.Unmarshal([]byte(readPromoteWorkflow(t)), &workflow); err != nil {
		t.Fatal(err)
	}
	var script string
	const source = "${{ steps.refs.outputs.src_sha }}"
	release := false
	for _, step := range workflow.Jobs["promote"].Steps {
		if strings.Contains(step.Run, "imagetools create") && script == "" {
			t.Fatal("release source has not been verified before tag promotion")
		}
		if step.ID == "release_source" {
			script = step.Run
			if step.Env["SRC_SHA"] != source || step.Env["IMAGE_VERSION"] != "${{ steps.relctl.outputs.identity }}" {
				t.Fatal("source verification is missing the approved SHA or image identity")
			}
		}
		if strings.HasPrefix(step.Uses, "softprops/action-gh-release@") {
			release = true
			if step.With["target_commitish"] != source {
				t.Error("GitHub release tag is not bound to the candidate source SHA")
			}
		}
	}
	if script == "" || !release {
		t.Fatal("missing source check or release step")
	}
	const version = "2.3.4-rc.7"
	src, other := strings.Repeat("a", 40), strings.Repeat("b", 40)
	git := `#!/bin/sh
set -eu
ref=refs/tags/v$REL
case "$1" in
  ls-remote)
    [ "$2" = origin ] && [ "$3" = "$ref" ] && [ "$4" = "$ref^{}" ] || exit 3
    case "$CASE" in
      "lookup failure") exit 1 ;;
      "missing tag") ;;
      "wrong tag") printf '%s\t%s\n' "$OTHER" "$ref" ;;
      "annotated") printf '%s\t%s\n%s\t%s^{}\n' "$OTHER" "$ref" "$SRC_SHA" "$ref" ;;
      "wrong annotated") printf '%s\t%s\n%s\t%s^{}\n' "$SRC_SHA" "$ref" "$OTHER" "$ref" ;;
      *) printf '%s\t%s\n' "$SRC_SHA" "$ref" ;;
    esac ;;
  fetch) [ "$*" = "fetch --no-tags --depth=1 origin $SRC_SHA" ] ;;
  show) [ "$2" = "$SRC_SHA:CHANGELOG.md" ] && [ "$CASE" != "no changelog" ] || exit 1
    echo "qualified notes" ;;
  *) exit 1 ;;
esac
`
	for _, tc := range []struct {
		name string
		ok   bool
	}{
		{"missing tag", true}, {"matching", true}, {"annotated", true}, {"wrong tag", false}, {"wrong annotated", false},
		{"lookup failure", false}, {"no changelog", false}, {"bad inventory", false}, {"other source", false}, {"other version", false}, {"wrong image version", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			build, rel, imageVersion := src, version, version
			switch tc.name {
			case "other source":
				build = other
			case "other version":
				rel = "9.9.9"
			case "wrong image version":
				imageVersion = "9.9.9"
			}
			inv := fmt.Sprintf(`{"source_sha":%q,"release_version":%q}`, build, rel)
			decision := fmt.Sprintf(`{"candidate":{"build_source_sha":%q},"artifact_inventory_sha256":"%x"}`, src, sha256.Sum256([]byte(inv)))
			if tc.name == "bad inventory" {
				inv += " "
			}
			for name, data := range map[string]string{
				"git": git, "decision/qualification-decision.json": decision, "dist/inventory.json": inv, "CHANGELOG.md": "harness notes",
			} {
				file := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(data), 0700); err != nil {
					t.Fatal(err)
				}
			}
			cmd := exec.Command("bash", "-c", script)
			cmd.Dir = dir
			cmd.Env = []string{"PATH=" + dir + ":" + os.Getenv("PATH"), "REL=" + version, "IMAGE_VERSION=" + imageVersion, "SRC_SHA=" + src, "OTHER=" + other, "CASE=" + tc.name}
			out, err := cmd.CombinedOutput()
			if (err == nil) != tc.ok {
				t.Fatalf("err=%v output=%s", err, out)
			}
			if tc.ok {
				body, err := os.ReadFile(filepath.Join(dir, "candidate-CHANGELOG.md"))
				if err != nil || string(body) != "qualified notes\n" {
					t.Fatalf("notes=%q err=%v", body, err)
				}
			}
		})
	}
}
