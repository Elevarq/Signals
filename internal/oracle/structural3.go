// Increment 4 (#1077, #1098 parity): materialized views, synonyms,
// comments — B8/B9/B10 of specifications/oracle-structural-collector.md.

package oracle

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"sort"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// enrichSchemaParity collects the increment-4 backend-parity facts for
// one collected schema scope.
func enrichSchemaParity(db *sql.DB, schema string, scope *migrationsnapshot.Database) error {
	// B8 — materialized views: verbatim LONG query (go-ora reads LONG
	// as string, same as ALL_VIEWS.TEXT), digest, refresh facts.
	rows, err := db.Query(`select mview_name, query, refresh_mode, refresh_method, build_mode
from all_mviews where owner = :1 order by mview_name`, schema)
	if err != nil {
		return err
	}
	for rows.Next() {
		var mv migrationsnapshot.MaterializedView
		var mode, method, build *string
		if err := rows.Scan(&mv.Name, &mv.Query, &mode, &method, &build); err != nil {
			_ = rows.Close()
			return err
		}
		if mode != nil {
			mv.RefreshMode = *mode
		}
		if method != nil {
			mv.RefreshMethod = *method
		}
		if build != nil {
			mv.BuildMode = *build
		}
		sum := sha256.Sum256([]byte(mv.Query))
		mv.SourceDigest = hex.EncodeToString(sum[:])
		scope.MaterializedViews = append(scope.MaterializedViews, mv)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	sort.Slice(scope.MaterializedViews, func(i, j int) bool {
		return scope.MaterializedViews[i].Name < scope.MaterializedViews[j].Name
	})

	// B9 — synonyms.
	rows, err = db.Query(`select synonym_name, table_owner, table_name, db_link
from all_synonyms where owner = :1 order by synonym_name`, schema)
	if err != nil {
		return err
	}
	for rows.Next() {
		var s migrationsnapshot.Synonym
		var owner, link *string
		if err := rows.Scan(&s.Name, &owner, &s.TargetName, &link); err != nil {
			_ = rows.Close()
			return err
		}
		if owner != nil {
			s.TargetOwner = *owner
		}
		if link != nil {
			s.DBLink = *link
		}
		scope.Synonyms = append(scope.Synonyms, s)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	sort.Slice(scope.Synonyms, func(i, j int) bool { return scope.Synonyms[i].Name < scope.Synonyms[j].Name })

	// B10 — comments, verbatim, attached to the already-collected
	// tables/columns; omitempty elsewhere.
	byTable := map[string]*migrationsnapshot.Table{}
	for ti := range scope.Tables {
		byTable[scope.Tables[ti].Name] = &scope.Tables[ti]
	}
	rows, err = db.Query(`select table_name, comments from all_tab_comments
where owner = :1 and comments is not null`, schema)
	if err != nil {
		return err
	}
	for rows.Next() {
		var name, comment string
		if err := rows.Scan(&name, &comment); err != nil {
			_ = rows.Close()
			return err
		}
		if tb := byTable[name]; tb != nil {
			tb.Comment = comment
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	rows, err = db.Query(`select table_name, column_name, comments from all_col_comments
where owner = :1 and comments is not null`, schema)
	if err != nil {
		return err
	}
	for rows.Next() {
		var table, column, comment string
		if err := rows.Scan(&table, &column, &comment); err != nil {
			_ = rows.Close()
			return err
		}
		if tb := byTable[table]; tb != nil {
			for ci := range tb.Columns {
				if tb.Columns[ci].Name == column {
					tb.Columns[ci].Comment = comment
				}
			}
		}
	}
	return rows.Close()
}
