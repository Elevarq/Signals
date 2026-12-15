package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TC-CIM-11. Run the actual installer, including its two embedded shell
// snippets. Mock the Docker boundary and translate /creds into a private
// temporary directory, so the test requires neither root nor Docker.
func TestInstallerStorageSafeguards(t *testing.T) {
	const docker = `#!/bin/sh
set -eu
case "$*" in
  "compose version") exit 0 ;;
  "volume ls"*) printf 'signals-data\nsignals-credentials\n'; exit 0 ;;
  "volume inspect"*)
    case "$CASE" in
      "other install") echo '/different:4242:4250:7700' ;;
      "resume") echo "$PWD:4242:4250:7700" ;;
    esac
    exit 0 ;;
  *"signalsctl print-install-plan"*)
    printf 'SIGNALS_PLAN_EXPORT_DIRECTORY=%s\nSIGNALS_PLAN_CA_FILES=\nSIGNALS_PLAN_CREDENTIAL_REFS=\n' "$PWD"
    exit 0 ;;
  *".signals-write-probe"*)
    while [ "$1" != "-c" ] && [ "$1" != "-ec" ]; do shift; done
    snippet=$2; shift 3
    echo original >".signals-write-probe.$$"
    eval "$snippet"
    grep -qx original ".signals-write-probe.$$"
    exit 0 ;;
  *"sha256sum /config.yaml"*) printf '%064d\n' 0; exit 0 ;;
esac
echo mutation >>calls
case "$*" in
  *":/creds "*)
    while [ "$1" != "-c" ] && [ "$1" != "-ec" ]; do shift; done
    snippet=$(printf '%s' "$2" | sed 's|/creds/|./creds/|g')
    shift 3
    chown() { [ "$CASE" != "write failure" ]; }
    eval "$snippet" ;;
esac
`
	for _, tc := range []struct {
		name, image, user, group, share, want string
		up                                    bool
	}{
		{"other install", "signals:test", "4242", "4250", "7700", "existing volume", false},
		{"lost state", "signals:test", "4242", "4250", "7700", "existing volume", true},
		{"resume", "signals:test", "4242", "4250", "7700", "", true},
		{"no image", "", "", "", "", "SIGNALS_IMAGE", true},
		{"omit custom identity", "signals:test", "", "", "", "installed identity", false},
		{"changed uid", "signals:test", "1111", "4250", "7700", "installed identity", true},
		{"changed gid", "signals:test", "4242", "1111", "7700", "installed identity", false},
		{"changed share", "signals:test", "4242", "4250", "1111", "installed identity", false},
		{"legacy upgrade", "signals:test", "10001", "10001", "2000", "", true},
		{"probe collision", "signals:test", "4242", "4250", "7700", "", true},
		{"write failure", "signals:test", "4242", "4250", "7700", "", false},
		{"rotate collision", "signals:test", "4242", "4250", "7700", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			write := func(name string, data []byte) {
				t.Helper()
				path := filepath.Join(root, name)
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, data, 0700); err != nil {
					t.Fatal(err)
				}
			}
			write("docker", []byte(docker))
			write("signals-install.sh", mustReadInstaller(t))
			write("config.yaml", nil)
			write("creds/db.tmp", []byte("unrelated"))
			write("creds/db", []byte("previous"))
			if tc.name == "legacy upgrade" {
				write(".signals/docker-compose.yml", []byte("services:\n  signals:\n    volumes:\n      - signals-data:/data\n"))
			} else if tc.image != "" && tc.name != "lost state" && tc.name != "resume" {
				write(".signals/docker-compose.yml", []byte("services:\n  signals:\n    user: \"4242:4250\"\n    group_add:\n      - \"7700\"\n"))
			}
			args := []string{"./signals-install.sh", "set-credential", "db"}
			if tc.up {
				args = []string{"./signals-install.sh", "up"}
			}
			cmd := exec.Command("sh", args...)
			cmd.Dir = root
			cmd.Env = []string{"CASE=" + tc.name, "PATH=" + root + ":" + os.Getenv("PATH"), "SIGNALS_IMAGE=" + tc.image, "SIGNALS_UID=" + tc.user, "SIGNALS_GID=" + tc.group, "ELEVARQ_SHARE_GID=" + tc.share}
			cmd.Stdin = strings.NewReader("new-password\n")
			out, err := cmd.CombinedOutput()
			if tc.want != "" {
				if err == nil || !strings.Contains(string(out), tc.want) || strings.Contains(string(out), "Password for") {
					t.Errorf("expected early %s rejection: %v, %s", tc.want, err, out)
				}
				if _, err := os.Stat(filepath.Join(root, "calls")); !os.IsNotExist(err) {
					t.Error("unexpected mutation")
				}
				return
			}
			if tc.name == "write failure" {
				if err == nil || !strings.Contains(string(out), "failed to provision") {
					t.Fatalf("expected failed provisioning, got %v %s", err, out)
				}
				if b, err := os.ReadFile(filepath.Join(root, "creds/db")); err != nil || string(b) != "previous" {
					t.Error("failed rotation damaged the original credential")
				}
				if entries, err := os.ReadDir(filepath.Join(root, "creds")); err != nil || len(entries) != 2 {
					t.Error("failed rotation left a temporary file")
				}
				return
			}
			if err != nil || strings.Contains(string(out), "new-password") {
				t.Fatalf("installer failed or disclosed secret: %v %s", err, out)
			}
			if tc.up {
				return
			}
			if b, err := os.ReadFile(filepath.Join(root, "creds/db.tmp")); err != nil || string(b) != "unrelated" {
				t.Error("rotation damaged a different credential")
			}
			path := filepath.Join(root, "creds/db")
			if b, err := os.ReadFile(path); err != nil || string(b) != "new-password" {
				t.Error("password did not rotate")
			}
			if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
				t.Error("wrong credential permissions")
			}
			if entries, err := os.ReadDir(filepath.Join(root, "creds")); err != nil || len(entries) != 2 {
				t.Error("unexpected credential inventory")
			}
		})
	}
}
