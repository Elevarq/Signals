package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/elevarq/signals/internal/safety"
)

var (
	apiAddr  string
	apiToken string
)

// newRootCmd builds the signalsctl command tree. Kept separate from main so
// tests can render --help and inspect flags without executing a subcommand.
func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "signalsctl",
		Short: "CLI for Elevarq Signals",
	}

	// The --api-token default is intentionally EMPTY, never the resolved
	// $SIGNALS_API_TOKEN value (#492). Cobra renders a string flag's default
	// into --help as `(default "...")`; using the live token there leaked it
	// in cleartext on every `signalsctl --help`, and the env var is always
	// set inside the collector container. The env is resolved at request time
	// instead (see effectiveAPIToken), so behaviour is unchanged.
	root.PersistentFlags().StringVar(&apiAddr, "api-addr", "http://127.0.0.1:8081", "Elevarq Signals API address")
	root.PersistentFlags().StringVar(&apiToken, "api-token", "", "API bearer token (default: $SIGNALS_API_TOKEN)")

	root.AddCommand(versionCmd())
	root.AddCommand(statusCmd())
	root.AddCommand(collectCmd())
	root.AddCommand(exportCmd())
	root.AddCommand(doctorCmd())
	root.AddCommand(connectCmd())
	root.AddCommand(addTargetCmd())
	root.AddCommand(printGrantCmd())
	root.AddCommand(printInstallPlanCmd())

	return root
}

func main() {
	root := newRootCmd()

	if err := root.Execute(); err != nil {
		// Subcommands signal usage errors (exit 2) vs runtime failures
		// (exit 1) via typed sentinels. Anything else falls through
		// to the generic exit-1 path. Keeps RunE handlers pure —
		// they return errors instead of calling os.Exit themselves
		// (see internal/doctor and cmd/signalsctl/doctor.go for the
		// usageError / failError types).
		switch err.(type) {
		case usageError:
			os.Exit(2)
		case failError:
			os.Exit(1)
		default:
			os.Exit(1)
		}
	}
}

func versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print version information",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Printf("signalsctl %s (%s) built %s\n", safety.Version, safety.Commit, safety.BuildDate)
		},
	}
}

func statusCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show collector status",
		RunE: func(cmd *cobra.Command, args []string) error {
			resp, err := apiGet("/status")
			if err != nil {
				return fmt.Errorf("status request failed: %w", err)
			}
			defer resp.Body.Close()

			if err := checkSuccess(resp, "status"); err != nil {
				return err
			}

			var data map[string]any
			if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
				return fmt.Errorf("decode response: %w", err)
			}

			out, _ := json.MarshalIndent(data, "", "  ")
			fmt.Println(string(out))
			return nil
		},
	}
}

func collectCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "collect",
		Short: "Collection management",
	}

	var force bool
	now := &cobra.Command{
		Use:   "now",
		Short: "Trigger immediate collection",
		Long: `Trigger an immediate collection cycle.

By default the daemon respects 'signals.min_snapshot_interval' (R091)
— a target collected within the window is skipped with reason
min_interval_not_elapsed. The --force flag bypasses that check for
this one cycle (R092). Audit events for forced cycles carry
forced=true.

Spec: features/signals/specification.md (R091, R092).`,
		RunE: func(cmd *cobra.Command, args []string) error {
			var body io.Reader
			if force {
				// R092: opt-in interval bypass via JSON body field.
				body = bytes.NewBufferString(`{"force":true}`)
			}
			resp, err := apiRequestWithTimeout("POST", "/collect/now", body, 10*time.Second)
			if err != nil {
				return fmt.Errorf("collect request failed: %w", err)
			}
			defer resp.Body.Close()

			if err := checkSuccess(resp, "collect"); err != nil {
				return err
			}

			var result map[string]any
			if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
				return fmt.Errorf("decode response: %w", err)
			}
			out, _ := json.MarshalIndent(result, "", "  ")
			fmt.Println(string(out))
			return nil
		},
	}
	now.Flags().BoolVar(&force, "force", false, "bypass signals.min_snapshot_interval for this one cycle (R092)")
	cmd.AddCommand(now)
	cmd.AddCommand(collectPauseCmd())
	cmd.AddCommand(collectResumeCmd())

	return cmd
}

// collectPauseCmd is `signalsctl collect pause` (R097). Sets a target's
// circuit state to `paused` via the daemon API.
func collectPauseCmd() *cobra.Command {
	var target, reason string
	cmd := &cobra.Command{
		Use:   "pause",
		Short: "Pause collection for a target (or all enabled targets when --target is omitted)",
		Long: `Pause collection for one target or every enabled target.

A paused target stays paused until 'signalsctl collect resume' is run.
The pause is PERSISTED: a daemon restart restores it (RestoreCircuitState),
so a paused target stays paused across restarts and must be resumed
explicitly — restarting the daemon does NOT resume collection. The
pause/resume events also live in the audit log so the operator trail
survives the restart.

Spec: features/signals/specification.md (R097).`,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			body := map[string]string{}
			if target != "" {
				body["target"] = target
			}
			if reason != "" {
				body["reason"] = reason
			}
			payload, _ := json.Marshal(body)
			resp, err := apiRequestWithTimeout("POST", "/collect/pause", bytes.NewReader(payload), 10*time.Second)
			if err != nil {
				return fmt.Errorf("pause request failed: %w", err)
			}
			defer resp.Body.Close()
			if err := checkSuccess(resp, "pause"); err != nil {
				return err
			}
			out, _ := io.ReadAll(resp.Body)
			fmt.Println(string(out))
			return nil
		},
	}
	cmd.Flags().StringVar(&target, "target", "", "target name (empty = every enabled target)")
	cmd.Flags().StringVar(&reason, "reason", "", "operator-supplied reason (<=256 chars)")
	return cmd
}

