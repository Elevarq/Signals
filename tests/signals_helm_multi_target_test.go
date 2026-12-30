package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elevarq/signals/internal/config"
)

// #347 — the chart renders multiple PostgreSQL targets from a
// `.Values.targets` list, so one Signals install can monitor several
// databases (e.g. primary + replica + analytics). The single
// `.Values.target` block is preserved unchanged for back-compat.
// Spec: specifications/helm_multi_target.md.

// HMT-R001/HMT-R002 — every list entry renders, with field-name
// translation (authMethod -> auth_method, sslRootCertFile ->
// sslrootcert_file).
func TestHelm_MultiTarget_RendersEachEntry(t *testing.T) {
	out := renderHelm(t,
		"targets[0].name=replica",
		"targets[0].host=replica.example",
		"targets[0].sslmode=verify-full",
		"targets[0].authMethod=aws_rds_iam",
		"targets[0].region=us-east-1",
		"targets[0].sslRootCertFile=/etc/signals/server-ca.crt",
		"targets[1].name=analytics",
		"targets[1].host=analytics.example",
		"targets[1].sslmode=verify-full",
		"targets[1].authMethod=secret_store",
		"targets[1].secretRef=arn:aws:secretsmanager:us-east-1:1:secret:analytics",
	)

	for _, want := range []string{
		"targets:",
		"- name: replica",
		"host: replica.example",
		"auth_method: aws_rds_iam",
		"region: us-east-1",
		"sslrootcert_file: /etc/signals/server-ca.crt",
		"- name: analytics",
		"host: analytics.example",
		"auth_method: secret_store",
		"secret_ref: arn:aws:secretsmanager:us-east-1:1:secret:analytics",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("multi-target render missing %q:\n%s", want, out)
		}
	}
}

// HMT-R003 — when both the single target and the list are set, the
// `default` entry renders first, then the list entries.
func TestHelm_MultiTarget_DefaultPlusList(t *testing.T) {
	out := renderHelm(t,
		"target.host=primary.example",
		"targets[0].name=replica",
		"targets[0].host=replica.example",
	)
	if !strings.Contains(out, "- name: default") {
		t.Errorf("single target `default` entry missing when both set:\n%s", out)
	}
	if !strings.Contains(out, "- name: replica") {
		t.Errorf("list entry `replica` missing when both set:\n%s", out)
	}
	di := strings.Index(out, "- name: default")
	ri := strings.Index(out, "- name: replica")
	if di < 0 || ri < 0 || di > ri {
		t.Errorf("expected `default` to render before `replica` (default=%d replica=%d)", di, ri)
	}
}

// HMT-R006 — a list entry's file/env password source renders.
func TestHelm_MultiTarget_PasswordFileAndEnv(t *testing.T) {
	out := renderHelm(t,
		"targets[0].name=pw",
		"targets[0].host=pw.example",
		"targets[0].passwordFile=/etc/signals/pg_password",
		"targets[1].name=pwenv",
		"targets[1].host=pwenv.example",
		"targets[1].passwordEnv=PW_ENV",
	)
	for _, want := range []string{
		"password_file: /etc/signals/pg_password",
		"password_env: PW_ENV",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("multi-target password source missing %q:\n%s", want, out)
		}
	}
}

// INV-HMT-01 — with only the single target set (no `targets`), exactly
// one target entry renders and it is the `default` one. Guards the
// byte-stable back-compat path for existing installs.
func TestHelm_SingleTarget_StillOneDefaultEntry(t *testing.T) {
	out := renderHelm(t, "target.host=primary.example")
	if n := strings.Count(configSignalsYAML(out), "- name:"); n != 1 {
		t.Errorf("single-target install rendered %d target entries in signals.yaml, want exactly 1:\n%s", n, out)
	}
	if !strings.Contains(out, "- name: default") {
		t.Errorf("single-target `default` entry missing:\n%s", out)
	}
}

// HMT-R005 — no target and no list -> no `targets:` block in signals.yaml.
func TestHelm_NoTargets_OmitsTargetsBlock(t *testing.T) {
	body := configSignalsYAML(renderHelm(t))
	if strings.Contains(body, "targets:") {
		t.Errorf("no target configured, but signals.yaml has a targets block:\n%s", body)
	}
}

