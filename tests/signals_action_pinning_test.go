package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const pinScript = "scripts/release-gates/verify-action-pins.sh"
const fixtureSHA = "abcdef0123456789abcdef0123456789abcdef01"

// Exercise the shipped script without GitHub or a real token. The stand-in
// records only API endpoints. Redirect any other gh operation to a failure.
func runPinGuard(t *testing.T, dir, reply string, wantOK bool) []string {
	t.Helper()
	bin := t.TempDir()
	const stub = `#!/bin/bash
set -eu
test "$1" = api
test "$3 $4 $5 $6" = "--hostname github.com --jq .sha"
echo "$2" >> "$CALLS"
case "$REPLY" in
  ok) echo "${2##*/}" ;;
  missing) echo "not found" >&2; exit 1 ;;
  auth) echo "$GH_TOKEN" >&2; exit 4 ;;
  empty) exit 0 ;;
  wrong) echo "1111111111111111111111111111111111111111" ;;
  unexpected) echo "$GH_TOKEN" ;;
  *) exit 99 ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(bin, "calls")
	cmd := exec.CommandContext(t.Context(), "bash", pinScript, dir)
	cmd.Dir = repoRoot(t)
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "CALLS="+log, "REPLY="+reply, "GH_TOKEN=fixture-private-canary", "GOPROXY=off")
	out, err := cmd.CombinedOutput()
	if strings.Contains(string(out), "fixture-private-canary") {
		t.Fatal("guard leaked credential or CLI output")
	}
	if (err == nil) != wantOK {
		t.Fatalf("guard error=%v, output=%s", err, out)
	}
	calls, err := os.ReadFile(log)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Fields(string(calls))
}

func pinFixtures(t *testing.T, workflow string) string {
	t.Helper()
	dir := t.TempDir()
	for file, body := range map[string]string{
		"build.yml": "jobs: {build: {steps: [{uses: 'owner/action/subdir@" + fixtureSHA + "'}]}}\n",
		"test.yaml": workflow,
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestWorkflowActionsPinnedToFullSHA(t *testing.T) {
	calls := runPinGuard(t, filepath.Join(repoRoot(t), ".github", "workflows"), "ok", true)
	if len(calls) == 0 {
		t.Fatal("no external actions checked")
	}
	for _, ref := range []string{
		"owner/action@v3", "owner/action@main", "owner/action", "owner/action@abcdef0",
		"owner/action@" + fixtureSHA + "1", "owner/action@" + fixtureSHA[:39] + "g",
		"owner/../action@" + fixtureSHA, "owner//child@" + fixtureSHA,
	} {
		t.Run(ref, func(t *testing.T) {
			dir := pinFixtures(t, "jobs: {check: {steps: [{uses: '"+ref+"'}]}}")
			if calls := runPinGuard(t, dir, "ok", false); len(calls) != 0 {
				t.Error("invalid workflow reached GitHub")
			}
		})
	}
	for name, body := range map[string]string{
		"reusable":  "jobs: {reuse: {uses: owner/repo/.github/workflows/x.yml@main}}",
		"alias":     "env: {REF: &ref owner/repo@main}\njobs: {a: {steps: [{uses: *ref}]}}",
		"mixedCase": "jobs: {a: {Steps: [{Uses: owner/repo@main}]}}",
		"null":      "jobs: {bad: {steps: [{uses: null}]}}",
		"invalid":   "jobs: [",
		"duplicate": "jobs: {bad: {steps: [{uses: owner/action@main, uses: ./other}]}}",
		"multiple":  "jobs: {x: {steps: [{run: echo}]}}\n---\njobs: {}",
	} {
		t.Run(name, func(t *testing.T) {
			if calls := runPinGuard(t, pinFixtures(t, body), "ok", false); len(calls) != 0 {
				t.Error("invalid workflow reached GitHub")
			}
		})
	}
	runPinGuard(t, t.TempDir(), "ok", false)
}

func TestActionPinResolution(t *testing.T) {
	dir := pinFixtures(t, `jobs:
  reuse:
    uses: "owner/repo/.github/workflows/check.yml@`+fixtureSHA+`" # uses: fake/action@main
  build:
    steps:
      - uses: owner/action/other@`+fixtureSHA+`
      - uses: ./local
        with: {uses: example/input@main}
      - uses: docker://example/image:1
      - run: |
          echo 'uses: fake/action@main'
`)
	want := []string{"repos/owner/action/commits/" + fixtureSHA, "repos/owner/repo/commits/" + fixtureSHA}
	calls := runPinGuard(t, dir, "ok", true)
	slices.Sort(calls)
	if !slices.Equal(calls, want) {
		t.Fatalf("API requests %v, want %v", calls, want)
	}
	for _, reply := range []string{"missing", "auth", "empty", "wrong", "unexpected"} {
		t.Run(reply, func(t *testing.T) {
			if calls := runPinGuard(t, dir, reply, false); len(calls) == 0 {
				t.Fatal("expected a commit lookup")
			}
		})
	}
}

func TestActionPinGate(t *testing.T) {
	type step struct {
		Run, If  string
		Env      map[string]string
		Continue bool `yaml:"continue-on-error"`
	}
	var wf struct {
		Jobs map[string]struct {
			If          string
			Continue    bool `yaml:"continue-on-error"`
			Permissions map[string]string
			Needs       flexStrings
			Steps       []step
		}
	}
	b, err := os.ReadFile("../.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(b, &wf); err != nil {
		t.Fatal(err)
	}
	const job = "verify-action-pins"
	check, gate := wf.Jobs[job], wf.Jobs["ci-gate"]
	if check.If != "" || check.Continue || len(check.Steps) == 0 || gate.If != "always()" || gate.Continue || len(gate.Steps) == 0 || !slices.Contains(gate.Needs, job) {
		t.Fatal("action pin verification is not mandatory")
	}
	if len(check.Permissions) != 1 || check.Permissions["contents"] != "read" {
		t.Fatal("action pin verification requires only contents read access")
	}
	last := check.Steps[len(check.Steps)-1]
	if last.If != "" || last.Continue || strings.TrimSpace(last.Run) != "bash "+pinScript || last.Env["GH_TOKEN"] != "${{ github.token }}" {
		t.Fatal("missing unconditional authenticated action pin check")
	}
	aggregate := gate.Steps[len(gate.Steps)-1]
	if aggregate.If != "" || aggregate.Continue {
		t.Fatal("terminal gate step must be unconditional and mandatory")
	}
	for _, result := range []string{"success", "failure", "cancelled", "skipped", ""} {
		cmd := exec.Command("bash", "-c", aggregate.Run)
		cmd.Env = []string{"PATH=/usr/bin:/bin"}
		for name, expr := range aggregate.Env {
			value := "success"
			if expr == "${{ needs.verify-action-pins.result }}" {
				value = result
			}
			cmd.Env = append(cmd.Env, name+"="+value)
		}
		if err := cmd.Run(); (err == nil) != (result == "success") {
			t.Errorf("gate accepted wrong outcome for %q: %v", result, err)
		}
	}
}
