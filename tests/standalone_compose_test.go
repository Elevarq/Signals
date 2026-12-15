package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// standaloneComposePath is the shipped no-installer deployment artifact
// (runtime-identity.md RID-R008, #1038): the customer-facing Docker Compose
// file of the standalone kit.
func standaloneComposePath() string {
	return filepath.Join("..", "deploy", "standalone", "docker-compose.yml")
}

type composeService struct {
	Image      string   `yaml:"image"`
	User       string   `yaml:"user"`
	GroupAdd   []string `yaml:"group_add"`
	Profiles   []string `yaml:"profiles"`
	Privileged bool     `yaml:"privileged"`
	Entrypoint []string `yaml:"entrypoint"`
	Command    []string `yaml:"command"`
	Volumes    []string `yaml:"volumes"`
	Ports      []string `yaml:"ports"`
	Restart    string   `yaml:"restart"`
}

type composeFile struct {
	Services map[string]composeService `yaml:"services"`
	Volumes  map[string]any            `yaml:"volumes"`
}

func loadStandaloneCompose(t *testing.T) composeFile {
	t.Helper()
	data, err := os.ReadFile(standaloneComposePath())
	if err != nil {
		t.Fatalf("read %s: %v", standaloneComposePath(), err)
	}
	var cf composeFile
	if err := yaml.Unmarshal(data, &cf); err != nil {
		t.Fatalf("deploy/standalone/docker-compose.yml is not parseable YAML: %v", err)
	}
	return cf
}

// TestStandaloneComposePinsNonRootIdentity pins RID-R002/RID-R007/INV-RID-03
// on the shipped no-installer compose: the signals service runs as the
// selected identity with NON-root defaults (10001:10001), never as root, and
// carries the configurable share group as a supplementary group.
func TestStandaloneComposePinsNonRootIdentity(t *testing.T) {
	cf := loadStandaloneCompose(t)
	svc, ok := cf.Services["signals"]
	if !ok {
		t.Fatal("docker-compose.yml MUST define the `signals` service")
	}
	wantUser := "${SIGNALS_UID:-10001}:${SIGNALS_GID:-10001}"
	if svc.User != wantUser {
		t.Errorf("signals user: got %q, want %q (customer-selected identity, non-root default)", svc.User, wantUser)
	}
	if strings.Contains(svc.User, "0:0") || strings.HasPrefix(svc.User, "0:") {
		t.Errorf("signals service MUST NOT run as root (got user %q)", svc.User)
	}
	wantGroup := "${ELEVARQ_SHARE_GID:-2000}"
	found := false
	for _, g := range svc.GroupAdd {
		if g == wantGroup {
			found = true
		}
	}
	if !found {
		t.Errorf("signals group_add MUST carry the ONE configurable share group %q (got %v)", wantGroup, svc.GroupAdd)
	}
	if svc.Privileged {
		t.Error("signals service MUST NOT be privileged")
	}
	if len(svc.Entrypoint) != 0 {
		t.Errorf("signals service MUST NOT override the image entrypoint (no root entrypoint path), got %v", svc.Entrypoint)
	}
}

// TestStandaloneComposeInitIsProfileGatedOneShot pins the administrative
// one-shot contract (RID-R005/RID-R008): exchange-init is profile-gated (it
// NEVER starts on a plain `docker compose up`), runs the SAME pinned image
// variable, provisions share-group storage 2770 test-before-set, and reports
// EXCHANGE-READY.
func TestStandaloneComposeInitIsProfileGatedOneShot(t *testing.T) {
	cf := loadStandaloneCompose(t)
	svc, ok := cf.Services["exchange-init"]
	if !ok {
		t.Fatal("docker-compose.yml MUST define the `exchange-init` one-shot service")
	}
	if len(svc.Profiles) != 1 || svc.Profiles[0] != "init" {
		t.Errorf("exchange-init MUST be gated behind exactly the `init` profile, got %v", svc.Profiles)
	}
	if svc.Restart != "no" {
		t.Errorf("exchange-init MUST be one-shot (restart: \"no\"), got %q", svc.Restart)
	}
	sig := cf.Services["signals"]
	if svc.Image != sig.Image {
		t.Errorf("exchange-init MUST run the SAME pinned image as the signals service (got %q vs %q)", svc.Image, sig.Image)
	}
	script := strings.Join(svc.Command, "\n")
	for _, want := range []string{"chmod 2770", "EXCHANGE-READY", "/provision/exchange", "/provision/data", "/provision/credentials"} {
		if !strings.Contains(script, want) {
			t.Errorf("exchange-init command MUST contain %q (idempotent share-group provisioning of exchange + /data + credentials)", want)
		}
	}
	// Idempotence shape: every mutation is test-before-set (a stat compare
	// guards each chgrp/chmod/chown), so re-runs never touch correct storage.
	for _, mut := range []string{"chgrp", "chmod", "chown"} {
		for _, line := range strings.Split(script, "\n") {
			if strings.Contains(line, mut) && !strings.Contains(line, "stat -c") {
				t.Errorf("exchange-init mutation %q is not test-before-set guarded: %q", mut, strings.TrimSpace(line))
			}
		}
	}
}

