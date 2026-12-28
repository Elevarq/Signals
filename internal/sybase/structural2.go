//go:build ase_freetds

package sybase

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	freetds "github.com/minus5/gofreetds"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// collectStructural2 fills the increment-2 surface (B6-B9): indexes and keys,
// foreign keys, check constraints, column default expressions, views, and
// user-defined types with bound rule/default source. Catalog SELECTs only.
func collectStructural2(conn *freetds.Conn, db string, scope *migrationsnapshot.Database, colDefaults map[string]map[string]int) error {
	byName := map[string]*migrationsnapshot.Table{}
	for i := range scope.Tables {
		byName[scope.Tables[i].Name] = &scope.Tables[i]
	}

	// Rule/default/check/view source texts from syscomments, one pull:
	// id -> concatenated verbatim text, plus name/type.
	type srcObj struct {
		name, otype, text string
		owner             string
	}
	sources := map[int]*srcObj{}
	rs, err := conn.Exec(`
select o.id, o.name, o.type, u.name, com.colid, com.text
from sysobjects o, sysusers u, syscomments com
where o.uid = u.uid and com.id = o.id and o.type in ('R', 'D', 'V')
order by o.id, com.number, com.colid`)
	if err != nil {
		return fmt.Errorf("source objects: %w", err)
	}
	for rs[0].Next() {
		var id, colid int
		var name, otype, owner string
		var text *string
		if err := rs[0].Scan(&id, &name, &otype, &owner, &colid, &text); err != nil {
			return fmt.Errorf("source objects scan: %w", err)
		}
		o := sources[id]
		if o == nil {
			o = &srcObj{name: name, otype: strings.TrimSpace(otype), owner: owner}
			sources[id] = o
		}
		if text != nil {
			o.text += *text
		}
	}

	// Column default expressions (B8): resolve recorded cdefault ids.
	for tname, cols := range colDefaults {
		tb := byName[tname]
		if tb == nil {
			continue
		}
		for ci := range tb.Columns {
			if id, ok := cols[tb.Columns[ci].Name]; ok && id != 0 {
				if o := sources[id]; o != nil {
					tb.Columns[ci].DefaultExpression = o.text
				}
			}
		}
	}

	// Views (B9).
	for _, o := range sources {
		if o.otype != "V" {
			continue
		}
		sum := sha256.Sum256([]byte(o.text))
		scope.Views = append(scope.Views, migrationsnapshot.View{
			Database: db, SchemaOrOwner: o.owner, Name: o.name,
			Definition: o.text, SourceDigest: hex.EncodeToString(sum[:]),
		})
	}

	// User types with bound rule/default source (B9).
	rs, err = conn.Exec(`
select ut.name, bt.name, ut.length, object_name(ut.domain), object_name(ut.tdefault)
from systypes ut, systypes bt
where ut.usertype > 99 and bt.type = ut.type
  and bt.usertype = (select min(b2.usertype) from systypes b2 where b2.type = ut.type and b2.usertype < 100)`)
	if err != nil {
		return fmt.Errorf("user types: %w", err)
	}
	srcByName := map[string]*srcObj{}
	for _, o := range sources {
		srcByName[o.name] = o
	}
	for rs[0].Next() {
		var name, base string
		var length int
		var rule, dflt *string
		if err := rs[0].Scan(&name, &base, &length, &rule, &dflt); err != nil {
			return fmt.Errorf("user types scan: %w", err)
		}
		ut := migrationsnapshot.UserType{Name: name, BaseType: base, Length: length}
		if rule != nil {
			ut.BoundRule = *rule
			if o := srcByName[*rule]; o != nil {
				ut.BoundRuleSrc = o.text
			}
		}
		if dflt != nil {
			ut.BoundDefault = *dflt
			if o := srcByName[*dflt]; o != nil {
				ut.BoundDefSrc = o.text
			}
		}
		scope.UserTypes = append(scope.UserTypes, ut)
	}

	// Lock scheme and identity gap (B11, increment 4): the lockscheme()
	// builtin is authoritative (never bit-decoded); identitygap lives on
	// the table's data-layer sysindexes row (indid 0 heap / 1 clustered).
	rs, err = conn.Exec(`
select o.name, lockscheme(o.id), i.identitygap
from sysobjects o, sysindexes i
where o.type = 'U' and i.id = o.id and i.indid <= 1`)
	if err != nil {
		return fmt.Errorf("lock scheme: %w", err)
	}
	for rs[0].Next() {
		var tname string
		var scheme *string
		var gap *int
		if err := rs[0].Scan(&tname, &scheme, &gap); err != nil {
			return fmt.Errorf("lock scheme scan: %w", err)
		}
		tb := byName[tname]
		if tb == nil {
			continue
		}
		if scheme != nil {
			tb.LockScheme = strings.TrimSpace(*scheme)
		}
		if gap != nil {
			tb.IdentityGap = *gap
		}
	}

	// Indexes and keys (B6).
	type idxRow struct {
		table, owner, name          string
		indid, status, status2, cnt int
	}
	var idxRows []idxRow
	rs, err = conn.Exec(`
select o.name, u.name, i.name, i.indid, i.status, i.status2, i.keycnt
from sysindexes i, sysobjects o, sysusers u
where i.id = o.id and o.uid = u.uid and o.type = 'U' and i.indid between 1 and 250`)
	if err != nil {
		return fmt.Errorf("indexes: %w", err)
	}
	for rs[0].Next() {
		var r idxRow
		if err := rs[0].Scan(&r.table, &r.owner, &r.name, &r.indid, &r.status, &r.status2, &r.cnt); err != nil {
			return fmt.Errorf("indexes scan: %w", err)
		}
		idxRows = append(idxRows, r)
	}
	for _, r := range idxRows {
		tb := byName[r.table]
		if tb == nil {
			continue
		}
		cols, err := indexColumns(conn, r.owner, r.table, r.indid, r.cnt)
		if err != nil {
			return err
		}
		idx := migrationsnapshot.Index{
			Name: strings.TrimSpace(r.name), Unique: r.status&2 != 0, Clustered: r.indid == 1,
			Columns:      cols,
			EngineStatus: map[string]int{"status": r.status, "status2": r.status2, "indid": r.indid},
			// B12 (increment 4): with ignore_dup_key is status bit 1.
			IgnoreDupKey: r.status&1 != 0,
		}
		tb.Indexes = append(tb.Indexes, idx)
		if r.status2&2 != 0 && idx.Unique && tb.PrimaryKey == nil {
			tb.PrimaryKey = &migrationsnapshot.Key{Name: idx.Name, Columns: cols, Clustered: idx.Clustered}
		}
	}

	// Foreign keys (B7) — all 16 key slots.
	var foCols, refCols []string
	for i := 1; i <= 16; i++ {
		foCols = append(foCols, fmt.Sprintf("col_name(r.tableid, r.fokey%d)", i))
		refCols = append(refCols, fmt.Sprintf("col_name(r.reftabid, r.refkey%d)", i))
	}
	q := fmt.Sprintf(`
select object_name(r.constrid), fo.name, ro.name, ru.name, r.keycnt, %s, %s
from sysreferences r, sysobjects fo, sysobjects ro, sysusers ru
where fo.id = r.tableid and ro.id = r.reftabid and ru.uid = ro.uid`,
		strings.Join(foCols, ", "), strings.Join(refCols, ", "))
	rs, err = conn.Exec(q)
	if err != nil {
		return fmt.Errorf("foreign keys: %w", err)
	}
	for rs[0].Next() {
		vals := make([]*string, 36)
		var keycnt int
		dest := []interface{}{vals[0], vals[1], vals[2], vals[3]}
		_ = dest
		var cname, ftab, rtab, rowner *string
		scanDest := []interface{}{&cname, &ftab, &rtab, &rowner, &keycnt}
		cols := make([]*string, 32)
		for i := range cols {
			scanDest = append(scanDest, &cols[i])
		}
		if err := rs[0].Scan(scanDest...); err != nil {
			return fmt.Errorf("foreign keys scan: %w", err)
		}
		if ftab == nil || byName[*ftab] == nil {
			continue
		}
		// B13 (increment 4): ASE declarative RI is restrict-only.
		fk := migrationsnapshot.ForeignKey{RefDatabase: db, ReferentialAction: "restrict"}
		if cname != nil {
			fk.Name = *cname
		}
		if rtab != nil {
			fk.RefTable = *rtab
		}
		if rowner != nil {
			fk.RefOwner = *rowner
		}
		for i := 0; i < keycnt && i < 16; i++ {
			if cols[i] != nil {
				fk.Columns = append(fk.Columns, *cols[i])
			}
			if cols[16+i] != nil {
				fk.RefColumns = append(fk.RefColumns, *cols[16+i])
			}
		}
		tb := byName[*ftab]
		tb.ForeignKeys = append(tb.ForeignKeys, fk)
	}

	// Check constraints (B8): constraints whose constrid has syscomments text.
	rs, err = conn.Exec(`
select object_name(c.constrid), object_name(c.tableid), com.colid, com.text
from sysconstraints c, syscomments com
where com.id = c.constrid
order by c.constrid, com.colid`)
	if err != nil {
		return fmt.Errorf("checks: %w", err)
	}
	type chkAcc struct {
		table, text string
	}
	checks := map[string]*chkAcc{}
	var order []string
	for rs[0].Next() {
		var cname, tname string
		var colid int
		var text *string
		if err := rs[0].Scan(&cname, &tname, &colid, &text); err != nil {
			return fmt.Errorf("checks scan: %w", err)
		}
		a := checks[cname]
		if a == nil {
			a = &chkAcc{table: tname}
			checks[cname] = a
			order = append(order, cname)
		}
		if text != nil {
			a.text += *text
		}
	}
	for _, cname := range order {
		a := checks[cname]
		if tb := byName[a.table]; tb != nil && a.text != "" {
			tb.Checks = append(tb.Checks, migrationsnapshot.Check{Name: cname, Expression: a.text})
		}
	}
	sort.Slice(scope.Views, func(i, j int) bool { return scope.Views[i].Name < scope.Views[j].Name })
	sort.Slice(scope.UserTypes, func(i, j int) bool { return scope.UserTypes[i].Name < scope.UserTypes[j].Name })
	return nil
}

// indexColumns resolves an index's key columns in position order via
// index_col, dropping trailing NULL slots (ASE keycnt can exceed the real
// key-column count on nonclustered indexes).
func indexColumns(conn *freetds.Conn, owner, table string, indid, keycnt int) ([]string, error) {
	esc := strings.ReplaceAll(owner+"."+table, "'", "''")
	var exprs []string
	for i := 1; i <= keycnt; i++ {
		exprs = append(exprs, fmt.Sprintf("index_col('%s', %d, %d)", esc, indid, i))
	}
	rs, err := conn.Exec("select " + strings.Join(exprs, ", "))
	if err != nil {
		return nil, fmt.Errorf("index_col %s.%s: %w", owner, table, err)
	}
	var cols []string
	if rs[0].Next() {
		vals := make([]*string, keycnt)
		dest := make([]interface{}, keycnt)
		for i := range vals {
			dest[i] = &vals[i]
		}
		if err := rs[0].Scan(dest...); err != nil {
			return nil, fmt.Errorf("index_col scan: %w", err)
		}
		for _, v := range vals {
			if v != nil && *v != "" {
				cols = append(cols, *v)
			}
		}
	}
	return cols, nil
}
