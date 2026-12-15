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

// Simulate a hosted runner with no cross-repository API access. Record
// only the public Git fetch targets. No network or credentials are used.
func runPinGuard(t *testing.T, dir, reply string, wantOK bool) []string {
	t.Helper()
	bin := t.TempDir()
	const stub = `#!/bin/bash
set -eu
bin=$(dirname "$0")
test -z "${GH_TOKEN-}${GITHUB_TOKEN-}${GIT_CONFIG_COUNT-}${GIT_ASKPASS-}"
test "$GIT_CONFIG_NOSYSTEM" = 1
test "$GIT_CONFIG_GLOBAL" = /dev/null
test "$GIT_TERMINAL_PROMPT" = 0
[[ " $* " == *" -c http.followRedirects=false "* ]]
while [ "$1" = -c ]; do shift 2; done
test "$1" = -C
cd "$2"
shift 2
reply=$(cat "$bin/reply")
case "$1" in
  init) test "$2" = --bare ;;
  fetch)
    test "$2 $3 $4 $5 $6" = "--quiet --depth=1 --filter=tree:0 --no-tags --no-recurse-submodules"
    cat >/dev/null # never consume the remaining inventory
    echo "$7@$8" >> "$bin/calls"
    test ! -f requested
    echo "$8" > requested
    case "$reply" in
      missing) echo 'upload-pack: not our ref fixture-private-canary' >&2; exit 128 ;;
      denied) echo 'fatal: could not read Username fixture-private-canary' >&2; exit 128 ;;
      redirect) echo 'requested URL returned error: 301 fixture-private-canary' >&2; exit 128 ;;
      limited) echo 'requested URL returned error: 429 fixture-private-canary' >&2; exit 128 ;;
      transport) echo 'fixture-private-canary'; exit 128 ;;
    esac ;;
  rev-parse)
    test "$2 $3" = "--verify FETCH_HEAD^{commit}"
    case "$reply" in
      ok) cat requested ;;
      empty) exit 0 ;;
      noncommit) cat requested; exit 128 ;;
      wrong) echo "1111111111111111111111111111111111111111" ;;
      unexpected) cat requested; echo fixture-private-canary ;;
      *) exit 99 ;;
    esac ;;
  *) exit 99 ;;
esac
`
	for name, data := range map[string]string{
		"git": stub, "gh": "#!/bin/bash\necho 'API access denied' >&2; exit 1\n", "reply": reply,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(data), 0700); err != nil {
			t.Fatal(err)
		}
	}
	log := filepath.Join(bin, "calls")
	cmd := exec.CommandContext(t.Context(), "bash", pinScript, dir)
	cmd.Dir = repoRoot(t)
	cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "GH_TOKEN=fixture-private-canary", "GITHUB_TOKEN=fixture-private-canary", "GIT_CONFIG_COUNT=0", "GIT_ASKPASS=fixture-private-canary", "GOPROXY=off")
	out, err := cmd.CombinedOutput()
	if strings.Contains(string(out), "fixture-private-canary") {
		t.Fatal("guard leaked credential or CLI output")
	}
	if (err == nil) != wantOK {
		t.Fatalf("guard error=%v, output=%s", err, out)
	}
	reasons := map[string]string{
		"missing": "commit unavailable", "denied": "public access denied",
		"redirect": "redirect rejected", "limited": "rate limited", "transport": "Git transport failed",
		"empty": "expected exact commit object", "noncommit": "expected exact commit object",
		"wrong": "expected exact commit object", "unexpected": "expected exact commit object",
	}
	if reason := reasons[reply]; reason != "" && !strings.Contains(string(out), reason) {
		t.Errorf("missing safe failure reason %q: %s", reason, out)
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
	want := []string{"https://github.com/owner/action.git@" + fixtureSHA, "https://github.com/owner/repo.git@" + fixtureSHA}
	calls := runPinGuard(t, dir, "ok", true)
	slices.Sort(calls)
	if !slices.Equal(calls, want) {
		t.Fatalf("Git requests %v, want %v", calls, want)
	}
	for _, reply := range []string{"missing", "denied", "redirect", "limited", "transport", "empty", "noncommit", "wrong", "unexpected"} {
		t.Run(reply, func(t *testing.T) {
			if calls := runPinGuard(t, dir, reply, false); len(calls) != 1 {
				t.Fatal("expected exactly one failed lookup")
			}
		})
	}
}

func TestActionPinGate(t *testing.T) {
	type step struct {
		Run, If, Uses string
		With, Env     map[string]string
		Continue      bool `yaml:"continue-on-error"`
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
	if checkout := check.Steps[0]; !strings.HasPrefix(checkout.Uses, "actions/checkout@") || checkout.With["persist-credentials"] != "false" {
		t.Fatal("pin guard checkout must not persist credentials")
	}
	last := check.Steps[len(check.Steps)-1]
	if last.If != "" || last.Continue || strings.TrimSpace(last.Run) != "bash "+pinScript || len(last.Env) != 0 {
		t.Fatal("expected unconditional token-free action pin check")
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
