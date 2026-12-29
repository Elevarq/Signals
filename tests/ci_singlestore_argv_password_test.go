package tests

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type ssService struct {
	Env     map[string]string `yaml:"env"`
	Options string            `yaml:"options"`
}

type ssStep struct {
	Run string `yaml:"run"`
}

type ssJob struct {
	Services map[string]ssService `yaml:"services"`
	Steps    []ssStep             `yaml:"steps"`
}

type ssWorkflow struct {
	Jobs map[string]ssJob `yaml:"jobs"`
}

// ssArgvPasswordViolations returns one message per command string that leaks
// the root password onto an argv: the literal password value anywhere in a
// command (catches `-p<pw>`, `docker exec -e MYSQL_PWD=<pw>`), or an inline
// `MYSQL_PWD=` assignment regardless of value (a shell wrapper's argv is as
// visible in process listings as the client's). Commands may authenticate
// only via environment inherited from the service container (SLQ-R012).
// Static reach: variable-expansion forms (-p"$VAR", -p${{ ... }}) are not
// detectable here; the lane's own health probe and seed are the behavioral
// backstop for those.
func ssArgvPasswordViolations(pw string, commands map[string]string) []string {
	var violations []string
	for where, cmd := range commands {
		if strings.Contains(cmd, pw) {
			violations = append(violations, fmt.Sprintf("%s: root password literal on a command line", where))
		}
		if strings.Contains(cmd, "MYSQL_PWD=") {
			violations = append(violations, fmt.Sprintf("%s: inline MYSQL_PWD= assignment inside a command string", where))
		}
	}
	return violations
}

// TestCISingleStoreNoArgvPassword is the SLQ-R012 static guard (#1162,
// extending the #970/#942 argv ban from signals_ro to root): the
// integration-singlestore lane must pass the root password to clients only
// through the service container's environment — never on any argv.
// TC-SLQ-15.
func TestCISingleStoreNoArgvPassword(t *testing.T) {
	raw, err := os.ReadFile("../.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	var wf ssWorkflow
	if err := yaml.Unmarshal(raw, &wf); err != nil {
		t.Fatal(err)
	}
	job, ok := wf.Jobs["integration-singlestore"]
	if !ok {
		t.Fatal("integration-singlestore job not found — guard is vacuous")
	}
	svc, ok := job.Services["singlestore"]
	if !ok {
		t.Fatal("singlestore service not found — guard is vacuous")
	}
	pw := svc.Env["ROOT_PASSWORD"]
	if pw == "" {
		t.Fatal("service env carries no ROOT_PASSWORD — guard cannot resolve the credential")
	}
	if svc.Env["MYSQL_PWD"] != pw {
		t.Fatalf("service env MYSQL_PWD must equal ROOT_PASSWORD so clients (health-cmd, docker exec) authenticate from the environment; got %q", svc.Env["MYSQL_PWD"])
	}
	if len(job.Steps) == 0 || svc.Options == "" {
		t.Fatal("no steps or empty service options — guard is vacuous")
	}
	commands := map[string]string{"service options (health-cmd)": svc.Options}
	for i, s := range job.Steps {
		if s.Run != "" {
			commands[fmt.Sprintf("step %d run", i)] = s.Run
		}
	}
	for _, v := range ssArgvPasswordViolations(pw, commands) {
		t.Error(v)
	}
}

// TestSSArgvPasswordGuardRejectsHistoricalForms proves the guard is
// non-vacuous against both banned shapes. TC-SLQ-16 (client argv -p form),
// TC-SLQ-17 (wrapper-argv inline MYSQL_PWD= forms).
func TestSSArgvPasswordGuardRejectsHistoricalForms(t *testing.T) {
	for name, cmd := range map[string]string{
		"client argv -p (pre-#1162 health-cmd)": `--health-cmd "singlestore -u root -pdev-root-pw -e 'SELECT 1'"`,
		"client argv -p (pre-#1162 seed)":       `docker exec -i $id singlestore -u root -pdev-root-pw < examples/singlestore-init.sql`,
		"sh -c wrapper with inline MYSQL_PWD=":  `--health-cmd "sh -c 'MYSQL_PWD=dev-root-pw singlestore -u root -e \"SELECT 1\"'"`,
		"docker exec -e with inline MYSQL_PWD=": `docker exec -i -e MYSQL_PWD=dev-root-pw $id singlestore -u root < examples/singlestore-init.sql`,
	} {
		if len(ssArgvPasswordViolations("dev-root-pw", map[string]string{"x": cmd})) == 0 {
			t.Errorf("guard accepted the banned form %q", name)
		}
	}
	if n := len(ssArgvPasswordViolations("dev-root-pw", map[string]string{
		"x": `singlestore -u root -e 'SELECT 1'`,
	})); n != 0 {
		t.Errorf("guard rejected the compliant env-only form (%d violations)", n)
	}
}
