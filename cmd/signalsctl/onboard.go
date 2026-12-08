package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/elevarq/signals/internal/guidedconnect"
)

// supportedGrantEngines is the set of engines print-grant / add-target
// support. Signals collects only PostgreSQL, so that is the only entry;
// an unsupported value is a usage error that names this set (OGF-R004),
// never a silent wrong default.
var supportedGrantEngines = []string{"postgresql"}

// isPostgresEngine reports whether e names the PostgreSQL engine. "postgres"
// is accepted as an alias of "postgresql" (the issue notes operators mix the
// two); anything else is unsupported.
func isPostgresEngine(e string) bool {
	switch strings.ToLower(strings.TrimSpace(e)) {
	case "postgresql", "postgres":
		return true
	default:
		return false
	}
}

// addTargetCmd is `signalsctl add-target <dsn>` (OGF-R001/R002, #870). It
// parses a single PostgreSQL DSN — inferring the engine and defaulting a
// missing port to 5432 — then runs the existing guided-connect engine to
// validate connectivity + role safety and emit a verified, secret-free
// target config block. It deletes the hand-authored signals.yaml +
// engine/port-guessing onboarding steps; it does NOT reimplement the
// connection path (SIGNALS-CONNECT-INV003 reuse).
func addTargetCmd() *cobra.Command {
	var (
		name      string
		writePath string
	)
	cmd := &cobra.Command{
		Use:   "add-target <dsn>",
		Short: "Point Signals at a database from one DSN: infer engine + port, verify, emit a target block",
		Long: "Add a PostgreSQL target from a single DSN.\n" +
			"\n" +
			"Accepts a URL DSN (postgres://user@host:port/dbname?sslmode=...) or a\n" +
			"keyword DSN (host=... port=... dbname=... user=... sslmode=...). The\n" +
			"engine is inferred from the DSN and a missing port defaults to the\n" +
			"engine default (5432 for PostgreSQL). The connection is validated and\n" +
			"the role checked read-only via the guided-connect engine, and a\n" +
			"ready-to-use (secret-free) target config block is printed on success.\n" +
			"\n" +
			"Default is dry-run (print only). Pass --write <path> to append the\n" +
			"verified block to a config file's targets: list. No secret is ever\n" +
			"printed. Spec: OGF (onboarding-guided-flow.md).\n" +
			"\n" +
			"Exits 0 on a verified connection, 1 on a fixable gap, 2 on usage errors.",
		Args:          cobra.ExactArgs(1),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			opts, err := dsnToConnectOptions(args[0])
			if err != nil {
				return usageError{msg: err.Error()}
			}
			opts.Name = name
			opts.WritePath = writePath
			opts.Getenv = os.Getenv
			if term.IsTerminal(int(os.Stdin.Fd())) {
				opts.PasswordPrompt = func() (string, error) {
					return promptPassword(cmd.OutOrStdout())
				}
			}

			outcome, err := guidedconnect.Run(context.Background(), opts, guidedconnect.Deps{})
			if err != nil {
				var ue *guidedconnect.UsageError
				if errors.As(err, &ue) {
					return usageError{msg: ue.Msg}
				}
				return usageError{msg: err.Error()}
			}
			if werr := writeAutoOutcome(cmd.OutOrStdout(), outcome); werr != nil {
				return werr
			}
			if !outcome.Success {
				return failError{}
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&name, "name", "", "Target name for the emitted block (default: derived from host)")
	cmd.Flags().StringVar(&writePath, "write", "", "Append the verified target block to this config file (default: dry-run)")
	return cmd
}

// dsnToConnectOptions parses a PostgreSQL DSN (URL or keyword form) into
// guided-connect Options, inferring the engine and defaulting a missing port
// to 5432 (OGF-R001). pgx.ParseConfig handles both DSN shapes and the default
// port; a non-PostgreSQL scheme or an unparseable string is a usage error.
func dsnToConnectOptions(dsn string) (guidedconnect.Options, error) {
	trimmed := strings.TrimSpace(dsn)
	if trimmed == "" {
		return guidedconnect.Options{}, fmt.Errorf("empty DSN")
	}
	// Reject an explicit non-PostgreSQL URL scheme up front with a clear
	// message (pgx would otherwise fail with a less obvious parse error).
	if i := strings.Index(trimmed, "://"); i >= 0 {
		scheme := strings.ToLower(trimmed[:i])
		if scheme != "postgres" && scheme != "postgresql" {
			return guidedconnect.Options{}, fmt.Errorf(
				"unsupported engine %q: Signals collects only PostgreSQL (supported: %s)",
				scheme, strings.Join(supportedGrantEngines, ", "))
		}
	}

	cfg, err := pgx.ParseConfig(trimmed)
	if err != nil {
		return guidedconnect.Options{}, fmt.Errorf("parse DSN: %w", err)
	}
	port := int(cfg.Port)
	if port == 0 {
		port = 5432 // engine default (OGF-R001)
	}
	return guidedconnect.Options{
		Host:   cfg.Host,
		Port:   port,
		DBName: cfg.Database,
		User:   cfg.User,
	}, nil
}

// printGrantCmd is `signalsctl print-grant [--engine postgresql] [--role signals]`
// (OGF-R003/R004, #870). It prints the exact least-privilege SQL to create the
// monitoring role Signals needs — GRANT pg_monitor, never a superuser
// (INV-OGF-02) — so an operator can copy-paste it once instead of
// remembering the per-engine grant.
func printGrantCmd() *cobra.Command {
	var (
		engine string
		role   string
	)
	cmd := &cobra.Command{
		Use:   "print-grant",
		Short: "Print the exact least-privilege monitoring-role SQL (no superuser)",
		Long: "Print the copy-pasteable, least-privilege SQL that creates the\n" +
			"dedicated monitoring role Signals connects as. PostgreSQL only; the\n" +
			"role is granted pg_monitor and nothing more — never a superuser.\n" +
			"Spec: OGF (onboarding-guided-flow.md).",
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if !isPostgresEngine(engine) {
				return usageError{msg: fmt.Sprintf(
					"unsupported engine %q: Signals collects only PostgreSQL (supported: %s)",
					engine, strings.Join(supportedGrantEngines, ", "))}
			}
			r := strings.TrimSpace(role)
			if r == "" {
				r = "signals"
			}
			_, err := fmt.Fprint(cmd.OutOrStdout(), postgresGrantSQL(r))
			return err
		},
	}
	cmd.Flags().StringVar(&engine, "engine", "postgresql", "Database engine (supported: postgresql)")
	cmd.Flags().StringVar(&role, "role", "signals", "Name of the monitoring role to create")
	return cmd
}

