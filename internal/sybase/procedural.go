//go:build ase_freetds

package sybase

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	freetds "github.com/minus5/gofreetds"

	"github.com/elevarq/signals/internal/migrationsnapshot"
)

// CollectProcedural collects procedure and trigger source, bindings, and
// declared dependencies per the procedural collector specification
// (APC-R001..004). Catalog SELECTs only.
func CollectProcedural(ctx context.Context, cfg Config) (migrationsnapshot.ProceduralArea, error) {
	var area migrationsnapshot.ProceduralArea
	if cfg.Host == "" || cfg.Port <= 0 || cfg.User == "" || len(cfg.Databases) == 0 {
		return area, fmt.Errorf("%w: host/port/user and at least one database are required", ErrInvalidConfig)
	}
	conn, err := freetds.NewConn(fmt.Sprintf(
		"host=%s:%d;user=%s;pwd=%s;compatibility_mode=sybase", cfg.Host, cfg.Port, cfg.User, cfg.Password))
	if err != nil {
		return area, fmt.Errorf("%w: %v", ErrConnect, err)
	}
	defer conn.Close()

	area.SchemaVersion = migrationsnapshot.ProceduralAreaSchemaVersion
	area.Status = migrationsnapshot.StatusCollected

	charset, err := serverCharset(conn)
	if err != nil {
		return area, err
	}
	tr := transcoderFor(charset)
	if tr == nil {
		for _, db := range cfg.Databases {
			area.Databases = append(area.Databases, migrationsnapshot.ProceduralDatabase{
				Name: db, Status: migrationsnapshot.StatusUnavailable,
				StatusDetail: "unsupported source charset " + charset,
			})
		}
		return area, nil
	}

	for _, db := range cfg.Databases {
		scope := migrationsnapshot.ProceduralDatabase{Name: db, Status: migrationsnapshot.StatusCollected}
		switch {
		case !identName.MatchString(db):
			scope.Status = migrationsnapshot.StatusUnavailable
			scope.StatusDetail = "unsupported database identifier"
		default:
			if _, err := conn.Exec("use " + db); err != nil {
				scope.Status = migrationsnapshot.StatusInsufficientPrivileges
				scope.StatusDetail = err.Error()
			} else if err := collectProceduralScope(conn, db, &scope); err != nil {
				scope.Status = migrationsnapshot.StatusUnavailable
				scope.StatusDetail = err.Error()
				scope.Objects, scope.Dependencies = nil, nil
			}
		}
		area.Databases = append(area.Databases, scope)
	}
	transcodeProcedural(&area, tr)
	return area, nil
}

