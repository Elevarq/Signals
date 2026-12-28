//go:build ase_freetds

package sybase

// Stable per-database source identity (#1096, B14 of
// specifications/sybase-ase-structural-collector.md): sysdatabases
// dbid + crdate and @@servername, live-verified sources. crdate is
// rendered client-side as the engine-local wall-clock timestamp — no
// timezone is invented (the server reports no offset).

import (
	"fmt"
	"time"

	freetds "github.com/minus5/gofreetds"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// readSourceIdentity is the identity-read seam (fault-injectable in
// AC-ASC-21). db has passed identName validation before this runs.
var readSourceIdentity = func(conn *freetds.Conn, db string) (*migrationsnapshot.SourceIdentity, error) {
	rs, err := conn.Exec(fmt.Sprintf(
		`select d.dbid, d.crdate, @@servername from master..sysdatabases d where d.name = '%s'`, db))
	if err != nil {
		return nil, fmt.Errorf("identity query: %w", err)
	}
	if !rs[0].Next() {
		return nil, fmt.Errorf("database %s not present in sysdatabases", db)
	}
	var dbid int
	var created time.Time
	var server string
	if err := rs[0].Scan(&dbid, &created, &server); err != nil {
		return nil, fmt.Errorf("identity scan: %w", err)
	}
	return &migrationsnapshot.SourceIdentity{
		EngineDBID: dbid,
		Created:    created.Format("2006-01-02T15:04:05.000"),
		ServerName: server,
	}, nil
}

// collectUserMessages reads sysusermessages in the conversion backend's
// exact read order (#1098 B15; credativ connector:1620).
func collectUserMessages(conn *freetds.Conn) ([]migrationsnapshot.UserMessage, error) {
	rs, err := conn.Exec(`select error, description, langid from sysusermessages order by error, langid`)
	if err != nil {
		return nil, fmt.Errorf("sysusermessages: %w", err)
	}
	var out []migrationsnapshot.UserMessage
	for rs[0].Next() {
		var m migrationsnapshot.UserMessage
		var lang *int
		if err := rs[0].Scan(&m.Error, &m.Description, &lang); err != nil {
			return nil, fmt.Errorf("sysusermessages scan: %w", err)
		}
		if lang != nil {
			m.LangID = *lang
		}
		out = append(out, m)
	}
	return out, nil
}