// collectResumeCmd is `signalsctl collect resume` (R097).
func collectResumeCmd() *cobra.Command {
	var target string
	cmd := &cobra.Command{
		Use:   "resume",
		Short: "Resume collection for a paused target (or all enabled targets when --target is omitted)",
		Long: `Resume collection for one target or every enabled target.

Resume clears the paused state and resets the consecutive-failure
counter — a previously auto-opened target also returns to closed.
Unknown target names are rejected (FC-CIRC-02).

Spec: features/signals/specification.md (R097).`,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			body := map[string]string{}
			if target != "" {
				body["target"] = target
			}
			payload, _ := json.Marshal(body)
			resp, err := apiRequestWithTimeout("POST", "/collect/resume", bytes.NewReader(payload), 10*time.Second)
			if err != nil {
				return fmt.Errorf("resume request failed: %w", err)
			}
			defer resp.Body.Close()
			if err := checkSuccess(resp, "resume"); err != nil {
				return err
			}
			out, _ := io.ReadAll(resp.Body)
			fmt.Println(string(out))
			return nil
		},
	}
	cmd.Flags().StringVar(&target, "target", "", "target name (empty = every enabled target)")
	return cmd
}

func exportCmd() *cobra.Command {
	var (
		output     string
		all        bool
		snapshotID string
		since      string
		until      string
		targetRef  string
	)
	cmd := &cobra.Command{
		Use:   "export",
		Short: "Export collected data as ZIP",
		Long: `Export the daemon's collected data as a ZIP archive.

By default ('signalsctl export' with no flags), the export contains only the
LATEST completed snapshot per active target — one snapshot per target,
not the daemon's accumulated history. This is the unit downstream
consumers (Elevarq Analyzer, third-party integrations) ingest as a single
analysis.

Use the selector flags below to widen or narrow the scope:

  --all                       include every snapshot in local storage
                              (the pre-R084 forensic full-history mode).
                              Mutually exclusive with --snapshot-id.
  --snapshot-id <id>          include exactly one snapshot. Mutually
                              exclusive with --all. Unknown id → 404.
  --since/--until <RFC3339>   restrict to a half-open time window.
  --target-id <id-or-name>    narrow any of the above to a single target,
                              by numeric id OR target name.

Spec: features/signals/specification.md (R084..R086).`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if all && snapshotID != "" {
				return fmt.Errorf("--all and --snapshot-id are mutually exclusive")
			}

			// Build query string from the flags. Empty values are
			// omitted so the server falls through to the R084 default.
			q := url.Values{}
			if all {
				q.Set("all", "true")
			}
			if snapshotID != "" {
				q.Set("snapshot_id", snapshotID)
			}
			if since != "" {
				q.Set("since", since)
			}
			if until != "" {
				q.Set("until", until)
			}
			// OGF-R005/R006 (#870): --target-id accepts the numeric id OR a
			// target name. A name is resolved to its id via /status so the
			// operator no longer runs `status` to map name -> id first.
			if strings.TrimSpace(targetRef) != "" {
				id, rerr := resolveTargetID(targetRef)
				if rerr != nil {
					return rerr
				}
				if id > 0 {
					q.Set("target_id", strconv.FormatInt(id, 10))
				}
			}
			path := "/export"
			if encoded := q.Encode(); encoded != "" {
				path += "?" + encoded
			}

			resp, err := apiGet(path)
			if err != nil {
				return fmt.Errorf("export request failed: %w", err)
			}
			defer resp.Body.Close()

			if err := checkSuccess(resp, "export"); err != nil {
				return err
			}

			if output == "" {
				output = fmt.Sprintf("signals-export-%s.zip", time.Now().UTC().Format("20060102-150405"))
			}

			n, err := writePrivateExport(output, resp.Body)
			if err != nil {
				return fmt.Errorf("write export: %w", err)
			}

			fmt.Printf("Export saved to %s (%d bytes)\n", output, n)
			return nil
		},
	}

	cmd.Flags().StringVarP(&output, "output", "o", "", "output file path (default: signals-export-<timestamp>.zip)")
	cmd.Flags().BoolVar(&all, "all", false, "include every snapshot in local storage (forensic full-history)")
	cmd.Flags().StringVar(&snapshotID, "snapshot-id", "", "include exactly one snapshot by id")
	cmd.Flags().StringVar(&since, "since", "", "include snapshots collected at or after this RFC3339 timestamp")
	cmd.Flags().StringVar(&until, "until", "", "include snapshots collected at or before this RFC3339 timestamp")
	cmd.Flags().StringVar(&targetRef, "target-id", "", "narrow the export to a single target by numeric id OR name (empty = all targets)")
	return cmd
}