// #976 — the chart renders per-target `engine` for BOTH the single target and
// every list entry, with engine-aware port/dbname defaults, so a non-PostgreSQL
// or heterogeneous install is expressible via Helm. Previously `engine` was
// silently dropped and every Helm-configured target defaulted to PostgreSQL.

// A single non-PostgreSQL target carries its engine, the engine-aware default
// port, and NO PostgreSQL `postgres` dbname (ECONN-R002).
func TestHelm_SingleTarget_EngineRendered(t *testing.T) {
	body := configSignalsYAML(renderHelm(t,
		"target.host=mysql.example",
		"target.engine=mysql",
		"target.sslmode=require",
	))
	for _, want := range []string{"engine: mysql", "port: 3306"} {
		if !strings.Contains(body, want) {
			t.Errorf("single MySQL target render missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "dbname: postgres") {
		t.Errorf("single MySQL target borrowed the PostgreSQL `postgres` dbname (ECONN-R002):\n%s", body)
	}
}

// A heterogeneous list (PostgreSQL + MySQL) carries the correct engine on each
// entry and the engine-aware port, plus the previously-dropped per-target
// fields (secret_json_key, max_cache_ttl, enabled).
func TestHelm_MultiTarget_HeterogeneousEngines(t *testing.T) {
	body := configSignalsYAML(renderHelm(t,
		"targets[0].name=pg1",
		"targets[0].host=pg1.example",
		"targets[0].engine=postgresql",
		"targets[1].name=my1",
		"targets[1].host=my1.example",
		"targets[1].engine=mysql",
		"targets[1].sslmode=verify-full",
		"targets[1].authMethod=secret_store",
		"targets[1].secretRef=arn:aws:secretsmanager:us-east-1:1:secret:x",
		"targets[1].secretJsonKey=password",
		"targets[1].maxCacheTtl=10m",
		"targets[1].enabled=false",
	))
	for _, want := range []string{
		"- name: pg1",
		"engine: postgresql",
		"port: 5432",
		"- name: my1",
		"engine: mysql",
		"port: 3306",
		"secret_json_key: password",
		"max_cache_ttl: 10m",
		"enabled: false",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("heterogeneous multi-target render missing %q:\n%s", want, body)
		}
	}
}

// An unsupported engine FAILS rendering — the chart never silently defaults an
// unknown engine to PostgreSQL (EID-R002). Guarded by values.schema.json (enum)
// and the template `fail`; renderHelmExpectError asserts the render errors.
func TestHelm_Target_UnsupportedEngineFailsRender(t *testing.T) {
	errOut := renderHelmExpectError(t,
		"target.host=x",
		"target.engine=cockroach",
	)
	if !strings.Contains(strings.ToLower(errOut), "engine") &&
		!strings.Contains(strings.ToLower(errOut), "must be one of") {
		t.Errorf("unsupported engine render error did not mention the engine:\n%s", errOut)
	}
}

// #976 FALSE/0/EMPTY PRESERVATION — a Helm `default`/truthiness test treats an
// explicitly-set 0 / "" / false as "unset" and silently substitutes a default,
// which would DROP or OVERRIDE a semantically-valid operator value. These tests
// set each such value and assert it SURVIVES into the rendered signals.yaml
// (and, via the seam test below, through the real config loader).

// enabled: false on a target MUST render `enabled: false` — never be omitted or
// defaulted to true. (Daemon default is enabled=true, so a dropped value would
// silently re-enable a target the operator disabled.)
func TestHelm_Target_EnabledFalsePreserved(t *testing.T) {
	body := configSignalsYAML(renderHelm(t,
		"targets[0].name=off",
		"targets[0].host=off.example",
		"targets[0].enabled=false",
	))
	if !strings.Contains(body, "enabled: false") {
		t.Errorf("explicit enabled: false was dropped/overridden:\n%s", body)
	}
}

// An explicit dbname: "" on a PostgreSQL target means "no implicit database"
// (ECONN-R002). It MUST render `dbname: ""` and MUST NOT be overridden to the
// PostgreSQL `postgres` default — the footgun a bare `{{ .dbname | default
// "postgres" }}` or `{{ if not .dbname }}` would hit.
func TestHelm_Target_ExplicitEmptyDbnamePreservedOnPostgres(t *testing.T) {
	f := writeValues(t, `
targets:
  - name: pgnodb
    host: pg.example
    engine: postgresql
    dbname: ""
`)
	body := configSignalsYAML(renderHelmValues(t, f))
	if !strings.Contains(body, `dbname: ""`) {
		t.Errorf("explicit empty dbname was not rendered as dbname: \"\":\n%s", body)
	}
	// It must NOT have been overridden to the postgres default.
	pg := targetBlock(body, "pgnodb")
	if strings.Contains(pg, "dbname: postgres") {
		t.Errorf("explicit empty dbname on a PostgreSQL target was overridden to `postgres` (false-preservation footgun):\n%s", pg)
	}
}

// An explicitly-set non-default port MUST render verbatim, never be replaced by
// the engine-aware default. (Port 0 is schema-invalid, min 1, so there is no
// valid-0 case at the target level; the general-case guard is a non-default
// explicit value surviving over the default.)
func TestHelm_Target_ExplicitPortPreserved(t *testing.T) {
	body := configSignalsYAML(renderHelm(t,
		"targets[0].name=p",
		"targets[0].host=p.example",
		"targets[0].engine=postgresql",
		"targets[0].port=15432",
	))
	if !strings.Contains(body, "port: 15432") {
		t.Errorf("explicit non-default port was dropped/overridden by the engine default:\n%s", body)
	}
}

// SEAM — render the chart with false/0/empty values set, then load the rendered
// signals.yaml through the REAL config loader (config.Load, strict/KnownFields)
// and assert the loaded TargetConfig preserves each value. This proves the
// surviving YAML is not merely textually present but round-trips through the
// daemon's own parser exactly as the operator set it.
func TestHelm_Target_FalseZeroEmpty_LoadsThroughRealLoader(t *testing.T) {
	f := writeValues(t, `
target:
  host: ""
targets:
  - name: pgnodb
    host: pg.example
    engine: postgresql
    dbname: ""
  - name: "disabled"
    host: disabled.example
    port: 15432
    enabled: false
`)
	body := configSignalsYAML(renderHelmValues(t, f))
	cfg := loadRenderedConfig(t, body)

	byName := map[string]config.TargetConfig{}
	for _, tg := range cfg.Targets {
		byName[tg.Name] = tg
	}

	pgnodb, ok := byName["pgnodb"]
	if !ok {
		t.Fatalf("loader did not surface target pgnodb; loaded %d targets: %+v", len(cfg.Targets), cfg.Targets)
	}
	if pgnodb.DBName != "" {
		t.Errorf("explicit empty dbname did not round-trip: loaded DBName=%q, want \"\"", pgnodb.DBName)
	}
	if pgnodb.EffectiveEngine() != config.EnginePostgreSQL {
		t.Errorf("pgnodb engine round-trip: got %q, want postgresql", pgnodb.EffectiveEngine())
	}

	off, ok := byName["disabled"]
	if !ok {
		t.Fatalf("loader did not surface target disabled")
	}
	if off.Enabled {
		t.Errorf("explicit enabled: false did not round-trip: loaded Enabled=true, want false")
	}
	if off.Port != 15432 {
		t.Errorf("explicit port did not round-trip: loaded Port=%d, want 15432", off.Port)
	}
}

// #976 NEGATIVE CASES — an invalid configuration must FAIL explicitly (at
// render time via the schema/template `fail`, or as a clear loader/validator
// rejection), never silently default. The render-fail cases are covered by
// TestHelm_Target_UnsupportedEngineFailsRender (invalid engine) and
// TestHelm_MTLSMissingCertKeyRejectedBySchema (mtls missing cert/key, schema).
// The two below exercise the loader/validator seam the chart's rendered YAML
// feeds.

// A denylisted / unsupported target field is rejected by the real loader
// (config.Load, KnownFields/CFG-R001), not silently ignored. The chart's
// template only emits known keys, so this guards the contract the chart relies
// on: were a misspelled/unsupported key ever to reach signals.yaml, the daemon
// fails loud rather than running a half-configured target.
func TestHelm_Target_UnknownFieldRejectedByLoader(t *testing.T) {
	bad := `env: dev
targets:
  - name: t1
    host: pg.example
    bogus_field: nope
`
	cfg := loadRenderedConfigExpectError(t, bad)
	if !strings.Contains(cfg, `unknown target field "bogus_field"`) {
		t.Errorf("loader rejection did not name the unsupported field:\n%s", cfg)
	}
}

// An incompatible auth/TLS combination (a token/secret method with an sslmode
// weaker than verify-full, FC006) must be a HARD validation error — never
// silently accepted or downgraded. Rendered through the chart, loaded, and run
// through the real ValidateStrict.
func TestHelm_Target_IncompatibleAuthTLSRejected(t *testing.T) {
	f := writeValues(t, `
targets:
  - name: sec
    host: db.example
    engine: postgresql
    sslmode: require
    authMethod: secret_store
    secretRef: arn:aws:secretsmanager:us-east-1:123456789012:secret:synthetic
`)
	body := configSignalsYAML(renderHelmValues(t, f))
	cfg := loadRenderedConfig(t, body)
	_, err := config.ValidateStrict(cfg)
	if err == nil {
		t.Fatalf("secret_store + sslmode require passed ValidateStrict; FC006 requires verify-full")
	}
	if !strings.Contains(err.Error(), `auth_method "secret_store" requires sslmode=verify-full (got "require")`) {
		t.Errorf("auth/TLS rejection did not require verify-full:\n%v", err)
	}
}

// --- helpers ---------------------------------------------------------------

// writeValues writes a chart values document to a temp file and returns its
// path, for renders that need nested/empty values `--set` cannot express
// cleanly (e.g. an explicit empty string).
func writeValues(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "values.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatalf("write values: %v", err)
	}
	return p
}

