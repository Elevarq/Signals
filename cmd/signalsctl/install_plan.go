package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/elevarq/signals/internal/config"
)

// shellSingleQuote renders s as a safe POSIX single-quoted word so the install
// plan can be `eval`-ed by signals-install.sh without any injection risk from a
// customer-chosen path or credential name. The only character needing care
// inside single quotes is the single quote itself: close, escaped-quote, reopen.
func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// printInstallPlanCmd is the `signalsctl print-install-plan` subcommand
// (customer-install-mechanism.md, CIM; #1016). It reads a customer config.yaml
// and prints — as JSON on stdout — the installer's provisioning/validation plan
// (credential references to provision, CA files to validate, shared-storage
// directory). The host installer (signals-install.sh) runs this through the
// published image so it reuses the facade loader instead of parsing YAML in
// shell. It prints no secret value; it only names what must be provisioned.
func printInstallPlanCmd() *cobra.Command {
	var (
		configPath string
		format     string
	)
	cmd := &cobra.Command{
		Use:   "print-install-plan",
		Short: "Print the installer plan derived from a customer config.yaml",
		Long: "Parse a customer config.yaml with the same loader the daemon uses and\n" +
			"print the installer plan: the credential references to provision\n" +
			"(credential defaults to the database name), the CA files to validate\n" +
			"readable, and the shared-storage export_directory. No secret value is\n" +
			"read or printed. --format json (default) or sh (eval-able, safely\n" +
			"single-quoted). Spec: customer-install-mechanism.md (#1016).",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			data, err := os.ReadFile(configPath)
			if err != nil {
				return fmt.Errorf("read %s: %w", configPath, err)
			}
			plan, err := config.CustomerInstallPlan(data)
			if err != nil {
				return err
			}
			switch format {
			case "json":
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(plan)
			case "sh":
				w := cmd.OutOrStdout()
				lines := []string{
					"SIGNALS_PLAN_EXPORT_DIRECTORY=" + shellSingleQuote(plan.ExportDirectory),
					"SIGNALS_PLAN_CREDENTIAL_REFS=" + shellSingleQuote(strings.Join(plan.CredentialRefs, " ")),
					"SIGNALS_PLAN_CA_FILES=" + shellSingleQuote(strings.Join(plan.CAFiles, " ")),
				}
				for _, line := range lines {
					if _, err := fmt.Fprintln(w, line); err != nil {
						return err
					}
				}
				return nil
			default:
				return fmt.Errorf("unknown --format %q (use json or sh)", format)
			}
		},
	}
	cmd.Flags().StringVar(&configPath, "config", "config.yaml", "Path to the customer config.yaml")
	cmd.Flags().StringVar(&format, "format", "json", "Output format: json or sh")
	return cmd
}
