package tests

import (
	"os"
	"os/exec"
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
	for _, src := range []string{"./config.yaml:/input/config.yaml:ro", "./ca:/input/ca:ro", "signals-config:/provision/config"} {
		if !strings.Contains(strings.Join(svc.Volumes, " "), src) {
			t.Errorf("init missing %s", src)
		}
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
		"signals-config:/etc/signals:ro",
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
		if v == "signals-exchange:/srv/signals/exchange" {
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
	for _, bad := range []string{"UID", "GID", "10001", "23001", "chown", "chmod", "chgrp", "setfacl"} {
		if strings.Contains(guide+read(".env.example"), bad) {
			t.Errorf("standard path requires identity knowledge: %s", bad)
		}
	}
	if !strings.Contains(guide, "signalsctl doctor") {
		t.Error("missing preflight")
	}
	if lines := strings.Count(guide, "\n"); lines > 100 {
		t.Errorf("standard installation has %d lines", lines)
	}
	for _, required := range []string{"pg_monitor", "SELECT, PROCESS", "docker compose --profile init run --rm exchange-init", "docker compose up -d", "docker compose --profile check run --rm reader", "collectors_success", "tls: false"} {
		if !strings.Contains(guide, required) {
			t.Errorf("missing %q", required)
		}
	}
	var cfg struct {
		Defaults struct {
			CollectionInterval string `yaml:"collection_interval"`
		}
		Databases []struct{ Name, Engine, Host, Username string }
	}
	if err := yaml.Unmarshal([]byte(read("config.yaml")), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Defaults.CollectionInterval != "1h" || !strings.Contains(guide, "collection_interval: "+cfg.Defaults.CollectionInterval) || strings.Contains(guide, "collection_interval: 1m") {
		t.Error("the guide must keep the shipped hourly cadence for the startup collection")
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

// The default project must never interpolate a host path or private volume
// into the exchange. Binds are an explicit, typed overlay (RID-R008).
func TestStandaloneExchangeIsSeparate(t *testing.T) {
	cf := loadStandaloneCompose(t)
	for name, service := range cf.Services {
		for _, v := range service.Volumes {
			if strings.Contains(v, "EXCHANGE_SOURCE") {
				t.Errorf("%s: an environment edit can redirect the exchange to / or signals-data", name)
			}
		}
	}
}

// Exercise actual cleanup ordering with only fake Docker and sudo functions.
// A refusal on a host with existing fixtures must never tear them down.
func TestInstallerPristineRefusal(t *testing.T) {
	src, err := os.ReadFile("../scripts/release-gates/ci-infra/installer-e2e.sh")
	if err != nil {
		t.Fatal(err)
	}
	_, body, ok := strings.Cut(string(src), "readonly PG1_PORT=")
	if !ok {
		t.Fatal("no fixture entry point")
	}
	for _, fixture := range []string{"signals-data", "sie2e-plain_signals-config", "sie2e-plain_signals-exchange", "sie2e-db-mysql", "sie2e-plain", "signals"} {
		t.Run(fixture, func(t *testing.T) {
			const mocks = `set -eu
hostname() { echo 127.0.0.1; }
mktemp() { echo "$TMPDIR"; }
sudo() { echo MUTATION; }
docker() {
  case "$*" in
    "image inspect "*) return 0;;
    "volume inspect "*) [ "$3" = "$FIXTURE" ];;
    "volume ls"*|"ps "*|"network ls"*) echo "$FIXTURE";;
    *) echo MUTATION >> "$TMPDIR/mutated";;
  esac
}
IMAGE=fixture
readonly PG1_PORT=`
			dir := t.TempDir()
			script := filepath.Join(dir, "mock.sh")
			if err := os.WriteFile(script, []byte(mocks+body), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("bash", script)
			cmd.Env = append(os.Environ(), "TMPDIR="+dir, "FIXTURE="+fixture)
			out, err := cmd.CombinedOutput()
			_, mutation := os.Stat(filepath.Join(dir, "mutated"))
			if err == nil || !os.IsNotExist(mutation) || !strings.Contains(string(out), "non-pristine") {
				t.Fatalf("unsafe refusal, mutation stat %v, output %s", mutation, out)
			}
		})
	}
}

// TC-RID-Guide. Different folders with the same basename would otherwise
// share Compose volumes. An interrupted installation must not lose its .env.
func TestStandaloneProjectIsolation(t *testing.T) {
	guide, err := os.ReadFile(filepath.Join(filepath.Dir(standaloneComposePath()), "INSTALL.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, tail, ok := strings.Cut(string(guide), "```bash\n")
	if !ok {
		t.Fatal("setup missing")
	}
	setup, _, _ := strings.Cut(tail, "\n```")
	projects := map[string]bool{}
	for _, parent := range []string{"a", "b"} {
		dir := filepath.Join(t.TempDir(), parent, "signals")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".env.example"), []byte("SIGNALS_UID=10001\n"), 0600); err != nil {
			t.Fatal(err)
		}
		execute := func() ([]byte, error) {
			cmd := exec.Command("bash", "-c", "sha256sum() { return 0; }\n"+setup+"\nprintf '%s' \"${COMPOSE_PROJECT_NAME:-}\"")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "COMPOSE_PROJECT_NAME=existing-installation")
			return cmd.CombinedOutput()
		}
		out, err := execute()
		if err != nil {
			t.Fatalf("%s: %v", out, err)
		}
		current := func() string {
			b, err := os.ReadFile(filepath.Join(dir, ".env"))
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
		env := current()
		_, project, found := strings.Cut(env, "COMPOSE_PROJECT_NAME=signals-")
		if len(out) > 0 || !found || len(strings.TrimSpace(project)) != 32 || projects[project] {
			t.Errorf("missing or reused project, inherited %q", out)
		}
		projects[project] = true
		if _, err := execute(); err == nil || current() != env {
			t.Error("repeat setup overwrote existing installation")
		}
	}
}

// RID-R008 (#1031). The operational installation lives in the standalone
// kit. Broken older entry points must not send customers to another recipe.
func TestStandaloneComposeEntryPoints(t *testing.T) {
	for _, file := range []string{"README.md", "examples/README.md", "docs/install/docker-compose.md"} {
		b, err := os.ReadFile(filepath.Join("..", file))
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Dir(filepath.FromSlash(file))
		link, err := filepath.Rel(dir, filepath.Join("deploy", "standalone", "INSTALL.md"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), "]("+filepath.ToSlash(link)+")") {
			t.Errorf("%s must link to the standalone guide", file)
		}
		for _, stale := range []string{"v2.0.0-beta.4/examples/", "YOUR_MONITOR_PASSWORD", "pg_primary_password", "mysql_orders_password", "PG_PASSWORD=your_password"} {
			if strings.Contains(string(b), stale) {
				t.Errorf("%s has an obsolete installation step %q", file, stale)
			}
		}
	}
	for _, tc := range []struct{ file, service string }{
		{"docker-compose.prod.yml", "signals"}, {"docker-compose.multi-instance.yml", "signals2"},
	} {
		b, err := os.ReadFile(filepath.Join("..", "examples", tc.file))
		if err != nil {
			t.Fatal(err)
		}
		var cf composeFile
		if err := yaml.Unmarshal(b, &cf); err != nil {
			t.Fatal(err)
		}
		ref := cf.Services[tc.service].Image
		// Published index verified against the existing Beta5 tag on 2026-12-14.
		const published = "ghcr.io/elevarq/signals@sha256:2a53a42fed2432ef80dbc82d786e8d3a6326a80f70e9a0c79a38ca0b5688fbfe"
		if ref != "${SIGNALS_IMAGE:-"+published+"}" {
			t.Errorf("%s must accept the qualified image with a published digest as fallback, got %q", tc.file, ref)
		}
	}
}

// A local trial must never inherit the advanced example's project, its
// SQLite volume or a caller-selected teardown target (#1031).
func TestComposeTrialIsolation(t *testing.T) {
	read := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join("..", path))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	var demo struct {
		Name     string                    `yaml:"name"`
		Services map[string]composeService `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(read("examples/docker-compose.yml")), &demo); err != nil {
		t.Fatal(err)
	}
	if demo.Name != "signals-demo" || !strings.Contains(strings.Join(demo.Services["signals"].Volumes, " "), "demo-data:/data") {
		t.Error("demo must have a dedicated project and store")
	}
	for _, service := range []string{"signals", "postgres"} {
		ports := demo.Services[service].Ports
		if len(ports) != 1 || !strings.HasPrefix(ports[0], "127.0.0.1:") {
			t.Errorf("%s must only publish on loopback", service)
		}
	}
	for _, file := range []string{"README.md", "examples/README.md", "examples/local-snapshot.sh", "examples/docker-compose.yml"} {
		s := read(file)
		if !strings.Contains(s, "docker compose -p signals-demo -f ") || strings.Contains(s, "docker compose -f examples/docker-compose.yml") {
			t.Errorf("trial must override inherited project in %s", file)
		}
	}
	doc := read("docs/install/docker-compose.md")
	for _, path := range []string{"./signals.prod.yaml", "/etc/signals/signals.yaml", "/run/secrets/pg_password", "/run/secrets/api_token"} {
		if !strings.Contains(doc, "test -f "+path) {
			t.Errorf("missing regular-file check for %s", path)
		}
	}
}
