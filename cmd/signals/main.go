package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/elevarq/signals/internal/api"
	"github.com/elevarq/signals/internal/circuit"
	"github.com/elevarq/signals/internal/collector"
	"github.com/elevarq/signals/internal/config"
	"github.com/elevarq/signals/internal/db"
	"github.com/elevarq/signals/internal/export"
	"github.com/elevarq/signals/internal/metrics"
	"github.com/elevarq/signals/internal/pgqueries"
	"github.com/elevarq/signals/internal/safety"
	"github.com/elevarq/signals/internal/schedule"
)

// redactReloadErr mirrors the helper in internal/api/reload.go so
// the SIGHUP path applies identical redaction posture to load /
// validate errors (issue #87). Local copy to avoid pulling internal
// api into the daemon main's import graph.
const reloadErrMaxLen = 512

func redactReloadErr(err error) string {
	if err == nil {
		return ""
	}
	msg := collector.RedactDSN(err.Error())
	if len(msg) > reloadErrMaxLen {
		msg = msg[:reloadErrMaxLen] + "...[truncated]"
	}
	return msg
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "signals: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	if os.Geteuid() == 0 {
		return fmt.Errorf("refusing to run as root (uid 0): select a non-root uid:gid and supplementary share group")
	}
	// Private SQLite, key and temporary files must be private from creation.
	// The handoff writer explicitly grants group read before publication.
	syscall.Umask(0o077)

	configPath := flag.String("config", "", "path to config file")
	flag.Parse()

	// Load configuration.
	cfg, err := config.Load(*configPath)
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	// Setup logging before validation so warnings reach the configured sink.
	safety.SetupLogging(cfg.Signals.LogLevel, cfg.Signals.LogJSON)

	// The environment the daemon starts in is the immutable security policy
	// (SIGNALS-R130 / F05): no reload may relax it. Captured here and passed
	// to every reload path so ValidateEffective validates under at least this
	// environment even if an edited config file lowers its `env` field.
	runningEnv := cfg.Env

	// Authoritative configuration validation (R076 + R130). This is the SINGLE
	// path shared by startup, POST /reload, SIGHUP and the doctor C1 check:
	// ValidateStrict AND the production TLS policy (ValidateProdTLS). Hard
	// errors abort startup; warnings are logged and the daemon continues.
	warnings, err := config.ValidateEffective(runningEnv, cfg)
	for _, w := range warnings {
		slog.Warn("config warning", "msg", w)
	}
	if err != nil {
		safety.AuditLog("config_validated",
			"status", "error",
			"warnings", len(warnings),
			"hard_errors", 1,
		)
		return err
	}
	safety.AuditLog("config_validated",
		"status", "ok",
		"warnings", len(warnings),
		"hard_errors", 0,
	)

	// Early preflight: the SQLite data directory must be writable by the
	// current user before we try to open the store (Elevarq/Signals#473).
	// A non-writable /data otherwise surfaces later as the misleading
	// "enable WAL: unable to open database file" (SQLITE_CANTOPEN); failing
	// here at the config-validate phase names the real cause and the fix.
	if err := db.PreflightWritable(cfg.Database.Path); err != nil {
		safety.AuditLog("config_validated",
			"status", "error",
			"phase", "data_dir_writable",
		)
		return err
	}

	// Early preflight: when scheduled export targets a LOCAL directory, that
	// directory must be self-provisioned (mkdir -p) and writable by the current
	// user before the exporter runs (Elevarq/Signals#882). A root-owned export
	// dest otherwise surfaces LATE at the first delivery as "create temp: ...
	// permission denied" — fail-loud but with no startup signal. Failing here at
	// the config-validate phase names the real cause and the fix. The check is
	// skipped for an s3:// destination (no local directory to provision/probe;
	// the AWS credential/permission path is validated at delivery).
	if cfg.Signals.ScheduledExportEnabled() && !cfg.Signals.ExportDestIsS3() {
		if err := db.PreflightExportDirWritable(cfg.Signals.ExportDest); err != nil {
			safety.AuditLog("config_validated",
				"status", "error",
				"phase", "export_dir_writable",
			)
			return err
		}
	}

	// Audit posture: high-sensitivity gate state and target enable/disable
	// counts. Per R078 these record *what* ran, not *which credentials* —
	// only counts and booleans, no host/user/password leakage.
	enabled, disabled := 0, 0
	for _, t := range cfg.Targets {
		if t.Enabled {
			enabled++
			// #396 — warn loudly when an enabled target's connect host is a
			// non-canonical identity (loopback or a bare IP literal). The
			// Analyzer keys database identity on (lower(trim(host)):port,
			// dbname) with the host echoed verbatim, so collecting the same
			// database under a different host string (e.g. its DNS endpoint
			// elsewhere) yields a SECOND, unrecognized identity whose snapshots
			// are silently held unprocessed. Signals can't know the canonical
			// host, so this is advisory — but it would have caught the live
			// split. Target name + reason class only, never the raw host value
			// or credentials (consistent with the R078 no-leak discipline).
			if reason := config.NonCanonicalHostReason(t.Host); reason != "" {
				slog.Warn("target connect host is non-canonical; database identity may split at the Analyzer",
					"target", t.Name,
					"reason", reason,
					"impact", "the Analyzer keys database identity on (host:port, dbname) with the host verbatim; the same database collected under a different host string becomes a second, unrecognized identity and its snapshots are held unprocessed (Elevarq/Signals#396)",
					"fix", "configure the canonical connect host — the same hostname the database is registered under elsewhere (e.g. the DNS endpoint), not a loopback/tunnel address or a resolved IP",
				)
			}
		} else {
			disabled++
		}
	}
	safety.AuditLog("high_sensitivity_collectors",
		"enabled", cfg.Signals.HighSensitivityCollectorsEnabled,
	)
	safety.AuditLog("targets_loaded",
		"enabled", enabled,
		"disabled", disabled,
	)

	slog.Info("signals starting",
		"version", safety.Version,
		"commit", safety.Commit,
		"build_date", safety.BuildDate,
	)

	// Open database.
	store, err := db.Open(cfg.Database.Path, cfg.Database.WAL)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { _ = store.Close() }()

	// Run migrations.
	if err := store.Migrate(); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}

	// R109: reconcile persisted target enable-state against config at
	// startup so a target disabled or removed while the daemon was down
	// stops appearing in the default export and /status. Reload does the
	// same on SIGHUP / POST /reload.
	{
		enabledNames := make([]string, 0, len(cfg.Targets))
		for _, t := range cfg.Targets {
			if t.Enabled {
				enabledNames = append(enabledNames, t.Name)
			}
		}
		if err := store.ReconcileEnabledTargets(enabledNames); err != nil {
			return fmt.Errorf("reconcile enabled targets: %w", err)
		}
	}

	// Ensure instance ID.
	instanceID, err := store.EnsureInstanceID()
	if err != nil {
		return fmt.Errorf("instance id: %w", err)
	}
	slog.Info("instance", "id", instanceID)

	// Create context with signal handling.
	ctx, cancel := safety.SignalContext(context.Background())
	defer cancel()

	// Sync query catalog.
	syncQueryCatalog(store)

	// Initialize the optional Prometheus registry. nil when
	// signals.metrics_enabled is false; passing nil downstream is the
	// no-op contract for every recorder.
	var metricsReg *metrics.Registry
	if cfg.Signals.MetricsEnabled {
		metricsReg = metrics.New(instanceID)
		metricsReg.SetHighSensitivityEnabled(cfg.Signals.HighSensitivityCollectorsEnabled)
	}

	// R097: per-target circuit-breaker manager. Constructed up front
	// so the collector and the API handlers share the same state
	// (both opaque-ly access it via collector.Circuit()).
	circuitMgr := circuit.NewManagerWithBackoff(
		cfg.Signals.Circuit.FailThreshold,
		cfg.Signals.Circuit.OpenCooldown,
		cfg.Signals.Circuit.MaxOpenCooldown,
	)

	// Initialize collector (no license gate, no stats engine).
	collectorOpts := []collector.CollectorOption{
		collector.WithMaxConcurrentTargets(cfg.Signals.MaxConcurrentTargets),
		collector.WithTargetTimeout(cfg.Signals.TargetTimeout),
		collector.WithQueryTimeout(cfg.Signals.QueryTimeout),
		collector.WithQueryTimeoutGrace(cfg.Signals.QueryTimeoutGrace),
		collector.WithMinSnapshotInterval(cfg.Signals.MinSnapshotInterval),
		collector.WithAllowUnsafeRole(cfg.AllowUnsafeRole),
		collector.WithHighSensitivityCollectors(cfg.Signals.HighSensitivityCollectorsEnabled),
		collector.WithCollectArrayRangeHistograms(cfg.Signals.CollectArrayRangeHistograms),
		collector.WithStructuralQueryText(cfg.Signals.CollectNormalizedQueryText),
		collector.WithMaxQueryResultBytes(cfg.Signals.MaxQueryResultBytes),
		collector.WithMetrics(metricsReg),
		collector.WithCircuitManager(circuitMgr),
		collector.WithRetention(cfg.Signals.Retention),
		collector.WithAuditRetentionDays(cfg.Signals.AuditRetentionDays),
	}
	// #491 — cron-scheduled collection. Config validation already proved the
	// expression/timezone/jitter parse, so an error here is defensive only.
	if cfg.Signals.Schedule != "" {
		sched, serr := schedule.New(schedule.Options{
			Expr:     cfg.Signals.Schedule,
			Timezone: cfg.Signals.ScheduleTimezone,
			Jitter:   cfg.Signals.ScheduleJitter,
		})
		if serr != nil {
			slog.Error("invalid collection schedule", "err", serr.Error())
			os.Exit(1)
		}
		collectorOpts = append(collectorOpts, collector.WithSchedule(sched))
	}
	coll := collector.New(store, cfg.Targets, cfg.Signals.PollInterval, cfg.Signals.RetentionDays, collectorOpts...)

	if cfg.AllowUnsafeRole {
		slog.Warn("UNSAFE MODE ENABLED: collection will proceed with unsafe role attributes — this is NOT recommended for production")
	}

	// Initialize exporter (no license gating).
	exporter := export.NewBuilder(store, instanceID)
	exporter.SetScheduledTargets(coll.Targets)
	// #864 (SAR-R005): resolve/persist the export-signing key beside the
	// database so the signed manifest's public_key is stable across
	// restarts (a consumer can pin it). SIGNALS_EXPORT_SIGNING_KEY overrides.
	exporter.SetSigningKeyDir(filepath.Dir(cfg.Database.Path))
	exporter.SetHighSensitivityCollectorsEnabled(cfg.Signals.HighSensitivityCollectorsEnabled)
	exporter.SetStructuralQueryTextEnabled(cfg.Signals.CollectNormalizedQueryText)
	exporter.SetExportPerCollectorFiles(cfg.Signals.ExportPerCollectorFiles)
	if cfg.AllowUnsafeRole {
		// Pass a function that returns the actual bypassed checks at export time,
		// so metadata reflects the specific role attributes that were bypassed.
		exporter.SetUnsafeMode(func() []string {
			checks := coll.GetBypassedChecks()
			if len(checks) == 0 {
				return []string{"SIGNALS_ALLOW_UNSAFE_ROLE=true (no role checks bypassed yet)"}
			}
			return checks
		})
	}

	// #350/#403: scheduled auto-export. The destination is the switch — when
	// export_dest is set (and not explicitly opted out via export_on_collect:
	// false), write the latest snapshot ZIP per database to it after every
	// cycle, and once immediately on enable. A failed export logs and is
	// skipped — it must never disrupt collection. Signals has no knowledge of
	// any downstream consumer.
	if cfg.Signals.ScheduledExportEnabled() {
		var se *export.ScheduledExporter
		if cfg.Signals.ExportDestIsS3() {
			// #472 — native S3 delivery. Credentials come from the default AWS
			// chain (IRSA / instance role); no static keys. Region is optional
			// (the pod's ambient region when empty).
			bucket, prefix, perr := config.ParseExportS3(cfg.Signals.ExportDest)
			if perr != nil {
				// Validation already fails hard on this; guard defensively.
				slog.Error("scheduled export disabled: invalid s3:// export_dest", "err", perr.Error())
			} else {
				var opts []func(*awsconfig.LoadOptions) error
				if r := cfg.Signals.ExportS3Region; r != "" {
					opts = append(opts, awsconfig.WithRegion(r))
				}
				awsCfg, aerr := awsconfig.LoadDefaultConfig(ctx, opts...)
				if aerr != nil {
					slog.Error("scheduled export disabled: could not load AWS config", "err", aerr.Error())
				} else {
					se = export.NewScheduledExporterS3(exporter, s3.NewFromConfig(awsCfg), bucket, prefix, cfg.Signals.ExportS3KMSKeyID, instanceID, nil, slog.Warn)
					se.SetS3DatePartition(cfg.Signals.ExportS3DatePartition)
					slog.Info("scheduled auto-export enabled (native S3, one object per database)", "bucket", bucket, "prefix", prefix, "date_partition", cfg.Signals.ExportS3DatePartition, "cadence", "per collection cycle")
				}
			}
		} else {
			se = export.NewScheduledExporter(exporter, cfg.Signals.ExportDest, instanceID, nil, slog.Warn)
			se.SetStagingDir(filepath.Dir(cfg.Database.Path))
			// #385 — bound the export directory (0/0 = unbounded, pre-#385 default).
			se.SetRetention(cfg.Signals.ExportRetentionDays, cfg.Signals.ExportMaxFiles)
			slog.Info("scheduled auto-export enabled (one file per database)", "dest", cfg.Signals.ExportDest, "cadence", "per collection cycle")
		}
		if se != nil {
			// #721 — delivery outcome logging, shared by the post-cycle hook and
			// the initial push. Runs on the bounded background delivery goroutine.
			se.SetAfterDelivery(func(paths []string, err error) {
				if err != nil {
					slog.Warn("scheduled export failed; some databases may not have been written this delivery",
						"err", err.Error(), "dest", cfg.Signals.ExportDest, "written", len(paths))
					return
				}
				if len(paths) > 0 {
					slog.Info("scheduled export written", "files", len(paths), "dest", cfg.Signals.ExportDest)
				}
			})
			// #721 — the post-cycle hook only TRIGGERS delivery: Deliver returns
			// immediately, runs at most one bounded delivery in the background,
			// and coalesces concurrent triggers, so a hung/slow sink can no
			// longer stall the collection loop. Use the daemon context (not the
			// per-cycle ctx, which cancels when the cycle ends) so shutdown
			// cancels an in-flight delivery.
			daemonCtx := ctx
			coll.SetAfterCycle(func(context.Context) {
				se.Deliver(daemonCtx)
			})
			// #403 + #721 — populate the destination immediately when push is
			// first enabled (no up-to-one-poll-interval blind window), but NEVER
			// block startup: trigger the initial delivery in the background too.
			// Latest-per-target, NOT a backlog replay.
			se.Deliver(daemonCtx)
		}
	}

	// #455: rehydrate persisted circuit-breaker state before the first
	// cycle so an open/paused target stays that way across a restart.
	if err := coll.RestoreCircuitState(); err != nil {
		slog.Warn("could not restore circuit state; starting with all circuits closed", "err", err)
	}

	// Start collector in background. #731: signal completion via collDone so
	// the shutdown path can JOIN the collector before the deferred store.Close
	// runs — an in-flight collection/delivery must finish (or abort cleanly)
	// before its backing store is closed.
	collDone := make(chan struct{})
	go func() {
		defer close(collDone)
		coll.Run(ctx)
	}()

	// Generate API token if not set.
	if cfg.API.APIToken == "" {
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			return fmt.Errorf("generate API token: %w", err)
		}
		cfg.API.APIToken = hex.EncodeToString(b)
		fp := fmt.Sprintf("%x", sha256.Sum256([]byte(cfg.API.APIToken)))[:12]
		slog.Info("signals API token generated (auto)", "fingerprint", fp)
	}

	// R083: Mode B opt-in. Resolve the control-plane token at
	// startup so cross-token rules (length floor, distinctness from
	// api.token) are validated before serving any traffic. Per-
	// request rotation is handled by ControlPlaneTokenFn below.
	var signalsControlPlaneTokenFn func() string
	controlPlaneTokenConfigured := false
	if cfg.Signals.Mode == config.ModeManaged {
		startupToken, err := config.ResolveControlPlaneToken(cfg.Signals)
		if err != nil {
			return fmt.Errorf("resolve control_plane_token: %w", err)
		}
		if err := config.ValidateModeBTokens(cfg, cfg.API.APIToken, startupToken); err != nil {
			return fmt.Errorf("R083 cross-token validation: %w", err)
		}
		controlPlaneTokenConfigured = true
		signalsControlPlaneTokenFn = func() string {
			// Re-read the source on every authentication attempt so
			// rotating the file's contents takes effect on the next
			// request without restarting the daemon. A read error
			// here returns "" — the bearer comparison fails closed
			// and the request gets a 401 like any other unknown
			// token.
			tok, err := config.ResolveControlPlaneToken(cfg.Signals)
			if err != nil {
				slog.Warn("control_plane_token resolve failed", "err", err)
				return ""
			}
			if tok == "" {
				// Empty file post-rotation: log so an operator can
				// tell their rotation broke instead of silently
				// turning into 401s for the control plane.
				slog.Warn("control_plane_token resolved to empty value — Mode B authentication is degraded until the source is restored")
			}
			return tok
		}
	}

	// Mode-configured startup audit event (R083). Token VALUE never
	// logged — only the configured/not-configured boolean.
	safety.AuditLog("mode_configured",
		"mode", cfg.Signals.Mode,
		"control_plane_token_configured", controlPlaneTokenConfigured,
	)

	// Start HTTP API server.
	metricsPath := cfg.Signals.MetricsPath
	if metricsReg != nil {
		slog.Info("metrics endpoint enabled", "path", metricsPath)
	}
	deps := &api.Deps{
		DB:                   store,
		Metrics:              metricsReg,
		MetricsPath:          metricsPath,
		Collector:            coll,
		Exporter:             exporter,
		Targets:              cfg.Targets,
		ConfigPath:           *configPath, // R100: needed for POST /reload + SIGHUP handler.
		RunningEnv:           runningEnv,  // R130/F05: immutable env policy for /reload validation.
		ControlPlaneTokenFn:  signalsControlPlaneTokenFn,
		TLSCertFile:          cfg.API.TLSCertFile, // R113: daemon-terminated TLS (both-or-neither, validated).
		TLSKeyFile:           cfg.API.TLSKeyFile,
		MaxConcurrentExports: cfg.Signals.MaxConcurrentExports, // #730 (A6): admission bound.
	}
	srv := api.NewServer(cfg.API.ListenAddr, cfg.API.ReadTimeout, cfg.API.WriteTimeout, cfg.API.APIToken, deps)

	// Run server in background.
	errCh := make(chan error, 1)
	go func() {
		if err := srv.Start(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	_ = store.InsertEvent("signals_started", fmt.Sprintf("version=%s instance=%s", safety.Version, instanceID))

	// R100: SIGHUP handler triggers a config reload (re-read +
	// validate + collector.Reload). Runs alongside the existing
	// SIGINT/SIGTERM shutdown handler from safety.SignalContext.
	// Runs in a goroutine for the daemon's full lifetime.
	hupCh := make(chan os.Signal, 1)
	signal.Notify(hupCh, syscall.SIGHUP)
	go func() {
		for {
			select {
			case <-ctx.Done():
				signal.Stop(hupCh)
				return
			case <-hupCh:
				safety.AuditLog("config_reload_requested", "actor", "signal_handler", "trigger", "SIGHUP")
				newCfg, err := config.Load(*configPath)
				if err != nil {
					// Same redaction posture as the HTTP /reload
					// handler — load errors can echo config-file
					// content (issue #87).
					redacted := redactReloadErr(err)
					slog.Error("SIGHUP reload: load failed", "err", redacted)
					safety.AuditLog("config_reload_rejected",
						"actor", "signal_handler", "reason", "load_failed", "error", redacted)
					continue
				}
				// R130/F05: authoritative effective validation (strict + prod
				// TLS) under the running immutable env — a SIGHUP reload must
				// not relax the production TLS policy via an insecure-TLS edit
				// or an env downgrade.
				reloadWarnings, verr := config.ValidateEffective(runningEnv, newCfg)
				if verr != nil {
					redacted := redactReloadErr(verr)
					slog.Error("SIGHUP reload: validation failed", "err", redacted)
					safety.AuditLog("config_reload_rejected",
						"actor", "signal_handler", "reason", "validate_failed", "error", redacted)
					continue
				}
				// CCF-R009: warnings (e.g. a target newly opted out of TLS via
				// `tls: false`) surface on every reload path, not only startup.
				for _, warning := range reloadWarnings {
					slog.Warn("config warning", "msg", warning, "actor", "signal_handler")
				}
				// R109/#16: propagate reconcile failures rather than
				// leaving DB enablement stale. Reload aborts before any
				// in-memory mutation on failure, matching the
				// load/validate-rejected pattern above.
				if err := coll.Reload(newCfg.Targets); err != nil {
					redacted := redactReloadErr(err)
					slog.Error("SIGHUP reload: reconcile failed", "err", redacted)
					safety.AuditLog("config_reload_rejected",
						"actor", "signal_handler", "reason", "reconcile_failed", "error", redacted)
					continue
				}
				slog.Info("SIGHUP reload applied", "target_count", len(newCfg.Targets))
				safety.AuditLog("config_reload_applied",
					"actor", "signal_handler", "target_count", len(newCfg.Targets))
			}
		}
	}()

	// Wait for shutdown signal or server error.
	var serverErr error
	select {
	case <-ctx.Done():
		slog.Info("shutting down...")
	case err := <-errCh:
		// #731: do NOT return here. The server-error path must still cancel and
		// JOIN the collector before the deferred store.Close runs, exactly like
		// the signal path — otherwise an in-flight collection races store close
		// and the collector goroutine leaks.
		serverErr = fmt.Errorf("server error: %w", err)
		slog.Error("server error; shutting down", "err", err)
	}

	// #731: cancel the collector's context and JOIN its goroutine within a
	// bounded deadline before closing any dependency. On the signal path ctx is
	// already cancelled; on the server-error path it is not, so cancel()
	// explicitly (idempotent). In-flight collection commits atomically or aborts
	// cleanly; nothing acknowledges success for discarded work.
	cancel()
	if joinCollector(collDone, collectorShutdownTimeout) {
		slog.Info("collector stopped")
	} else {
		slog.Warn("collector did not stop within shutdown deadline; proceeding",
			"timeout", collectorShutdownTimeout)
	}

	// Graceful HTTP shutdown.
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutdownCancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("API server shutdown error", "err", err)
	}

	_ = store.InsertEvent("signals_stopped", "graceful shutdown")
	slog.Info("signals stopped")
	return serverErr
}

