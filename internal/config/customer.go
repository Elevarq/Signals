package config

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Customer configuration facade (customer-config-facade.md, Elevarq/Signals
// #1014/#1015). `config.yaml` is the entire customer-facing configuration
// surface for a standalone deployment: the customer configures THEIR databases,
// CA, and shared-storage directory; Signals manages ITS internals (store path,
// ports, runtime uid, secret mounts) invisibly. The facade is a front-end loader
// that parses `config.yaml` DIRECTLY into the in-memory Config — it never writes
// a generated signals.yaml or any resolved-config file to disk (INV-CCF-03). The
// advanced signals.yaml path (Appendix B) is unchanged.

// CustomerConfigBasename is the facade file name. A path whose base name is this
// is parsed as the customer facade; any other name is the advanced signals.yaml
// schema (CCF-R001).
const CustomerConfigBasename = "config.yaml"

// AdvancedConfigBasename is the advanced single-YAML file name.
const AdvancedConfigBasename = "signals.yaml"

// CredentialMountDir is the in-container directory where the host installer
// (customer-install-mechanism.md, #1016) mounts each provisioned credential
// file, named by its reference. The facade maps a target's `credential:`
// reference to `CredentialMountDir/<reference>` as that target's PasswordFile
// (CCF-R004). It is an internal facade<->installer contract, never a
// customer-facing path (INV-CCF-01).
const CredentialMountDir = "/run/signals/credentials"

// customerConfig is the facade schema. It deliberately exposes NO
// container-internal knob (store path, listener, uid, volumes), so strict
// decoding rejects any attempt to set one as an unknown field (CCF-R007,
// INV-CCF-01).
type customerConfig struct {
	Defaults        customerDefaults   `yaml:"defaults"`
	ExportDirectory string             `yaml:"export_directory"`
	ExportMaxFiles  yaml.Node          `yaml:"export_max_files"`
	Databases       []customerDatabase `yaml:"databases"`
}

type customerDefaults struct {
	CAFile             string `yaml:"ca_file"`
	CollectionInterval string `yaml:"collection_interval"`
}

type customerDatabase struct {
	// Label is the preferred spelling of the Workbench-visible target identity
	// (CCF-R011, #1146); Name is the legacy alias kept for pinned packages.
	// Exactly one of the two may be set; identity() resolves the effective value.
	Label    string    `yaml:"label"`
	Name     string    `yaml:"name"`
	Engine   string    `yaml:"engine"`
	Host     string    `yaml:"host"`
	Port     yaml.Node `yaml:"port"`
	Database string    `yaml:"database"`
	Username string    `yaml:"username"`
	// Credential names an installer-provisioned credential; defaults to Name
	// (CCF-R004). Never a secret value (INV-CCF-02).
	Credential string `yaml:"credential"`
	// CAFile overrides defaults.ca_file for this target (CCF-R005).
	CAFile string `yaml:"ca_file"`
	// TLS opts this target out of TLS when EXPLICITLY false (CCF-R009, #1028):
	// the connection is UNENCRYPTED (sslmode=disable, never negotiating TLS),
	// permitted in every environment including prod, and always accompanied by
	// a non-blocking security warning. An omitted value and an
	// explicit `tls: true` are both the secure verify-full default; nothing in
	// between is expressible. Contradicts a per-target ca_file (hard error).
	TLS yaml.Node `yaml:"tls"`

	// Advanced authentication passthrough (optional). When any of these is set,
	// that auth method is used and the `credential:` default does not apply
	// (CCF-R004). These map 1:1 onto the existing in-memory credential model.
	AuthMethod                   string `yaml:"auth_method"`
	PasswordEnv                  string `yaml:"password_env"`
	SecretRef                    string `yaml:"secret_ref"`
	SecretJSONKey                string `yaml:"secret_json_key"`
	MaxCacheTTL                  string `yaml:"max_cache_ttl"`
	Region                       string `yaml:"region"`
	AzureClientID                string `yaml:"azure_client_id"`
	GCPImpersonateServiceAccount string `yaml:"gcp_impersonate_service_account"`
	SSLCert                      string `yaml:"sslcert"`
	SSLKey                       string `yaml:"sslkey"`
}

// endpoint validates the YAML scalars before conversion. Decoding straight
// into int truncates floating point values, and a bool also accepts YAML 1.1
// strings such as "off". Neither coercion may change the connection.
// identity returns the effective Workbench-visible label (CCF-R011): the
// preferred `label` key, or the legacy `name` alias. Both-set is rejected in
// validateCustomer before any use.
func (d customerDatabase) identity() string {
	if strings.TrimSpace(d.Label) != "" {
		return d.Label
	}
	return d.Name
}

func (d customerDatabase) endpoint() (port int, tlsDisabled bool, err error) {
	p := &d.Port
	if p.Kind == yaml.AliasNode {
		p = p.Alias
	}
	if p.Kind != 0 {
		n, parseErr := strconv.ParseUint(p.Value, 10, 16)
		if p.Kind != yaml.ScalarNode || p.ShortTag() != "!!int" || parseErr != nil {
			return 0, false, fmt.Errorf("config.yaml line %d: database %q port must be a decimal integer in 1–65535 or 0 for the engine default", d.Port.Line, d.identity())
		}
		port = int(n)
	}
	f := &d.TLS
	if f.Kind == yaml.AliasNode {
		f = f.Alias
	}
	if f.Kind != 0 {
		if f.Kind != yaml.ScalarNode || f.ShortTag() != "!!bool" || (!strings.EqualFold(f.Value, "true") && !strings.EqualFold(f.Value, "false")) {
			return 0, false, fmt.Errorf("config.yaml line %d: database %q tls must be true or false", d.TLS.Line, d.identity())
		}
		tlsDisabled = strings.EqualFold(f.Value, "false")
	}
	return port, tlsDisabled, nil
}

// hasAdvancedAuth reports whether the target supplies an explicit credential
// source other than the installer-provisioned credential file, so the
// `credential:` name default is not applied (CCF-R004).
func (d customerDatabase) hasAdvancedAuth() bool {
	return d.AuthMethod != "" || d.PasswordEnv != "" || d.SecretRef != "" ||
		d.SSLCert != "" || d.SSLKey != ""
}

// ResolveConfigPath exposes the daemon's CCF-R001 discovery to CLI tooling
// (signalsctl doctor/connect, #1178) so every consumer resolves the
// configuration identically. An empty result with a nil error means no file
// was found; a non-nil error means the discovery was ambiguous.
func ResolveConfigPath(path string) (string, error) {
	return resolveConfigPath(path)
}

// resolveConfigPath implements the deterministic discovery and precedence of
// CCF-R001. An explicit path is used as-is. Otherwise discovery prefers
// /etc/signals/config.yaml then ./config.yaml, falling back to the advanced
// /etc/signals/signals.yaml then ./signals.yaml; a config.yaml and signals.yaml
// in the SAME directory is a fail-loud ambiguity. A returned empty path means no
// file was found (defaults only), preserving the pre-facade behavior.
//
// NOTE: whether a loaded file is the customer facade or the advanced schema is
// decided by CONTENT (isFacadeContent), not by file name — a config.yaml may
// legitimately hold either schema, and advanced configs named config.yaml must
// keep working.
func resolveConfigPath(path string) (resolved string, err error) {
	if path != "" {
		return path, nil
	}
	dirs := []string{"/etc/signals", "."}
	for _, dir := range dirs {
		cPath := filepath.Join(dir, CustomerConfigBasename)
		sPath := filepath.Join(dir, AdvancedConfigBasename)
		if fileExists(cPath) && fileExists(sPath) {
			return "", fmt.Errorf("ambiguous configuration: both %s and %s exist in %s; "+
				"keep exactly one, or select with --config", CustomerConfigBasename, AdvancedConfigBasename, dir)
		}
	}
	for _, dir := range dirs {
		if p := filepath.Join(dir, CustomerConfigBasename); fileExists(p) {
			return p, nil
		}
	}
	for _, dir := range dirs {
		if p := filepath.Join(dir, AdvancedConfigBasename); fileExists(p) {
			return p, nil
		}
	}
	return "", nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// isFacadeContent reports whether a YAML document is the customer facade rather
// than the advanced signals.yaml schema. Detection is by content and is
// deterministic: the two schemas have disjoint top-level keys — the facade has
// `databases:` (and never `targets:`/`signals:`), while the advanced schema has
// `targets:`/`signals:` (and never `databases:`). A document carrying a
// top-level `databases:` key is the facade. Anything else (including an empty or
// malformed document) is routed to the advanced loader, which reports a precise
// error. This keeps advanced configs that happen to be named config.yaml working.
func isFacadeContent(data []byte) bool {
	var top map[string]yaml.Node
	if err := yaml.Unmarshal(data, &top); err != nil {
		return false
	}
	_, hasDatabases := top["databases"]
	return hasDatabases
}

// The YAML decoder can quote a supplied scalar in an error. Report only the
// location and unknown field, since the same errors reach stderr and logs.
var yamlLocation = regexp.MustCompile(`(?m)^(?:yaml: |  )?line ([0-9]+): (?:field ([A-Za-z0-9_.-]+) not found in type )?`)

func customerYAMLError(err error) error {
	m := yamlLocation.FindStringSubmatch(err.Error())
	if m == nil {
		return fmt.Errorf("config.yaml: invalid YAML, expected one customer configuration document")
	}
	if m[2] != "" {
		return fmt.Errorf("config.yaml line %s: unknown field %q", m[1], m[2])
	}
	return fmt.Errorf("config.yaml line %s: check YAML syntax, field types and duplicate keys", m[1])
}

// loadCustomerConfig parses a customer config.yaml into the in-memory Config
// (CCF-R002). It strict-decodes (fail-loud on unknown/misspelled fields,
// CCF-R006), validates required fields naming the offending target (CCF-R006),
// and translates each database into an engine-aware TargetConfig (CCF-R003..R005).
// Engine-aware port defaults, env overrides, and duration parsing are applied by
// the common Load tail, exactly as for the advanced path.
func loadCustomerConfig(data []byte) (Config, error) {
	cfg := DefaultConfig()

	var cc customerConfig
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	if err := dec.Decode(&cc); err != nil {
		return cfg, customerYAMLError(err)
	}
	if err := dec.Decode(&yaml.Node{}); err != io.EOF {
		return cfg, fmt.Errorf("config.yaml: expected exactly one YAML document, remove trailing documents or invalid YAML")
	}

	if err := validateCustomer(cc); err != nil {
		return cfg, err
	}

	// defaults.collection_interval -> poll cadence (facade default 1h, CCF schema).
	if ci := strings.TrimSpace(cc.Defaults.CollectionInterval); ci != "" {
		cfg.Signals.PollIntervalS = ci
	} else {
		cfg.Signals.PollIntervalS = "1h"
	}
	// export_directory -> scheduled export destination. A non-empty dest enables
	// the per-cycle push (ScheduledExportEnabled), the customer-facing intent.
	cfg.Signals.ExportDest = cc.ExportDirectory
	// CCF-R010. Decoding directly into int silently truncates YAML floats.
	// A fractional count must never select a more aggressive pruning policy.
	if field := cc.ExportMaxFiles; field.Kind != 0 {
		n, err := strconv.Atoi(field.Value)
		if field.ShortTag() != "!!int" || err != nil || n < 0 {
			return cfg, fmt.Errorf("config.yaml: export_max_files must be a nonnegative integer (0 keeps all ZIPs)")
		}
		cfg.Signals.ExportMaxFiles = n
	}

	cfg.Targets = make([]TargetConfig, 0, len(cc.Databases))
	for _, d := range cc.Databases {
		// CCF-R009 (#1028): explicit per-target TLS opt-out. tls: false with a
		// per-target ca_file is a fail-loud contradiction (a CA has no effect
		// on an unencrypted connection); a GLOBAL defaults.ca_file is not — it
		// simply does not apply to the opted-out target, so mixed TLS and
		// non-TLS targets coexist in one config.yaml.
		port, tlsDisabled, err := d.endpoint()
		if err != nil {
			return cfg, err
		}
		if tlsDisabled && strings.TrimSpace(d.CAFile) != "" {
			return cfg, fmt.Errorf("config.yaml: database %q sets both tls: false and ca_file — contradictory: "+
				"tls: false is an unencrypted connection, so a CA cannot apply; remove one of the two", d.identity())
		}
		// Same contradiction class for TLS-dependent auth: an mTLS client
		// certificate is presented INSIDE the TLS handshake, so it cannot ride
		// an unencrypted connection. Fail loud naming `tls` (the knob the
		// customer actually set) — the downstream FC-MTLS-004 error names
		// sslmode, which a facade customer never sees.
		if tlsDisabled && (d.AuthMethod == AuthMethodMTLS || d.SSLCert != "" || d.SSLKey != "") {
			return cfg, fmt.Errorf("config.yaml: database %q sets tls: false together with mTLS client-certificate auth — contradictory: "+
				"the client certificate is presented inside the TLS handshake; remove tls: false or use a different auth method", d.identity())
		}

		t := TargetConfig{
			Name:    d.identity(),
			Host:    d.Host,
			Port:    port,
			DBName:  d.Database,
			User:    d.Username,
			Engine:  d.Engine,
			Enabled: true,
			// CCF-R005 / INV-CCF-04: the facade default verifies the full chain
			// and the server hostname. The ONLY departure is the explicit
			// per-target `tls: false` opt-out below (CCF-R009); no other weak
			// sslmode is ever set and nothing in between is expressible.
			SSLMode: "verify-full",
			// Advanced auth passthrough (unchanged in-memory model).
			AuthMethod:                   d.AuthMethod,
			PasswordEnv:                  d.PasswordEnv,
			SecretRef:                    d.SecretRef,
			SecretJSONKey:                d.SecretJSONKey,
			MaxCacheTTLS:                 d.MaxCacheTTL,
			Region:                       d.Region,
			AzureClientID:                d.AzureClientID,
			GCPImpersonateServiceAccount: d.GCPImpersonateServiceAccount,
			SSLCert:                      d.SSLCert,
			SSLKey:                       d.SSLKey,
		}

		// CCF-R009 (#1028): the explicit opt-out maps to sslmode=disable plus
		// the facade-only marker (ValidateStrict warns; ValidateProdTLS
		// permits exactly this combination in every environment). No CA is
		// carried — on an unencrypted connection it would be meaningless, and
		// it must never flip an engine path back into a verifying TLS mode.
		if tlsDisabled {
			t.SSLMode = "disable"
			t.TLSExplicitlyDisabled = true
		} else if ca := strings.TrimSpace(d.CAFile); ca != "" {
			// CCF-R005: per-target ca_file overrides the global default.
			t.SSLRootCertFile = ca
		} else {
			t.SSLRootCertFile = strings.TrimSpace(cc.Defaults.CAFile)
		}

		// CCF-R004: with no advanced auth, the credential reference defaults to the
		// target name and resolves to the installer-provisioned password file. The
		// facade stores only the reference path, never a secret value (INV-CCF-02).
		if !d.hasAdvancedAuth() {
			ref := d.Credential
			if ref == "" {
				ref = d.identity()
			}
			t.PasswordFile = filepath.Join(CredentialMountDir, ref)
		}

		cfg.Targets = append(cfg.Targets, t)
	}

	if err := validateCustomerMounts(cfg); err != nil {
		return DefaultConfig(), err
	}
	return cfg, nil
}

// CCF-R007. Compose can silently replace a mount at an identical target.
// Nested mounts can also expose private files in a writable exchange.
// Compare container paths, without following symlinks on the planning host.
func validateCustomerMounts(cfg Config) error {
	const configDir = "/etc/signals"
	store := filepath.Dir(cfg.Database.Path)
	exchange := customerMountPath(cfg.Signals.ExportDest)
	if overlapsMount(exchange, store, CredentialMountDir, configDir) {
		return fmt.Errorf("config.yaml: export_directory overlaps private storage, credentials or configuration, choose a separate directory such as /srv/signals/exchange")
	}
	for _, t := range cfg.Targets {
		if t.SSLRootCertFile == "" {
			continue
		}
		ca := customerMountPath(t.SSLRootCertFile)
		if overlapsMount(ca, store, CredentialMountDir, configDir+"/"+CustomerConfigBasename, configDir+"/"+AdvancedConfigBasename, exchange) {
			return fmt.Errorf("config.yaml: database %q ca_file overlaps private storage, credentials, configuration files or export_directory, choose a separate CA file", t.Name)
		}
	}
	return nil
}

func customerMountPath(p string) string {
	p = filepath.Clean(p)
	// The image links /var/run to /run.
	if p == "/var/run" || strings.HasPrefix(p, "/var/run/") {
		return strings.TrimPrefix(p, "/var")
	}
	return p
}

func overlapsMount(p string, mounts ...string) bool {
	for _, m := range mounts {
		if p == m || p == "/" || m == "/" || strings.HasPrefix(p, m+"/") || strings.HasPrefix(m, p+"/") {
			return true
		}
	}
	return false
}

// Validate the original filename before filepath.Join can collapse it.
var credRefPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func validCredentialRef(ref string) bool {
	return ref != "." && !strings.Contains(ref, "..") && credRefPattern.MatchString(ref)
}

// validateCustomer enforces the facade's required-field rules, naming the
// offending target so the error is actionable (CCF-R006). Engine support,
// engine-aware dbname requirements, and credential-source rules are enforced by
// ValidateStrict over the translated Config, so they are not duplicated here.
func validateCustomer(cc customerConfig) error {
	if strings.TrimSpace(cc.ExportDirectory) == "" {
		return fmt.Errorf("config.yaml: export_directory is required")
	}
	if len(cc.Databases) == 0 {
		return fmt.Errorf("config.yaml: at least one entry under databases is required")
	}
	seen := make(map[string]struct{}, len(cc.Databases))
	for i, d := range cc.Databases {
		// CCF-R011 (#1146): label is the preferred spelling, name the legacy
		// alias for the SAME value (the Workbench-visible label, distinct from
		// 'database', the connection database). Exactly one may be set.
		if strings.TrimSpace(d.Label) != "" && strings.TrimSpace(d.Name) != "" {
			return fmt.Errorf("config.yaml: databases[%d] sets both 'label' (%q) and 'name' (%q) — they are the same setting, the label shown in Workbench (distinct from 'database', the database to connect to); set 'label' and drop 'name'", i, d.Label, d.Name)
		}
		idKey := "name"
		if strings.TrimSpace(d.Label) != "" {
			idKey = "label"
		}
		id := d.identity()
		where := id
		if where == "" {
			where = fmt.Sprintf("databases[%d]", i)
		}
		if strings.TrimSpace(id) == "" {
			return fmt.Errorf("config.yaml: %s is missing the required field 'label' (or its legacy alias 'name')", where)
		}
		if !validCredentialRef(id) {
			return fmt.Errorf("config.yaml: databases[%d].%s must match [A-Za-z0-9._-]+ and must not be . or contain two consecutive dots", i, idKey)
		}
		if d.Credential != "" && !validCredentialRef(d.Credential) {
			return fmt.Errorf("config.yaml: database %q credential must match [A-Za-z0-9._-]+ and must not be . or contain two consecutive dots", id)
		}
		if _, dup := seen[id]; dup {
			return fmt.Errorf("config.yaml: duplicate database label %q (labels and legacy names share one namespace)", id)
		}
		seen[id] = struct{}{}
		if strings.TrimSpace(d.Engine) == "" {
			return fmt.Errorf("config.yaml: database %q is missing the required field 'engine'", where)
		}
		if strings.TrimSpace(d.Host) == "" {
			return fmt.Errorf("config.yaml: database %q is missing the required field 'host'", where)
		}
		if strings.TrimSpace(d.Username) == "" {
			return fmt.Errorf("config.yaml: database %q is missing the required field 'username'", where)
		}
	}
	return nil
}
