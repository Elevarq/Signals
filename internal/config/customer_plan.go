package config

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// InstallPlan is the installer-facing introspection of a customer config.yaml
// (customer-install-mechanism.md, Elevarq/Signals #1016). The host installer
// (signals-install.sh) needs to know, derived from the SAME facade loader the
// daemon uses (never re-parsed in shell), which credentials to provision, which
// CA files to validate, and the shared-storage directory to check — so the
// installer and the daemon can never disagree about what a config.yaml means.
type InstallPlan struct {
	// ExportDirectory is the customer shared-storage path to validate writable.
	ExportDirectory string `json:"export_directory"`
	// CredentialRefs are the distinct, sorted credential references that need a
	// provisioned password file (targets using advanced auth are excluded).
	CredentialRefs []string `json:"credential_refs"`
	// CAFiles are the distinct, sorted customer CA file paths to validate
	// readable (empty entries — system-trust targets — are excluded).
	CAFiles []string `json:"ca_files"`
	// Targets is the per-target plan, in config order.
	Targets []InstallPlanTarget `json:"targets"`
}

// InstallPlanTarget is one database's installer-relevant derivation.
type InstallPlanTarget struct {
	Name string `json:"name"`
	// CredentialRef is the provisioned-credential reference for this target, or
	// empty when the target uses an advanced auth method (no password file).
	CredentialRef string `json:"credential_ref,omitempty"`
	// CAFile is the resolved CA path for this target, or empty when the target
	// needs no CA mount — system trust (CCF-R008) or the explicit plaintext
	// opt-out `tls: false` (CCF-R009, which never carries a CA).
	CAFile string `json:"ca_file,omitempty"`
}

// Plan-time input validation (CIM-R009). The plan's strings are consumed by the
// host installer — paths land in generated Docker Compose bind-mount lines and
// credential references become file names in the credentials volume. The plan
// therefore REJECTS, fail-loud and naming the offender, anything outside a
// conservative charset, so no unvalidated string ever reaches Compose
// generation (a newline or colon in a path could otherwise inject Compose
// directives or silently mis-mount) and no reference can escape the
// credentials volume or word-split in shell.
var (
	// installPathPattern: absolute path of letters/digits and . _ / - only.
	// No colon (Docker short mount syntax splits on it regardless of YAML
	// quoting), no whitespace, no control characters, no quotes.
	installPathPattern = regexp.MustCompile(`^/[A-Za-z0-9._/-]*$`)
	// credRefPattern: one path-safe filename token; no separators, no
	// whitespace, so it cannot traverse out of the volume or split in shell.
	credRefPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

func validateInstallPath(kind, path, target string) error {
	if path != "/" && installPathPattern.MatchString(path) && !strings.Contains(path, "..") {
		return nil
	}
	where := ""
	if target != "" {
		where = fmt.Sprintf(" (database %q)", target)
	}
	return fmt.Errorf("config.yaml: %s %q%s must be an absolute path using only letters, digits, and . _ / - (no spaces, colons, or control characters)", kind, path, where)
}

// CustomerInstallPlan parses a customer config.yaml with the facade loader and
// returns the installer's provisioning/validation plan. It derives each target's
// credential reference from the facade's resolved PasswordFile (CredentialMountDir
// / <ref>), so the "credential defaults to the target name" rule (CCF-R004) is
// honored without duplicating it in shell. All plan strings are validated
// (CIM-R009) before being returned to the installer.
func CustomerInstallPlan(data []byte) (InstallPlan, error) {
	cfg, err := loadCustomerConfig(data)
	if err != nil {
		return InstallPlan{}, err
	}

	plan := InstallPlan{ExportDirectory: cfg.Signals.ExportDest}
	if err := validateInstallPath("export_directory", plan.ExportDirectory, ""); err != nil {
		return InstallPlan{}, err
	}

	credSet := make(map[string]struct{})
	caSet := make(map[string]struct{})

	mountPrefix := CredentialMountDir + "/"
	for _, t := range cfg.Targets {
		pt := InstallPlanTarget{Name: t.Name, CAFile: t.SSLRootCertFile}
		if t.PasswordFile != "" {
			ref, ok := strings.CutPrefix(t.PasswordFile, mountPrefix)
			if !ok || ref == "" {
				// A facade-resolved password file that does not sit directly under
				// the credential mount (e.g. a traversal-shaped name cleaned by
				// filepath.Join) must fail loud, never be silently skipped.
				return InstallPlan{}, fmt.Errorf("config.yaml: database %q resolves to credential file %q outside %s — use a credential name matching [A-Za-z0-9._-]+", t.Name, t.PasswordFile, CredentialMountDir)
			}
			if !credRefPattern.MatchString(ref) {
				return InstallPlan{}, fmt.Errorf("config.yaml: database %q: credential reference %q must match [A-Za-z0-9._-]+ (no spaces or path separators)", t.Name, ref)
			}
			pt.CredentialRef = ref
			credSet[ref] = struct{}{}
		}
		if t.SSLRootCertFile != "" {
			if err := validateInstallPath("ca_file", t.SSLRootCertFile, t.Name); err != nil {
				return InstallPlan{}, err
			}
			caSet[t.SSLRootCertFile] = struct{}{}
		}
		plan.Targets = append(plan.Targets, pt)
	}

	plan.CredentialRefs = sortedKeys(credSet)
	plan.CAFiles = sortedKeys(caSet)
	return plan, nil
}

func sortedKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