// targetBlock returns the lines of the signals.yaml `targets:` list belonging
// to the named target (from its `- name: <n>` line up to the next entry).
func targetBlock(body, name string) string {
	lines := strings.Split(body, "\n")
	var out []string
	in := false
	for _, ln := range lines {
		trimmed := strings.TrimSpace(ln)
		if strings.HasPrefix(trimmed, "- name:") {
			if in {
				break
			}
			in = strings.TrimSpace(strings.TrimPrefix(trimmed, "- name:")) == name
		}
		if in {
			out = append(out, ln)
		}
	}
	return strings.Join(out, "\n")
}

// loadRenderedConfig writes the rendered signals.yaml ConfigMap payload
// (already de-indented by configSignalsYAML's caller) to a temp signals.yaml
// and loads it through the real config.Load (strict KnownFields decode).
func loadRenderedConfig(t *testing.T, signalsYAML string) config.Config {
	t.Helper()
	// Re-indent: configSignalsYAML returns the ConfigMap value with its original
	// 4-space block indent; strip it so the loader sees a top-level document.
	var sb strings.Builder
	for _, ln := range strings.Split(signalsYAML, "\n") {
		sb.WriteString(strings.TrimPrefix(ln, "    "))
		sb.WriteString("\n")
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "signals.yaml")
	if err := os.WriteFile(p, []byte(sb.String()), 0o600); err != nil {
		t.Fatalf("write signals.yaml: %v", err)
	}
	cfg, err := config.Load(p)
	if err != nil {
		t.Fatalf("config.Load of rendered signals.yaml failed: %v\n--- rendered ---\n%s", err, sb.String())
	}
	return cfg
}

// loadRenderedConfigExpectError writes a signals.yaml document and REQUIRES
// config.Load to reject it, returning the error string. Used for negative
// cases (a denylisted/unknown field must fail loud, CFG-R001).
func loadRenderedConfigExpectError(t *testing.T, signalsYAML string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "signals.yaml")
	if err := os.WriteFile(p, []byte(signalsYAML), 0o600); err != nil {
		t.Fatalf("write signals.yaml: %v", err)
	}
	_, err := config.Load(p)
	if err == nil {
		t.Fatalf("config.Load was expected to FAIL but succeeded:\n%s", signalsYAML)
	}
	return err.Error()
}

// configSignalsYAML returns just the ConfigMap's signals.yaml payload so
// assertions on target entries are not confused by `- name:` container /
// volume entries elsewhere in the render.
func configSignalsYAML(out string) string {
	const marker = "signals.yaml: |"
	i := strings.Index(out, marker)
	if i < 0 {
		return ""
	}
	rest := out[i+len(marker):]
	// The block ends at the next resource separator.
	if j := strings.Index(rest, "\n---"); j >= 0 {
		return rest[:j]
	}
	return rest
}