func collectProceduralScope(conn *freetds.Conn, db string, scope *migrationsnapshot.ProceduralDatabase) error {
	// Trigger bindings/events from the table rows' trigger id columns (B3).
	type binding struct {
		table  string
		events []string
	}
	bindings := map[int]*binding{} // trigger object id -> binding
	rs, err := conn.Exec(`select name, instrig, deltrig, updtrig from sysobjects where type = 'U' and (instrig > 0 or deltrig > 0 or updtrig > 0)`)
	if err != nil {
		return fmt.Errorf("trigger bindings: %w", err)
	}
	for rs[0].Next() {
		var table string
		var ins, del, upd int
		if err := rs[0].Scan(&table, &ins, &del, &upd); err != nil {
			return fmt.Errorf("trigger bindings scan: %w", err)
		}
		add := func(id int, ev string) {
			if id <= 0 {
				return
			}
			b := bindings[id]
			if b == nil {
				b = &binding{table: table}
				bindings[id] = b
			}
			b.events = append(b.events, ev)
		}
		add(ins, "insert")
		add(del, "delete")
		add(upd, "update")
	}

	// Verbatim source: syscomments chunks concatenated in colid order per
	// (object, number); number > 0 distinguishes procedure-group members (B1/B2).
	rs, err = conn.Exec(`
select o.id, o.name, u.name, o.type, c.number, c.colid, c.status, c.text
from sysobjects o, sysusers u, syscomments c
where o.uid = u.uid and c.id = o.id and o.type in ('P', 'TR', 'SF', 'R', 'D')
order by o.name, c.number, c.colid`)
	if err != nil {
		return fmt.Errorf("source query: %w", err)
	}
	type key struct {
		id     int
		number int
	}
	type acc struct {
		obj    migrationsnapshot.ProceduralObject
		source string
		hidden bool
	}
	var order []key
	byKey := map[key]*acc{}
	numbersPerID := map[int]map[int]bool{}
	for rs[0].Next() {
		var id, number, colid, status int
		var name, owner, otype string
		var text *string
		if err := rs[0].Scan(&id, &name, &owner, &otype, &number, &colid, &status, &text); err != nil {
			return fmt.Errorf("source scan: %w", err)
		}
		k := key{id, number}
		a := byKey[k]
		if a == nil {
			objType := "procedure"
			switch otype {
			case "TR":
				objType = "trigger"
			case "SF": // scalar SQL function (increment 2, #1086)
				objType = "function"
			case "R": // standalone rule (increment 3, #1086)
				objType = "rule"
			case "D": // standalone default (increment 3, #1086)
				objType = "default"
			}
			a = &acc{obj: migrationsnapshot.ProceduralObject{
				Database: db, SchemaOrOwner: owner, Name: name, ObjectType: objType,
			}}
			if b := bindings[id]; b != nil && objType == "trigger" {
				a.obj.TriggerTable = b.table
				events := append([]string(nil), b.events...)
				sort.Strings(events)
				a.obj.TriggerEvents = events
			}
			byKey[k] = a
			order = append(order, k)
			if numbersPerID[id] == nil {
				numbersPerID[id] = map[int]bool{}
			}
			numbersPerID[id][number] = true
		}
		if status&1 != 0 || text == nil {
			a.hidden = true // sp_hidetext: status bit set, text null (B5)
		} else {
			a.source += *text
		}
	}
	ruleBindings, err := collectRuleBindings(conn)
	if err != nil {
		return err
	}
	for _, k := range order {
		a := byKey[k]
		if len(numbersPerID[k.id]) > 1 {
			a.obj.GroupOrdinal = k.number
		}
		if a.hidden {
			a.obj.Hidden = true
			a.obj.HiddenReason = "source hidden (sp_hidetext)"
			a.obj.Source, a.obj.SourceDigest = "", ""
		} else {
			a.obj.Source = a.source
			sum := sha256.Sum256([]byte(a.source))
			a.obj.SourceDigest = hex.EncodeToString(sum[:])
		}
		if a.obj.ObjectType == "rule" || a.obj.ObjectType == "default" {
			// B6: a readable source without a leading `create` token is
			// an inline-default artifact (stored as the bare
			// `DEFAULT <expr>`), captured structurally, excluded here.
			// Hidden sources cannot be classified and stay included.
			if !a.hidden && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(a.source)), "create") {
				continue
			}
			a.obj.Bindings = ruleBindings[k.id]
		}
		scope.Objects = append(scope.Objects, a.obj)
	}

	// Declared dependencies from sysdepends, deduplicated (B4).
	rs, err = conn.Exec(`
select distinct o1.name, u1.name, o2.name, u2.name
from sysdepends d, sysobjects o1, sysusers u1, sysobjects o2, sysusers u2
where d.id = o1.id and o1.uid = u1.uid and d.depid = o2.id and o2.uid = u2.uid`)
	if err != nil {
		return fmt.Errorf("dependency query: %w", err)
	}
	for rs[0].Next() {
		var from, fromOwner, to, toOwner string
		if err := rs[0].Scan(&from, &fromOwner, &to, &toOwner); err != nil {
			return fmt.Errorf("dependency scan: %w", err)
		}
		scope.Dependencies = append(scope.Dependencies, migrationsnapshot.DependencyEdge{
			FromDatabase: db, FromOwner: fromOwner, From: from,
			ToDatabase: db, ToOwner: toOwner, To: to, Reliability: "declared",
		})
	}
	return nil
}

// collectRuleBindings reads the B7 binding edges for standalone rules
// and defaults: column bindings via syscolumns.domain/cdefault and
// user-type bindings via systypes.domain/tdefault (usertype > 99).
// Entries are canonically ordered (kind, table, column, user_type).
func collectRuleBindings(conn *freetds.Conn) (map[int][]migrationsnapshot.RuleBinding, error) {
	out := map[int][]migrationsnapshot.RuleBinding{}
	rs, err := conn.Exec(`
select o.id, t.name, c.name from syscolumns c, sysobjects o, sysobjects t
where c.id = t.id and t.type = 'U' and o.type in ('R', 'D')
  and (c.domain = o.id or c.cdefault = o.id)`)
	if err != nil {
		return nil, fmt.Errorf("rule column bindings: %w", err)
	}
	for rs[0].Next() {
		var id int
		var table, column string
		if err := rs[0].Scan(&id, &table, &column); err != nil {
			return nil, fmt.Errorf("rule column bindings scan: %w", err)
		}
		out[id] = append(out[id], migrationsnapshot.RuleBinding{Kind: "column", Table: table, Column: column})
	}
	rs, err = conn.Exec(`
select o.id, ut.name from systypes ut, sysobjects o
where ut.usertype > 99 and o.type in ('R', 'D')
  and (ut.domain = o.id or ut.tdefault = o.id)`)
	if err != nil {
		return nil, fmt.Errorf("rule user-type bindings: %w", err)
	}
	for rs[0].Next() {
		var id int
		var ut string
		if err := rs[0].Scan(&id, &ut); err != nil {
			return nil, fmt.Errorf("rule user-type bindings scan: %w", err)
		}
		out[id] = append(out[id], migrationsnapshot.RuleBinding{Kind: "user_type", UserType: ut})
	}
	for id := range out {
		b := out[id]
		sort.Slice(b, func(i, j int) bool {
			if b[i].Kind != b[j].Kind {
				return b[i].Kind < b[j].Kind
			}
			if b[i].Table != b[j].Table {
				return b[i].Table < b[j].Table
			}
			if b[i].Column != b[j].Column {
				return b[i].Column < b[j].Column
			}
			return b[i].UserType < b[j].UserType
		})
	}
	return out, nil
}
