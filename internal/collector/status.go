package collector

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/elevarq/signals/internal/config"
	"github.com/elevarq/signals/internal/db"
	"github.com/elevarq/signals/internal/pgqueries"
)

// CollectorStatus records the execution outcome of a single collector.
//
// Specification: specifications/collector_status.md
type CollectorStatus struct {
	ID          string `json:"id"`
	Attempted   bool   `json:"attempted"`
	Status      string `json:"status"`
	Reason      string `json:"reason"`
	Detail      string `json:"detail"`
	RowCount    int    `json:"row_count"`
	DurationMS  int    `json:"duration_ms"`
	CollectedAt string `json:"collected_at"`
	// Cadence is the collector's expected run interval as a duration
	// string ("5m", "24h"); empty when the collector is not in the
	// registry. Freshness is one of "fresh", "stale", "never_run"
	// (R107) — empty for entries where freshness does not apply (e.g.
	// gated/skipped collectors). Both are populated by the export
	// builder, not by the daemon's live status path.
	Cadence   string `json:"cadence,omitempty"`
	Freshness string `json:"freshness,omitempty"`
}

// CollectorStatusFile is the top-level structure for collector_status.json.
type CollectorStatusFile struct {
	SchemaVersion string            `json:"schema_version"`
	TargetName    string            `json:"target_name,omitempty"`
	CollectedAt   string            `json:"collected_at"`
	Collectors    []CollectorStatus `json:"collectors"`
}

// Sort orders collectors by ID for deterministic output.
func (f *CollectorStatusFile) Sort() {
	sort.Slice(f.Collectors, func(i, j int) bool {
		return f.Collectors[i].ID < f.Collectors[j].ID
	})
}

// NewSuccessStatus creates a status entry for a successful collection.
func NewSuccessStatus(id string, rowCount, durationMS int, collectedAt time.Time) CollectorStatus {
	return CollectorStatus{
		ID:          id,
		Attempted:   true,
		Status:      "success",
		Reason:      "",
		Detail:      "",
		RowCount:    rowCount,
		DurationMS:  durationMS,
		CollectedAt: collectedAt.UTC().Format(time.RFC3339),
	}
}

// NewSkippedStatus creates a status entry for a skipped collector.
func NewSkippedStatus(id, reason, detail string) CollectorStatus {
	return CollectorStatus{
		ID:          id,
		Attempted:   false,
		Status:      "skipped",
		Reason:      reason,
		Detail:      detail,
		RowCount:    0,
		DurationMS:  0,
		CollectedAt: "",
	}
}

// NewFailedStatus creates a status entry for a failed collector.
func NewFailedStatus(id, reason, detail string, durationMS int, collectedAt time.Time) CollectorStatus {
	return CollectorStatus{
		ID:          id,
		Attempted:   true,
		Status:      "failed",
		Reason:      reason,
		Detail:      detail,
		RowCount:    0,
		DurationMS:  durationMS,
		CollectedAt: collectedAt.UTC().Format(time.RFC3339),
	}
}

// BuildStatusFromRuns constructs collector status entries from query
// run records. This is used to reconstruct per-target status from
// the query_runs table for target-scoped exports.
//
// The persisted run carries an explicit status (success / failed /
// skipped). Older rows with no explicit status are treated by the
// migration as success when error is empty and failed otherwise; this
// function uses the same fallback so it works against pre-migration
// data ingested by older tools.
func BuildStatusFromRuns(runs []db.QueryRun) []CollectorStatus {
	statuses := make([]CollectorStatus, 0, len(runs))

	for _, r := range runs {
		status := r.Status
		if status == "" {
			if r.Error != "" {
				status = "failed"
			} else {
				status = "success"
			}
		}

		switch status {
		case "skipped":
			statuses = append(statuses, CollectorStatus{
				ID:        r.QueryID,
				Attempted: false,
				Status:    "skipped",
				Reason:    r.Reason,
				Detail:    r.Error,
			})
		case "failed":
			reason := r.Reason
			if reason == "" {
				reason = classifyRunError(r.Error)
			}
			statuses = append(statuses, CollectorStatus{
				ID:          r.QueryID,
				Attempted:   true,
				Status:      "failed",
				Reason:      reason,
				Detail:      r.Error,
				DurationMS:  r.DurationMS,
				CollectedAt: r.CollectedAt,
			})
		default: // success
			statuses = append(statuses, CollectorStatus{
				ID:          r.QueryID,
				Attempted:   true,
				Status:      "success",
				RowCount:    r.RowCount,
				DurationMS:  r.DurationMS,
				CollectedAt: r.CollectedAt,
			})
		}
	}

	return statuses
}

// reasonPrivilegeOwnerOnly marks an OwnerOnlyDegrade collector that hit
// a permission-denied (SQLSTATE 42501) error reading a catalog whose
// PUBLIC SELECT is revoked (pg_statistic_ext_data). It is recorded as a
// skip, not a failure: pg_monitor does not grant access (it requires
// superuser or an explicit GRANT), so for a least-privilege monitoring
// role this is an expected, benign privilege boundary (#200).
//
// Specification: specifications/owner_only_privilege_degradation.md
const reasonPrivilegeOwnerOnly = "privilege_owner_only"

