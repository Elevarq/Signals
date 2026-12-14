package api

import (
	"fmt"
	"log/slog"
	"net/http"

	"github.com/elevarq/signals/internal/collector"
	"github.com/elevarq/signals/internal/config"
	"github.com/elevarq/signals/internal/safety"
)

// handleConfigReload implements POST /reload (R100). Re-reads the
// config from disk via the supplied path, validates it, and (on
// success) swaps the collector's target list in place. Other
// runtime fields are out of v1 scope — see collector.Reload.
//
// configPath is captured at server construction so the handler
// has a stable source even after multiple reloads (the file path
// itself doesn't change during the daemon's lifetime).
func handleConfigReload(deps *Deps, configPath string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor := actorFromCtx(r.Context())
		safety.AuditLog("config_reload_requested", "actor", actor, "path", configPath)

		newCfg, err := config.Load(configPath)
		if err != nil {
			// Load errors can quote arbitrary config-file content
			// (YAML-parse errors echo offending lines). Redact via
			// RedactDSN to scrub any postgres:// strings and cap
			// the message length so a runaway parser can't push
			// large payloads into the audit stream.
			redacted := redactReloadErr(err)
			safety.AuditLog("config_reload_rejected",
				"actor", actor, "reason", "load_failed", "error", redacted)
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error": fmt.Sprintf("load %s: %s", configPath, redacted),
			})
			return
		}
		// R130/F05: authoritative effective validation (ValidateStrict +
		// ValidateProdTLS) under the daemon's running immutable environment.
		// A ValidateStrict-only gate let an env=prod target edited to
		// sslmode=disable (or env downgraded prod->dev) install over /reload
		// with HTTP 200, defeating the production TLS policy.
		warnings, verr := config.ValidateEffective(deps.RunningEnv, newCfg)
		if verr != nil {
			redacted := redactReloadErr(verr)
			safety.AuditLog("config_reload_rejected",
				"actor", actor, "reason", "validate_failed", "error", redacted)
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error": fmt.Sprintf("validate %s: %s", configPath, redacted),
			})
			return
		}
		// CCF-R009: validation warnings (e.g. a target newly opted out of TLS
		// via `tls: false`) must surface on EVERY reload path, not only at
		// startup — a reload that drops a target to plaintext with zero logged
		// warning would be exactly the silent opt-out the spec forbids. Logged
		// AND returned to the caller so the operator issuing POST /reload sees
		// them without tailing the daemon log.
		for _, warning := range warnings {
			slog.Warn("config warning", "msg", warning, "actor", actor)
		}

		// R109/#16: Reload propagates a reconcile failure so we surface
		// it to the operator instead of silently leaving DB enablement
		// stale. Reload aborts before any in-memory mutation on
		// failure, so the daemon stays consistent.
		if err := deps.Collector.Reload(newCfg.Targets); err != nil {
			redacted := redactReloadErr(err)
			safety.AuditLog("config_reload_rejected",
				"actor", actor, "reason", "reconcile_failed", "error", redacted)
			writeJSON(w, http.StatusInternalServerError, map[string]any{
				"error": fmt.Sprintf("reload %s: %s", configPath, redacted),
			})
			return
		}

		safety.AuditLog("config_reload_applied",
			"actor", actor, "target_count", len(newCfg.Targets),
			"warning_count", len(warnings))
		resp := map[string]any{
			"reloaded":     true,
			"target_count": len(newCfg.Targets),
		}
		if len(warnings) > 0 {
			resp["warnings"] = warnings
		}
		writeJSON(w, http.StatusOK, resp)
	}
}

// reloadErrMaxLen caps the size of an error message emitted into
// audit / HTTP body. YAML-parse errors can quote multi-KB chunks
// of offending input; truncating bounds the audit payload to a
// reasonable size without losing the first useful frame.
const reloadErrMaxLen = 512

// redactReloadErr scrubs a load / validate error before it lands in
// the audit stream or HTTP body. Two defenses:
//
//  1. collector.RedactDSN replaces any embedded postgres:// URL
//     with the redacted form, in case a YAML-parse error echoed a
//     config block that contained a DSN.
//  2. Cap at reloadErrMaxLen so a pathological config file (huge
//     line, runaway nested structure) cannot push large payloads
//     into the audit stream.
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
