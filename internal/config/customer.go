package config

import (
	"fmt"
	"os"
	"path/filepath"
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
	Databases       []customerDatabase `yaml:"databases"`
}

type customerDefaults struct {
	CAFile             string `yaml:"ca_file"`
	CollectionInterval string `yaml:"collection_interval"`
}

type customerDatabase struct {
	Name     string `yaml:"name"`
	Engine   string `yaml:"engine"`
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	Database string `yaml:"database"`
	Username string `yaml:"username"`
	// Credential names an installer-provisioned credential; defaults to Name
	// (CCF-R004). Never a secret value (INV-CCF-02).
	Credential string `yaml:"credential"`
	// CAFile overrides defaults.ca_file for this target (CCF-R005).
	CAFile string `yaml:"ca_file"`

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

// hasAdvancedAuth reports whether the target supplies an explicit credential
// source other than the installer-provisioned credential file, so the
// `credential:` name default is not applied (CCF-R004).
func (d customerDatabase) hasAdvancedAuth() bool {
	return d.AuthMethod != "" || d.PasswordEnv != "" || d.SecretRef != "" ||
		d.SSLCert != "" || d.SSLKey != ""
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
		return cfg, fmt.Errorf("parse config.yaml: %w — reject unknown/misspelled fields; "+
			"the customer schema is specifications/customer-config-facade.md", err)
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

	cfg.Targets = make([]TargetConfig, 0, len(cc.Databases))
	for _, d := range cc.Databases {
		t := TargetConfig{
			Name:    d.Name,
			Host:    d.Host,
			Port:    d.Port,
			DBName:  d.Database,
			User:    d.Username,
			Engine:  d.Engine,
			Enabled: true,
			// CCF-R005 / INV-CCF-04: the facade always verifies the full chain and
			// the server hostname; it never sets a weak sslmode.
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

		// CCF-R005: per-target ca_file overrides the global default.
		if ca := strings.TrimSpace(d.CAFile); ca != "" {
			t.SSLRootCertFile = ca
		} else {
			t.SSLRootCertFile = strings.TrimSpace(cc.Defaults.CAFile)
		}

		// CCF-R004: with no advanced auth, the credential reference defaults to the
		// target name and resolves to the installer-provisioned password file. The
		// facade stores only the reference path, never a secret value (INV-CCF-02).
		if !d.hasAdvancedAuth() {
			ref := strings.TrimSpace(d.Credential)
			if ref == "" {
				ref = d.Name
			}
			t.PasswordFile = filepath.Join(CredentialMountDir, ref)
		}

		cfg.Targets = append(cfg.Targets, t)
	}

	return cfg, nil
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
		where := d.Name
		if where == "" {
			where = fmt.Sprintf("databases[%d]", i)
		}
		if strings.TrimSpace(d.Name) == "" {
			return fmt.Errorf("config.yaml: %s is missing the required field 'name'", where)
		}
		if _, dup := seen[d.Name]; dup {
			return fmt.Errorf("config.yaml: duplicate database name %q", d.Name)
		}
		seen[d.Name] = struct{}{}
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