// reasonPrivilegeRestricted marks a PrivilegedViewDegrade collector that
// hit a permission-denied (SQLSTATE 42501) reading a system view whose
// access needs an explicit grant the collecting role lacks — specifically
// pg_hba_file_rules, which needs SELECT on the view plus EXECUTE on
// pg_hba_file_rules() (neither pg_monitor nor pg_read_all_settings grants
// them). It is recorded as a skip, not a failure: for a role missing those
// grants it is an expected, benign privilege boundary, so it must NOT mark
// the cycle partial (#305). Distinct from reasonPrivilegeOwnerOnly, which
// covers owner-only catalogs whose PUBLIC SELECT is revoked
// (pg_statistic_ext_data, #200).
//
// Specification: specifications/collectors/pg_hba_file_rules_v1.md
const reasonPrivilegeRestricted = "privilege_restricted"

// reasonPrivilegeColumnFiltered marks a ColumnPrivilegeDegradeReason
// collector (pg_stats) that returned ZERO rows silently — no error —
// because the view filters every row by has_column_privilege and the
// least-privilege monitoring role can read none, WHILE a probe confirmed
// the database is non-empty (has analyzed tables). Recorded as a skip, not
// a silent empty success, so the grant boundary is diagnosable from the
// collection cycle (Elevarq/Analyzer#3198, #458). Distinct from
// reasonPrivilegeOwnerOnly / reasonPrivilegeRestricted, which fire on a
// hard 42501 ERROR; pg_stats never errors, it silently filters rows. The
// run's reason is set from the collector's ColumnPrivilegeDegradeReason
// field; this constant is the canonical value (pinned by the taxonomy
// test to metrics.CollectorSkippedReasons).
// Specification: specifications/collectors/pg_stats_v1.md
const reasonPrivilegeColumnFiltered = "privilege_column_filtered"

// classifyQueryFailure decides the persisted (status, reason) for a
// collector query that returned an error. A collector flagged for a
// privilege degrade (OwnerOnlyDegrade or PrivilegedViewDegrade) that hit a
// permission-denied error degrades to a skip — an expected privilege
// boundary that must NOT mark the cycle partial. Every other failure
// (including a permission-denied error on a collector with neither flag)
// keeps status=failed with the classified reason (#200 R116, #305).
func classifyQueryFailure(ownerOnlyDegrade, privilegedViewDegrade bool, err error) (status, reason string) {
	if isPermissionDenied(err) {
		switch {
		case ownerOnlyDegrade:
			return "skipped", reasonPrivilegeOwnerOnly
		case privilegedViewDegrade:
			return "skipped", reasonPrivilegeRestricted
		}
	}
	return "failed", classifyRunError(err.Error())
}

// classifyRunError maps an error string to a reason category.
func classifyRunError(errMsg string) string {
	lower := strings.ToLower(errMsg)
	switch {
	case strings.Contains(lower, "permission denied") || strings.Contains(lower, "42501"):
		return "permission_denied"
	// R115: undefined table (42P01) / undefined function (42883) —
	// an extension surface the gates expected is absent at execution
	// time (upstream view removal, extension API schema not on the
	// collector role's search_path). Structured so operators and the
	// Analyzer completeness model can tell "object vanished" from a
	// generic execution error. Matched on the SQLSTATE token ONLY —
	// pgx error strings always embed it ("... (SQLSTATE 42P01)"). A
	// message-text match like "does not exist" would sweep in
	// unrelated classes (26000 pooler prepared-statement errors,
	// 42703 catalog-drift column errors, 3D000/28000 connection
	// errors). Placed before the timeout substring so a 42P01 whose
	// quoted identifier contains "timeout" cannot misroute.
	case strings.Contains(lower, "42p01") || strings.Contains(lower, "42883"):
		return "object_missing"
	case strings.Contains(lower, "deadline exceeded") || strings.Contains(lower, "timeout"):
		return "timeout"
	default:
		return "execution_error"
	}
}

// VSP-R004. A missing catalog object on a qualified line is still a
// failure. Match version lines, never the OS suffix in an engine banner.
// This classification only applies after positive engine identification
// and a structured server error. It never controls admission to collection.
func bestEffortLine(engine, version string) bool {
	var major, minor int
	if _, err := fmt.Sscanf(version, "%d.%d", &major, &minor); err != nil || major <= 0 || minor < 0 {
		return false
	}
	line := fmt.Sprintf("%d.%d", major, minor)
	switch engine {
	case config.EngineMySQL:
		return !slices.Contains([]string{"8.0", "8.4", "9.7", "26.10"}, line)
	case config.EngineMariaDB:
		return !slices.Contains([]string{"10.6", "10.11", "11.4", "11.8", "12.3", "13.1"}, line)
	case config.EngineSingleStore:
		return line != "9.1"
	case config.EngineClickHouse:
		return line != "24.8"
	default:
		return false
	}
}

// PostgreSQL 19 is qualified using the PG18 override catalog. Preserve
// normal failure accounting there too. Only missing relation, column and
// function errors on best-effort versions indicate an unavailable surface.
func bestEffortPGObjectMissing(major int, err error) bool {
	if major >= pgqueries.MinSupportedMajor && major <= pgqueries.ExperimentalFutureMajor {
		return false
	}
	e, ok := errors.AsType[*pgconn.PgError](err)
	return ok && (e.Code == "42P01" || e.Code == "42703" || e.Code == "42883")
}
