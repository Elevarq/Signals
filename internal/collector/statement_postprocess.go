package collector

import "github.com/elevarq/signals/internal/safety"

// These PostgreSQL columns contain SQL returned by the server. Both sides
// of a blocking lock can expose credentials in separate statements.
var statementTextColumnsByID = map[string][]string{
	"pg_stat_statements_v1":    {"query"},
	"long_running_txns_v1":     {"query_snippet"},
	"idle_in_txn_offenders_v1": {"query_snippet"},
	"wraparound_blockers_v1":   {"query_snippet"},
	"blocking_locks_v1":        {"blocked_query", "blocking_query"},
}

// Mask structured credentials before either NDJSON or the legacy snapshot
// can capture them, regardless of high-sensitivity collection (INV-SIGNALS-07).
func redactStatementSecretsIfNeeded(queryID string, rows []map[string]any) {
	for _, col := range statementTextColumnsByID[queryID] {
		for _, row := range rows {
			if v, ok := row[col]; ok {
				row[col] = safety.StatementValue(v, safety.PostgreSQLStrings)
			}
		}
	}
}
