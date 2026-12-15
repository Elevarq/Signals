package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const installConfig = `defaults:
  collection_interval: 1h
  ca_file: /etc/signals/ca/db.pem
export_directory: /srv/exchange
databases:
  - name: inventory
    engine: postgresql
    host: db1
    username: ro
    database: inventory
  - name: sales
    engine: mysql
    host: db2
    username: ro
    tls: false
`

// TC-CIM-10 exercises the full command tree, including Cobra's stderr policy.
func TestInstallPlanCLI(t *testing.T) {
	t.Setenv("SIGNALS_API_TOKEN_FILE", "/not/a/provisioned/file")
	t.Setenv("SIGNALS_POLL_INTERVAL", "2h") // must not mask an invalid file
	path := filepath.Join(t.TempDir(), "config.yaml")
	for _, tc := range []struct{ key, value, want string }{
		{"1h", "1d", ""},
		{"mysql", "DONTLEAK", "engine"},
		{"1h", "DONTLEAK", "collection_interval"},
		{"1h", "0s", "collection_interval"},
		{"username: ro", "usernam: DONTLEAK", "usernam"},
		{"username: ro", "password: DONTLEAK", "password"},
		{"host: db2", "", "host"},
		{"tls: false", "port: 65535.5", "port"},
		{"tls: false", "port: -0.9", "port"},
		{"tls: false", "port: 5432.9", "port"},
		{"tls: false", "port: null", "port"},
		{"tls: false", "tls: no", "tls"},
		{"tls: false", "tls: off", "tls"},
		{"tls: false", "port: 65536", "port"},
		{"tls: false", "port: -1", "port"},
		{"tls: false", "port: 65535", ""},
		{"tls: false", "port: 0", ""},
		{"database: inventory", "", "database"},
		{"tls: false", "tls: DONTLEAK", "line"},
		{"tls: false", "auth_method: DONTLEAK", "auth_method"},
		{"tls: false", "auth_method: secret_store\n    secret_ref: DONTLEAK", "secret_ref"},
		{"tls: false", "max_cache_ttl: DONTLEAK", "max_cache_ttl"},
		{"tls: false", "credential: ./DONTLEAK", "credential"},
		{"/srv/exchange", "DONTLEAK:path", "export_directory"},
		{"/srv/exchange", "/.", "export_directory"},
		{"/srv/exchange", "/data", "export_directory"},
		{"/srv/exchange", "/run/./signals/credentials/ro", "export_directory"},
		{"/etc/signals/ca/db.pem", "/etc/signals/config.yaml", "ca_file"},
		{"/srv/exchange", "//", "export_directory"},
		{"tls: false", "tls: false\n---\npassword: DONTLEAK", "document"},
	} {
		body := strings.Replace(installConfig, tc.key, tc.value, 1)
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		for _, format := range []string{"sh", "json"} {
			root := newRootCmd()
			var out, diag bytes.Buffer
			root.SetOut(&out)
			root.SetErr(&diag)
			root.SetArgs([]string{"print-install-plan", "--config", path, "--format", format})
			err := root.Execute()
			if tc.want == "" {
				if err != nil || diag.Len() != 0 || !strings.Contains(out.String(), "/etc/signals/ca/db.pem") || !strings.Contains(out.String(), "sales") {
					t.Errorf("%s valid mixed policy: stdout=%q, stderr=%q, err=%v", format, out.String(), diag.String(), err)
				}
			} else if err == nil || out.Len() != 0 || !strings.Contains(diag.String(), tc.want) || strings.Contains(diag.String(), "DONTLEAK") {
				t.Errorf("%s invalid %q: stdout=%q, stderr=%q, err=%v", format, tc.key, out.String(), diag.String(), err)
			}
		}
	}
}

// TC-CIM-10. Run the real installer with an isolated Docker command boundary.
// Any attempt to run a probe, touch a volume or start Compose is a failure.
func TestInstallerRejectsBeforeProvisioning(t *testing.T) {
	t.Setenv("SIGNALS_IMAGE", "signals:plan-test")
	src, err := os.ReadFile("../../deploy/standalone/signals-install.sh")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	docker := `#!/bin/sh
case "$*" in
  "compose version") exit 0 ;;
  *"signalsctl print-install-plan"*)
    if [ "$CASE" = "ca" ]; then
      echo "SIGNALS_PLAN_CA_FILES='$PWD'"
      exit 0
    fi
    echo "bad engine" >&2
    exit 1 ;;
esac
echo "unexpected Docker operation" >unexpected-operation
exit 1
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(docker), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, tc := range []struct {
		name, want string
		args       []string
	}{
		{"invalid", "bad engine", []string{"up"}},
		{"rotate", "bad engine", []string{"set-credential", "db"}},
		{"ca", "regular file", []string{"up"}},
		{"bad:path", "install directory", []string{"up"}},
		{"bad\n", "install directory", []string{"up"}},
	} {
		root := filepath.Join(dir, tc.name)
		if err := os.Mkdir(root, 0700); err != nil {
			t.Fatal(err)
		}
		for name, data := range map[string][]byte{"signals-install.sh": src, "config.yaml": []byte(installConfig)} {
			if err := os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv("CASE", tc.name)
		cmd := exec.Command("sh", append([]string{"./signals-install.sh"}, tc.args...)...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), tc.want) || strings.Contains(string(out), "Password for") {
			t.Errorf("%q: output=%q err=%v", tc.name, out, err)
		}
		for _, marker := range []string{".signals", "unexpected-operation"} {
			if _, err := os.Stat(filepath.Join(root, marker)); !os.IsNotExist(err) {
				t.Errorf("unexpected installer side effect %q for %q: %v", marker, tc.name, err)
			}
		}
	}
}
