package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// AC-SCT-07. Reproduce the two registry failures from run 48864368940.
// No daemon, network or real sleeps. Assert every Docker call, not just exit.
func TestCIPinnedPull(t *testing.T) {
	ref := "mysql@sha256:" + strings.Repeat("a", 64)
	const stub = `#!/bin/bash
case "$1" in
  pull)
    echo "pull $2" >> "$log"
    case "$scenario" in
      ok|wrong) exit 0 ;;
      recover)
        case $(wc -l < "$log" | tr -d ' ') in
          1) echo "net/http: request canceled (Client.Timeout exceeded while awaiting headers)" >&2 ;;
          3) echo "received unexpected HTTP status: 500 Internal Server Error" >&2 ;;
          *) exit 0 ;;
        esac ;;
      *) echo "$scenario" >&2 ;;
    esac
    exit 17 ;;
  image)
    [ "$2" = inspect ] || exit 88
    echo "inspect ${!#}" >> "$log"
    if [ "$scenario" = wrong ]; then echo "other"; else echo "${!#}"; fi ;;
  *) echo "unexpected" >> "$log"; exit 99 ;;
esac
`
	for _, tc := range []struct {
		scenario, calls string
		ok              bool
	}{
		{"ok", "pull inspect", true},
		{"recover", "pull sleep5 pull sleep10 pull inspect", true},
		{"context deadline exceeded", "pull sleep5 pull sleep10 pull", false},
		{"unexpected status: 503 Service Unavailable", "pull sleep5 pull sleep10 pull", false},
		{"unauthorized: authentication required", "pull", false},
		{"manifest unknown", "pull", false},
		{"digest mismatch", "pull", false},
		{"digest mismatch: 500 Internal Server Error", "pull", false},
		{"unexpected status: 404 Not Found", "pull", false},
		{"wrong", "pull inspect", false},
		{"unpinned", "", false},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			dir := t.TempDir()
			for name, data := range map[string]string{"docker": stub, "sleep": "#!/bin/bash\necho sleep$1 >> \"$log\"\n"} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0700); err != nil {
					t.Fatal(err)
				}
			}
			input := ref
			if tc.scenario == "unpinned" {
				input = "mysql:8.4"
			}
			log := filepath.Join(dir, "calls")
			cmd := exec.Command("bash", "../scripts/ci-pull-pinned.sh", input)
			cmd.Env = []string{"PATH=" + dir + ":/usr/bin:/bin", "scenario=" + tc.scenario, "log=" + log}
			out, err := cmd.CombinedOutput()
			b, readErr := os.ReadFile(log)
			if readErr != nil && (tc.calls != "" || !os.IsNotExist(readErr)) {
				t.Fatalf("reading pull log: %v, output: %s", readErr, out)
			}
			calls := strings.Join(strings.Fields(strings.ReplaceAll(string(b), " "+ref, "")), " ")
			if (err == nil) != tc.ok || calls != tc.calls {
				t.Fatalf("calls=%q err=%v output=%s", calls, err, out)
			}
		})
	}
}

func TestCIPinnedPullJobs(t *testing.T) {
	data, err := os.ReadFile("../.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		Env  map[string]string
		Jobs map[string]struct {
			Steps    []ciStep
			Services yaml.Node
		}
	}
	if err := yaml.Unmarshal(data, &wf); err != nil {
		t.Fatal(err)
	}
	// Both ClickHouse fixtures keep their existing pins for local use.
	// A different CI reference would let Docker pull again at startup.
	pin := wf.Env["CI_CLICKHOUSE_IMAGE"]
	for path, count := range map[string]int{
		"../scripts/clickhouse-dev-fixture.sh":               1,
		"../examples/clickhouse-cluster/docker-compose.yaml": 3,
	} {
		raw, err := os.ReadFile(path)
		if err != nil || pin == "" || strings.Count(string(raw), pin) != count {
			t.Fatalf("ClickHouse pin differs in %s: %v", path, err)
		}
	}
	for job, fixture := range map[string]string{
		"integration-mysql":                 "mysql-live-qual.sh all",
		"integration-mariadb":               "mariadb-live-qual.sh all",
		"integration-clickhouse":            "clickhouse-live-qual.sh all",
		"integration-clickhouse-replicated": "clickhouse-cluster-fixture.sh up",
		"integration-mysql-replica-lag":     "mysql-replica-lag-qual.sh",
		"built-image-smoke":                 "docker build ",
	} {
		pull, start := -1, -1
		for i, step := range wf.Jobs[job].Steps {
			if strings.Contains(step.Run, "scripts/ci-pull-pinned.sh") {
				pull = i
			}
			if strings.Contains(step.Run, fixture) {
				start = i
			}
		}
		if wf.Jobs[job].Services.Kind != 0 || pull < 0 || pull >= start {
			t.Errorf("%s: missing pinned pull before %s", job, fixture)
		}
	}
}
