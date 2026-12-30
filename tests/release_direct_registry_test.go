package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TC-RQ-13 executes the actual promotion and CodeBuild copy commands.
// No registry, Docker engine, signing service or AWS session is used.
func TestPromoteDirectRegistry(t *testing.T) {
	var workflow struct {
		Jobs map[string]struct {
			Environment string
			Steps       []struct {
				ID, Run, Uses, If string
				With              map[string]string
			}
		}
	}
	rawWorkflow := readPromoteWorkflow(t)
	if strings.Contains(rawWorkflow, "ELEVARQ_REGISTRY_PULL_") {
		t.Error("anonymous Signals verification must not depend on customer credentials")
	}
	if err := yaml.Unmarshal([]byte(rawWorkflow), &workflow); err != nil {
		t.Fatal(err)
	}
	job := workflow.Jobs["promote"]
	if job.Environment != "production" {
		t.Fatal("direct download requires production approval")
	}
	// Until offline release signing is independently qualified, even an
	// approved production job must stop before credentials or publication.
	if len(job.Steps) < 2 || !strings.HasPrefix(job.Steps[0].Uses, "actions/checkout@") {
		t.Fatal("unexpected production entry point")
	}
	block := job.Steps[1]
	if block.If != "" || !strings.Contains(block.Run, "offline release-signing") ||
		exec.Command("bash", "-e", "-c", block.Run).Run() == nil {
		t.Fatal("production is open without qualified offline release signing")
	}
	var binding, dispatch, verify string
	var approved, source, role bool
	for _, step := range job.Steps {
		switch {
		case strings.Contains(step.Run, "consume-decision.py"):
			approved = true
		case step.ID == "release_source":
			source = approved
		case step.ID == "direct_binding":
			binding = step.Run
		case step.With["registry"] == "registry.elevarq.com":
			t.Error("the free Signals registry must be verified without login")
		case step.ID == "direct_auth":
			role = source && strings.HasPrefix(step.Uses, "aws-actions/configure-aws-credentials@") &&
				step.With["role-to-assume"] == "${{ secrets.ELEVARQ_REGISTRY_COPY_ROLE_ARN }}" &&
				step.With["output-env-credentials"] == "false"
		case step.ID == "direct_copy":
			if !role || step.If != "" || strings.Contains(step.Run, "${{") {
				t.Fatal("missing protected copy prerequisites, conditional copy or shell interpolation")
			}
			dispatch = step.Run
		case step.ID == "verify_direct":
			if dispatch == "" || step.If != "" {
				t.Fatal("unconditional verification must follow the copy")
			}
			verify = step.Run
		case strings.Contains(step.Run, "imagetools create") || strings.HasPrefix(step.Uses, "softprops/action-gh-release@"):
			if verify == "" {
				t.Fatal("missing direct channel verification before public promotion")
			}
		}
	}
	if binding == "" || verify == "" {
		t.Fatal("missing binding or customer-download check")
	}
	const spec = "scripts/release-gates/qualification/registry-copy.yml"
	var project struct {
		Phases map[string]struct{ Commands []string }
	}
	raw, err := os.ReadFile("../" + spec)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(raw, &project); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(dispatch, "--buildspec-override file://"+spec) {
		t.Fatal("copy uses another buildspec")
	}
	pre := project.Phases["pre_build"].Commands
	if len(pre) < 2 {
		t.Fatal("missing project preflight")
	}
	for _, setting := range []string{"", "REGISTRY_BUCKET=", "REGISTRY_PREFIX=/../other", "AWS_REGION=unknown", "AWS_REGION=us-west-2", "GHCR_PULL_USER=", "GHCR_PULL_TOKEN=", "GHCR_PULL_USER=fixture-user", "GHCR_PULL_TOKEN=fixture-token"} {
		cmd := exec.Command("bash", "-ec", pre[0])
		cmd.Env = []string{"PATH=/nonexistent", "SIGNALS_DIGEST=sha256:" + strings.Repeat("a", 64), "SIGNALS_VERSION=1.2.3-beta.1",
			"AWS_REGION=us-east-1", "REGISTRY_BUCKET=test-storage", "REGISTRY_PREFIX=/fixture"}
		if setting != "" {
			cmd.Env = append(cmd.Env, setting)
		}
		out, err := cmd.CombinedOutput()
		if (err == nil) != (setting == "") || strings.Contains(string(out), "fixture-token") {
			t.Fatal("project preflight accepted invalid settings or disclosed a credential", setting)
		}
	}
	copyScript := strings.Join(project.Phases["build"].Commands, "\n")
	if !strings.Contains(copyScript, "aws ecr get-login-password --region us-east-1") ||
		!strings.Contains(copyScript, "src=${CANDIDATE_REGISTRY}/elevarq/signals-candidates") ||
		strings.Contains(copyScript, "GHCR_PULL_TOKEN") {
		t.Fatal("copy requires a private ECR source and role-based login")
	}
	if !strings.Contains(copyScript, "crane copy --no-clobber") {
		t.Fatal("missing immutable index copy")
	}
	for _, invalid := range []string{"COPY_PROJECT=no;exit 0", "COPY_ROLE=", "COPY_REGION=unscoped", "GITHUB_REF=refs/heads/unreviewed"} {
		cmd := exec.Command("bash", "-ec", binding)
		cmd.Env = []string{"GITHUB_REPOSITORY=Elevarq/Signals", "GITHUB_REF=refs/heads/main", "COPY_ROLE=arn:aws:iam::123456789012:role/fixture", "COPY_PROJECT=fixture-copy", "COPY_REGION=xx-test-1", invalid}
		if err := cmd.Run(); err == nil {
			t.Fatal("invalid production binding accepted", invalid)
		}
	}
	const commands = `
aws() {
  echo "$*" >> calls
  case "$1 $2" in
    "sts get-caller-identity") echo 123456789012 ;;
    "ecr get-login-password") echo fixture-token ;;
    "codebuild start-build") echo fixture-copy:dead-beef ;;
    "codebuild batch-get-builds") test "$4" = fixture-copy:dead-beef; echo "$STATUS" ;;
    *) exit 42 ;;
  esac
}
docker() {
  [ "$*" = "login -u AWS --password-stdin 123456789012.dkr.ecr.us-east-1.amazonaws.com" ] &&
    grep -qx fixture-token
}
anonymous() {
  test "$HOME" != "$PWD/publisher" &&
    test "$DOCKER_CONFIG" = "$HOME/.docker" &&
    test "$(cat "$DOCKER_CONFIG/config.json")" = '{"auths":{}}' &&
    test -z "${REGISTRY_AUTH_FILE:-}${DOCKER_AUTH_CONFIG:-}${XDG_RUNTIME_DIR:-}${XDG_CONFIG_HOME:-}"
}
oras() {
  if [ "$1 $2" != "cp --recursive" ]; then anonymous || exit 43; fi
  echo "oras $*" >> calls
  case "$1" in
    resolve) echo "$RESOLVED" ;;
    cp) [ "$CASE" != download ] ;;
    manifest)
      if [ "$CASE" = platform ]; then
        echo '{"manifests":[{"platform":{"os":"linux","architecture":"amd64"}}]}'
      else
        echo '{"manifests":[{"platform":{"os":"linux","architecture":"arm64"}},{"platform":{"os":"linux","architecture":"amd64"}},{"platform":{"os":"unknown","architecture":"unknown"}}]}'
      fi ;;
    *) exit 42 ;;
  esac
}
cosign() {
  anonymous || exit 43
  echo "cosign $*" >> calls
  test "$1" = verify && [ "$CASE" != signature ]
}
crane() {
  echo "crane $*" >> calls
  case "$1" in
    ls) echo "sha256-${SIGNALS_DIGEST#sha256:}.sig" ;;
    digest)
      case "$2" in
        *.dkr.ecr.us-east-1.amazonaws.com/*|ghcr.io/*) echo "$OTHER" ;;
        *.sig) test -f sig || return 1; echo "$OTHER" ;;
        *) if [ "$CASE" = occupied ]; then echo "$OTHER"; else test -f version || return 1; echo "$SIGNALS_DIGEST"; fi ;;
      esac ;;
    copy)
      case "$4" in
        *.sig) [ "$CASE" != sigcopy ] || return 1; touch sig ;;
        *) touch version ;;
      esac ;;
    *) exit 42 ;;
  esac
}
`
	digest := "sha256:" + strings.Repeat("a", 64)
	other := "sha256:" + strings.Repeat("b", 64)
	const host = "123456789012.dkr.ecr.us-east-1.amazonaws.com"
	const src = host + "/elevarq/signals-candidates"
	const dst = "localhost:5000/elevarq/signals"
	const customer = "registry.elevarq.com/elevarq/signals"
	const rel = "2.3.4-beta.1"
	for _, scenario := range []string{"success", "rejected", "mismatch", "unsafe", "version", "build", "occupied", "sigcopy", "index", "platform", "download", "signature", "structure"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			input, resolved, version, status, verdict := digest, digest, rel, "SUCCEEDED", "qualified"
			switch scenario {
			case "rejected":
				verdict = "rejected"
			case "mismatch":
				input = other
			case "unsafe":
				version = "1.2.3;exit 0"
			case "version":
				version = "9.8.7"
			case "build":
				status = "FAILED"
			case "index":
				resolved = other
			}
			built := rel
			if scenario == "unsafe" {
				built = version // matching inventory still cannot inject build arguments
			}
			for path, content := range map[string]string{
				"decision/qualification-decision.json": `{"decision":"` + verdict + `","all_mandatory_satisfied":true,"candidate":{"image_digest":"` + digest + `"}}`,
				"dist/inventory.json":                  `{"release_version":"` + built + `"}`,
			} {
				if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(path)), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, path), []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			verifier := `#!/bin/bash
set -eu
test "$DOCKER_CONFIG" = "$HOME/.docker"
test "$*" = "registry.elevarq.com/elevarq/signals@$SIGNALS_DIGEST $REL $SRC_SHA $REL"
echo "structure $*" >> calls
test "$CASE" != structure
`
			if err := os.WriteFile(filepath.Join(dir, "oci-guard"), []byte(verifier), 0700); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("bash", "-ec", commands+"\n"+binding+"\n"+dispatch+"\n"+copyScript+"\n"+verify)
			cmd.Dir = dir
			cmd.Env = []string{"RUNNER_TEMP=" + dir, "SRC_SHA=" + strings.Repeat("c", 40), "HOME=" + dir + "/publisher", "DOCKER_CONFIG=" + dir + "/publisher/.docker",
				"REGISTRY_AUTH_FILE=publisher", "DOCKER_AUTH_CONFIG=publisher", "XDG_RUNTIME_DIR=publisher", "XDG_CONFIG_HOME=publisher",
				"PATH=/usr/bin:/bin", "CASE=" + scenario, "GITHUB_REPOSITORY=Elevarq/Signals", "GITHUB_REF=refs/heads/main", "COPY_ROLE=arn:aws:iam::123456789012:role/fixture",
				"COPY_PROJECT=fixture-copy", "COPY_REGION=xx-test-1", "AWS_REGION=xx-test-1", "AWS_ACCESS_KEY_ID=fixture", "AWS_SECRET_ACCESS_KEY=fixture", "AWS_SESSION_TOKEN=fixture",
				"CANDIDATE_REGISTRY=" + host, "IMAGE_DIGEST=" + src + "@" + input, "REL=" + version, "SIGNALS_DIGEST=" + digest, "SIGNALS_VERSION=" + rel, "OTHER=" + other, "RESOLVED=" + resolved, "STATUS=" + status}
			output, err := cmd.CombinedOutput()
			if (err == nil) != (scenario == "success") {
				t.Fatalf("err=%v output=%s", err, output)
			}
			b, _ := os.ReadFile(filepath.Join(dir, "calls"))
			calls := string(b)
			switch scenario {
			case "rejected", "mismatch", "version", "unsafe":
				if calls != "" {
					t.Fatalf("unapproved input reached a service: %s", calls)
				}
			case "build":
				if strings.Contains(calls, "oras cp") {
					t.Fatal("continued after failed project")
				}
			case "occupied", "sigcopy":
				if strings.Contains(calls, "crane copy --no-clobber "+src+"@"+digest+" "+dst+":"+rel) {
					t.Fatal("overwrote a tag or ignored signature copy failure")
				}
			case "success":
				for _, want := range []string{
					"structure " + customer + "@" + digest, "codebuild start-build --project-name fixture-copy", "name=SIGNALS_DIGEST,value=" + digest, "name=SIGNALS_VERSION,value=" + rel,
					"oras cp --recursive --to-plain-http " + src + "@" + digest + " " + dst,
					"crane copy --no-clobber " + src + "@" + other + " " + dst + ":sha256-" + strings.Repeat("a", 64) + ".sig",
					"crane copy --no-clobber " + src + "@" + digest + " " + dst + ":" + rel,
					"oras resolve " + customer + ":" + rel,
					"oras cp --to-oci-layout " + customer + "@" + digest,
					"cosign verify --certificate-identity https://github.com/Elevarq/Signals/.github/workflows/release-staged.yml@refs/heads/main ", "--certificate-oidc-issuer https://token.actions.githubusercontent.com " + customer + "@" + digest,
				} {
					if !strings.Contains(calls, want) {
						t.Errorf("missing %q in %s", want, calls)
					}
				}
			}
		})
	}
}