// writePrivateExport publishes a complete CLI response in the caller's
// directory. Truncating an existing file would preserve its access grants
// and expose the new contents through any open handles or hard links.
func writePrivateExport(output string, body io.Reader) (int64, error) {
	info, err := os.Lstat(output)
	if err == nil && !info.Mode().IsRegular() {
		return 0, fmt.Errorf("choose a regular output file, not a link or special path: %s", output)
	}
	if err != nil && !os.IsNotExist(err) {
		return 0, err
	}

	f, err := os.CreateTemp(filepath.Dir(output), ".signals-export-*")
	if err != nil {
		return 0, err
	}
	tmp := f.Name()
	defer func() { _ = os.Remove(tmp) }()
	// Check the descriptor before copying any evidence. Some mounts
	// present a fixed mode even when chmod succeeds.
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return 0, err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return 0, err
	}
	if st.Mode().Perm() != 0o600 {
		_ = f.Close()
		return 0, fmt.Errorf("choose a private output directory that supports owner-only files")
	}
	n, copyErr := io.Copy(f, body)
	closeErr := f.Close()
	if copyErr != nil {
		return 0, copyErr
	}
	if closeErr != nil {
		return 0, closeErr
	}
	return n, os.Rename(tmp, output)
}

// resolveTargetID resolves a --target-id value (OGF-R005/R006): a positive
// integer is used verbatim as the id; otherwise the value is treated as a
// target name and resolved against the daemon's /status targets. An unknown
// name is a usage error that lists the known names and issues no export; an
// integer-looking value is always the id (so a target literally named like a
// number is addressed by its id). Returns 0 with no error only for an empty
// ref (caller guards that separately).
func resolveTargetID(ref string) (int64, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return 0, nil
	}
	if id, err := strconv.ParseInt(ref, 10, 64); err == nil {
		if id <= 0 {
			return 0, usageError{msg: fmt.Sprintf("invalid --target-id %q: id must be a positive integer", ref)}
		}
		return id, nil
	}

	targets, err := fetchStatusTargets()
	if err != nil {
		return 0, fmt.Errorf("resolve --target-id %q: %w", ref, err)
	}
	var names []string
	for _, t := range targets {
		names = append(names, t.name)
		if t.name == ref {
			return t.id, nil
		}
	}
	sort.Strings(names)
	return 0, usageError{msg: fmt.Sprintf(
		"unknown target name %q; known targets: %s", ref, strings.Join(names, ", "))}
}

// statusTarget is the (id, name) pair resolveTargetID needs from /status.
type statusTarget struct {
	id   int64
	name string
}

// fetchStatusTargets reads the daemon's /status and returns its targets'
// (id, name) pairs. /status already carries both fields per target.
func fetchStatusTargets() ([]statusTarget, error) {
	resp, err := apiGet("/status")
	if err != nil {
		return nil, fmt.Errorf("status request failed: %w", err)
	}
	defer resp.Body.Close()
	if err := checkSuccess(resp, "status"); err != nil {
		return nil, err
	}
	var data struct {
		Targets []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"targets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, fmt.Errorf("decode status response: %w", err)
	}
	out := make([]statusTarget, 0, len(data.Targets))
	for _, t := range data.Targets {
		out = append(out, statusTarget{id: t.ID, name: t.Name})
	}
	return out, nil
}

// checkSuccess returns an error if resp's status is not 2xx, including the
// response body in the error message so the operator sees what the server
// actually said. Callers must still close resp.Body.
func checkSuccess(resp *http.Response, op string) error {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	body, _ := io.ReadAll(resp.Body)
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		return fmt.Errorf("%s failed: HTTP %d %s", op, resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	return fmt.Errorf("%s failed: HTTP %d %s: %s", op, resp.StatusCode, http.StatusText(resp.StatusCode), body)
}

// effectiveAPIToken resolves the bearer token at request time: the explicit
// --api-token flag wins, otherwise $SIGNALS_API_TOKEN. Resolving here (not as
// the flag's default) keeps the token out of --help output (#492) while
// preserving env-based auth.
func effectiveAPIToken() string {
	if apiToken != "" {
		return apiToken
	}
	return os.Getenv("SIGNALS_API_TOKEN")
}

func apiRequestWithTimeout(method, path string, body io.Reader, timeout time.Duration) (*http.Response, error) {
	req, err := http.NewRequest(method, apiAddr+path, body)
	if err != nil {
		return nil, err
	}
	if token := effectiveAPIToken(); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client := &http.Client{Timeout: timeout}
	return client.Do(req)
}

func apiGet(path string) (*http.Response, error) {
	return apiRequestWithTimeout("GET", path, nil, 30*time.Second)
}
