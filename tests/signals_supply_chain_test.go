package tests

import (
	"go/version"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// SCT-R006. A local build is fine. Even a force-added build must fail CI.
func TestSupplyChainCommandOutputs(t *testing.T) {
	root := repoRoot(t)
	mains, err := filepath.Glob(filepath.Join(root, "cmd", "*", "main.go"))
	if err != nil || len(mains) == 0 {
		t.Fatalf("command sources: %v", err)
	}
	var outputs []string
	for _, main := range mains {
		name := filepath.Base(filepath.Dir(main))
		outputs = append(outputs, name)
		for _, path := range []string{".gitignore", ".dockerignore"} {
			if !strings.Contains("\n"+readRepoFile(t, path)+"\n", "\n/"+name+"\n") {
				t.Errorf("%s must ignore /%s", path, name)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(root, ".git")); os.IsNotExist(err) {
		return // source archive, no Git index
	}
	args := append([]string{"-C", root, "ls-files", "--"}, outputs...)
	if out, err := exec.Command("git", args...).CombinedOutput(); err != nil || len(out) != 0 {
		t.Fatalf("expected no tracked command outputs: %v %s", err, out)
	}
}

// SCT-R007. Both gates must still run, with immutable installation inputs.
func TestSupplyChainTools(t *testing.T) {
	ci := readRepoFile(t, ".github/workflows/ci.yml")
	if !regexp.MustCompile(`semgrep/semgrep@sha256:[0-9a-f]{64}\b`).MatchString(ci) ||
		!strings.Contains(ci, `--entrypoint bash "$SEMGREP_IMAGE" scripts/preflight.sh semgrep`) {
		t.Error("missing pinned Semgrep image or existing security gate")
	}
	goPin := regexp.MustCompile(`^[^@ ]+@[0-9a-f]{40}$`)
	for line := range strings.Lines(ci) {
		line, _, _ = strings.Cut(line, "#")
		if _, tool, ok := strings.Cut(line, "go install "); ok && !goPin.MatchString(strings.TrimSpace(tool)) {
			t.Errorf("expected a full Go tool commit: %s", line)
		}
	}
	const lock = ".github/g3/requirements.txt"
	g3 := readRepoFile(t, ".github/workflows/g3-singlestore-leg.yml")
	if !strings.Contains(g3, "pip3 install --require-hashes --only-binary=:all: -r "+lock) {
		t.Error("G3 must require wheel hashes")
	}
	pin := regexp.MustCompile(`^([a-zA-Z0-9._-]+)==[a-zA-Z0-9.]+ --hash=sha256:[0-9a-f]{64}$`)
	have := map[string]bool{}
	for line := range strings.Lines(readRepoFile(t, lock)) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		match := pin.FindStringSubmatch(line)
		if match == nil {
			t.Fatalf("invalid wheel pin: %s", line)
		}
		have[match[1]] = true
	}
	if !have["cryptography"] {
		t.Error("missing signing tool")
	}
}

// SCT-R008. The staged workflow also checks each actual executable.
func TestSupplyChainGoVersion(t *testing.T) {
	mod := regexp.MustCompile(`(?m)^go (\d+\.\d+\.\d+)$`).FindStringSubmatch(readRepoFile(t, "go.mod"))
	if mod == nil {
		t.Fatal("expected exact Go patch version")
	}
	v := "go" + mod[1]
	if version.Compare(v, "go1.26.12") < 0 || (version.Lang(v) == "go1.27" && version.Compare(v, "go1.27.5") < 0) {
		t.Errorf("unsupported standard library %s", v)
	}
	if !strings.Contains(readRepoFile(t, "Dockerfile"), "FROM golang:"+mod[1]+"-alpine@sha256:") {
		t.Error("Go builder must match go.mod")
	}
	workflows, err := filepath.Glob(filepath.Join(repoRoot(t), ".github/workflows/*.y*ml"))
	if err != nil || len(workflows) == 0 {
		t.Fatalf("workflows: %v", err)
	}
	for _, wf := range workflows {
		for line := range strings.Lines(readRepoFile(t, ".github/workflows/"+filepath.Base(wf))) {
			line, _, _ = strings.Cut(line, "#")
			if val, found := strings.CutPrefix(strings.TrimSpace(line), "go-version:"); found && strings.Trim(strings.TrimSpace(val), `"'`) != mod[1] {
				t.Errorf("%s: %s differs from go.mod", wf, line)
			}
		}
	}
	staged := readRepoFile(t, ".github/workflows/release-staged.yml")
	if !strings.Contains(staged, "go-version-file: go.mod") || !strings.Contains(staged, `go version "$binary"`) {
		t.Error("staged release must verify the embedded toolchain against go.mod")
	}
}
