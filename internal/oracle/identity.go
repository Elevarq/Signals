// Stable per-database source identity for Oracle (#1096, B7 of
// specifications/oracle-structural-collector.md): V$DATABASE DBID +
// created and the V$PDBS GUID, grant-gated (ceremony:
// scripts/dev/oracle-fixture-config.sql, AS SYSDBA).

package oracle

import (
	"database/sql"
	"fmt"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// readOracleIdentity is the identity-read seam (fault-injectable in
// AC-OSC-10/11). Returns the identity block, a non-fatal gap detail
// (partial identity, B7), or an error (no identity at all).
var readOracleIdentity = func(db *sql.DB) (*migrationsnapshot.SourceIdentity, string, error) {
	var dbid int64
	var name, created string
	if err := db.QueryRow(
		`select dbid, name, to_char(created, 'YYYY-MM-DD"T"HH24:MI:SS') from v$database`).
		Scan(&dbid, &name, &created); err != nil {
		return nil, "", fmt.Errorf("v$database: %w", err)
	}
	id := &migrationsnapshot.SourceIdentity{
		EngineDBID: int(dbid),
		Created:    created, // engine-local wall clock; no timezone invented
		ServerName: name,
	}
	var guid string
	if err := db.QueryRow(`select rawtohex(guid) from v$pdbs where rownum = 1`).Scan(&guid); err != nil {
		// Partial identity is explicit, never silent (B7).
		return id, fmt.Sprintf("pdb_guid unavailable: %v", err), nil
	}
	id.PDBGuid = guid
	return id, "", nil
}