// postgresGrantSQL returns the least-privilege monitoring-role SQL for
// PostgreSQL. pg_monitor is the entire privilege — no superuser, no
// replication, no bypassrls — matching the collector's role-safety model
// (rolecheck.go hard-fails a superuser role). The commented optional GRANTs
// cover the three owner-only catalogs that enrich (but never gate) collection.
func postgresGrantSQL(role string) string {
	var b strings.Builder
	b.WriteString("-- Least-privilege monitoring role for Elevarq Signals (PostgreSQL).\n")
	b.WriteString("-- Run once as a role that can CREATE ROLE (e.g. the database owner).\n")
	b.WriteString("-- No superuser is required or advised.\n")
	fmt.Fprintf(&b, "CREATE ROLE %s WITH LOGIN PASSWORD 'change-me';\n", role)
	fmt.Fprintf(&b, "GRANT pg_monitor TO %s;\n", role)
	b.WriteString("\n")
	b.WriteString("-- Optional (enrich, never required — grant only if you want these collectors):\n")
	fmt.Fprintf(&b, "-- GRANT SELECT ON pg_catalog.pg_statistic_ext_data TO %s;\n", role)
	fmt.Fprintf(&b, "-- GRANT SELECT ON pg_catalog.pg_hba_file_rules TO %s;\n", role)
	fmt.Fprintf(&b, "-- GRANT EXECUTE ON FUNCTION pg_catalog.pg_hba_file_rules() TO %s;\n", role)
	return b.String()
}
