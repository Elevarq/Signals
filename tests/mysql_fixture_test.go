package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TC-MLQ-05 models MySQL's socket-only initialization server disappearing
// between VERSION() and setup. Run the fixture itself without a Docker daemon.
func TestMySQLFixtureColdStart(t *testing.T) {
	const harness = `
sleep() { :; }
docker() {
  if [[ "$*" == *"$ROOT_PW"* ]]; then echo exposed >> "$events"; fi
  case "$1" in
    ps|logs) return 0 ;;
    run)
      [[ "$*" == *"127.0.0.1:3306:3306"* ]] || echo public >> "$events"
      [[ "${MYSQL_ROOT_PASSWORD:-}" == "$ROOT_PW" ]] || echo no-password >> "$events"
      return 0 ;;
    exec) ;;
    *) exit 99 ;;
  esac
  if [[ "$*" != *"--protocol=TCP"* || "$*" != *"-h127.0.0.1"* || "$*" != *"-P3306"* ]]; then
    if [[ "$*" == *"SELECT VERSION()"* ]]; then
      echo socket >> "$events"
      echo 26.10.0
      return 0
    fi
    echo "ERROR 2002: temporary server socket closed" >&2
    return 1
  fi
  [[ "$*" == *"-e MYSQL_PWD "* && "${MYSQL_PWD:-}" == "$ROOT_PW" && "$*" == *"-uroot"* ]] || exit 98
  if [[ "$*" == *"SELECT VERSION()"* ]]; then
    echo probe >> "$events"
    if [[ ! -f "$events.started" || "$scenario" == timeout ]]; then
      : > "$events.started"
      return 1
    fi
    if [[ ! -f "$events.partial" ]]; then
      : > "$events.partial"
      echo 26.10.0
      return 1
    fi
    if [[ "$scenario" == wrong ]]; then echo 8.4.0; else echo 26.10.0; fi
    return 0
  fi
  echo seed >> "$events"
  [[ "$*" == *" -i "* ]] && cmp -s - "$INIT_SQL" || exit 97
  if [[ "$scenario" == denied ]]; then echo "grant denied" >&2; return 1; fi
  return 0
}
source ../scripts/mysql-dev-fixture.sh up
`
	for _, tc := range []struct {
		name, events, want string
	}{
		{"ready", "probe probe probe seed", "seed applied"},
		{"wrong", "probe probe probe", "unexpected MySQL version"},
		{"timeout", strings.TrimSpace(strings.Repeat("probe ", 90)), "did not become ready"},
		{"denied", "probe probe probe seed", "grant denied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := filepath.Join(t.TempDir(), "events")
			cmd := exec.Command("bash", "-c", harness)
			cmd.Env = []string{"PATH=/usr/bin:/bin", "events=" + events, "scenario=" + tc.name, "EXPECTED_VERSION_PREFIX=26."}
			out, err := cmd.CombinedOutput()
			b, readErr := os.ReadFile(events)
			if readErr != nil {
				t.Fatal(readErr)
			}
			got := strings.Join(strings.Fields(string(b)), " ")
			if strings.Contains(string(out), "dev-root-pw") {
				t.Fatal("fixture logged a password")
			}
			if (err == nil) != (tc.name == "ready") || got != tc.events || !strings.Contains(string(out), tc.want) ||
				(err != nil && strings.Contains(string(out), "seed applied")) {
				t.Fatalf("events=%q err=%v output=%s", got, err, out)
			}
		})
	}
}