// collectorShutdownTimeout bounds how long the daemon waits for the collector
// goroutine to finish an in-flight cycle after cancellation before it proceeds
// to close the store and exit (#731). Generous enough for a cycle's final
// atomic persistence, bounded so a misbehaving dependency cannot hang exit.
const collectorShutdownTimeout = 20 * time.Second

// joinCollector waits up to timeout for the collector goroutine to finish,
// signalled by done being closed. It returns true if the collector stopped
// within the deadline, false if the deadline elapsed first (the caller then
// proceeds with a logged warning rather than hanging). The caller MUST have
// cancelled the collector's context before calling this (#731).
func joinCollector(done <-chan struct{}, timeout time.Duration) bool {
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}

func syncQueryCatalog(store *db.DB) {
	now := time.Now().UTC().Format(time.RFC3339)
	for _, q := range pgqueries.All() {
		if err := store.UpsertQueryCatalog(db.QueryCatalogRow{
			QueryID:        q.ID,
			Category:       q.Category,
			ResultKind:     string(q.ResultKind),
			RetentionClass: string(q.RetentionClass),
			RegisteredAt:   now,
		}); err != nil {
			slog.Warn("failed to upsert query catalog", "query", q.ID, "err", err)
		}
	}
	slog.Info("query catalog synced", "count", len(pgqueries.All()))
}