// TestStandaloneComposeMountsAndPorts pins the input/exposure posture:
// customer inputs and credentials are read-only for the daemon, the API is
// published on host loopback only, and the exchange mounts at the
// fixed config.yaml export_directory path.
func TestStandaloneComposeMountsAndPorts(t *testing.T) {
	cf := loadStandaloneCompose(t)
	svc := cf.Services["signals"]
	wantRO := []string{
		"./config.yaml:/etc/signals/config.yaml:ro",
		"./ca:/etc/signals/ca:ro",
		"./credentials:/run/signals/credentials:ro",
	}
	for _, want := range wantRO {
		found := false
		for _, v := range svc.Volumes {
			if v == want {
				found = true
			}
		}
		if !found {
			t.Errorf("signals volumes MUST include read-only mount %q (got %v)", want, svc.Volumes)
		}
	}
	foundExchange := false
	for _, v := range svc.Volumes {
		if v == "${SIGNALS_EXCHANGE_SOURCE:-signals-exchange}:/srv/signals/exchange" {
			foundExchange = true
		}
	}
	if !foundExchange {
		t.Errorf("signals MUST mount the exchange source at the fixed exchange path, separate from /data (got %v)", svc.Volumes)
	}
	foundPort := false
	for _, p := range svc.Ports {
		if p == "127.0.0.1:8081:8081" {
			foundPort = true
		}
		if strings.HasPrefix(p, "0.0.0.0:") || strings.HasPrefix(p, "8081:") {
			t.Errorf("signals MUST NOT publish the API on a routable host interface: %q", p)
		}
	}
	if !foundPort {
		t.Errorf("signals MUST publish the API on host loopback only (127.0.0.1:8081:8081), got %v", svc.Ports)
	}
	if _, ok := cf.Volumes["signals-data"]; !ok {
		t.Error("top-level volumes MUST declare signals-data")
	}
	if _, ok := cf.Volumes["signals-exchange"]; !ok {
		t.Error("top-level volumes MUST declare signals-exchange (the named-volume exchange default)")
	}
}

func TestStandaloneComposeVolumeInit(t *testing.T) {
	cf := loadStandaloneCompose(t)
	for _, item := range []struct{ name, contents string }{
		{"compose", strings.Join(cf.Services["signals"].Volumes, " ")},
		{"installer", string(mustReadInstaller(t))},
	} {
		if !strings.Contains(item.contents, ":/data:nocopy") {
			t.Errorf("%s permits image copy-up to reset a provisioned empty volume", item.name)
		}
	}
	if !strings.Contains(strings.Join(cf.Services["exchange-init"].Command, " "), "invalid exchange source") {
		t.Error("init must reject internal volume aliases")
	}
	if strings.Contains(strings.Join(cf.Services["exchange-init"].Command, " "), "${SIGNALS_UID:-") {
		t.Error("compose must pass numeric identity inputs as data, outside shell source")
	}
}

func mustReadInstaller(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(filepath.Dir(standaloneComposePath()), "signals-install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestStandaloneInstallInputs(t *testing.T) {
	dir := filepath.Dir(standaloneComposePath())
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	guide := read("INSTALL.md")
	if lines := strings.Count(guide, "\n"); lines > 100 {
		t.Errorf("standard installation has %d lines", lines)
	}
	for _, required := range []string{"pg_monitor", "SELECT, PROCESS", "docker compose --profile init run --rm exchange-init", "docker compose up -d", "docker compose --profile check run --rm reader", "collectors_success", "tls: false"} {
		if !strings.Contains(guide, required) {
			t.Errorf("missing %q", required)
		}
	}
	var cfg struct {
		Databases []struct{ Name, Engine, Host, Username string }
	}
	if err := yaml.Unmarshal([]byte(read("config.yaml")), &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.Databases) != 3 {
		t.Fatal("standard example must exercise three targets")
	}
	for _, d := range cfg.Databases {
		if d.Host == "" || d.Username == "" || !strings.Contains(guide, d.Name) {
			t.Errorf("missing example or credential prompt for %s", d.Name)
		}
	}
	reader := loadStandaloneCompose(t).Services["reader"]
	if len(reader.Volumes) != 1 || !strings.HasSuffix(reader.Volumes[0], ":/in:ro") || len(reader.GroupAdd) != 1 || len(reader.Profiles) != 1 || reader.Profiles[0] != "check" || reader.User == "" || reader.User == "0:0" {
		t.Fatalf("reader must be separate, unprivileged and have only the exchange mounted read-only: %+v", reader)
	}
}
