package pgqueries

import "github.com/elevarq/signals/internal/safety"

// RedactStatementSecrets protects PostgreSQL utility statements and libpq
// connection strings using the same structured credential rules as the other
// engines (REDACT-R002/R003, INV-SIGNALS-07).
func RedactStatementSecrets(s string) string {
	return safety.RedactStatementSecrets(s, safety.PostgreSQLStrings)
}
